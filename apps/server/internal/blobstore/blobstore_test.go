package blobstore

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPutOpenAndDeduplicate(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d, n, err := s.Put(bytes.NewBufferString("hello"))
	if err != nil || n != 5 {
		t.Fatalf("put: %v %d", err, n)
	}
	d2, _, err := s.Put(bytes.NewBufferString("hello"))
	if err != nil || d2 != d {
		t.Fatalf("dedupe: %v %q", err, d2)
	}
	f, err := s.Open(d)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	if string(b) != "hello" {
		t.Fatalf("content %q", b)
	}
}
func TestRejectBadDigest(t *testing.T) {
	s, _ := New(t.TempDir())
	if _, err := s.Open("bad"); err == nil {
		t.Fatal("expected digest validation")
	}
}

func TestPutBytesVerifiesExistingContentWithoutTemporaryFile(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("small PNG bytes")
	digest, err := s.PutBytes(body)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.temp); err != nil {
		t.Fatal(err)
	}
	if reused, err := s.PutBytes(body); err != nil || reused != digest {
		t.Fatalf("warm blob should require no temporary file: %q, %v", reused, err)
	}
	destination, err := s.resolve(digest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutBytes(body); err == nil {
		t.Fatal("corrupt existing blob was reported as reusable")
	}
}

// TestLocationRecordsThePathPutWrites pins the address a caller is allowed to record: the
// store owns the layout, so the string that lands in file_locations must be the string Put
// wrote and Open reads back.
func TestLocationRecordsThePathPutWrites(t *testing.T) {
	root := t.TempDir()
	s, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	digest, _, err := s.Put(bytes.NewBufferString("icon"))
	if err != nil {
		t.Fatal(err)
	}
	rel, err := s.Location(digest)
	if err != nil || rel != "blobs/"+digest[:2]+"/"+digest || strings.Contains(rel, `\`) {
		t.Fatalf("recorded address %q err=%v", rel, err)
	}
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil || string(body) != "icon" {
		t.Fatalf("no blob at the recorded address: %q %v", body, err)
	}
	// A recorded value is never trusted as a path: only a lowercase SHA-1 addresses a blob.
	for _, bad := range []string{"", strings.Repeat("A", 40), strings.Repeat("z", 40), ".." + strings.Repeat("a", 38), "blobs/" + strings.Repeat("a", 34)} {
		if _, err = s.Location(bad); err == nil {
			t.Fatalf("%q must not address a blob", bad)
		}
		if _, err = s.Open(bad); err == nil {
			t.Fatalf("Open(%q) must be refused", bad)
		}
	}
}
