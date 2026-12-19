package mountedindex

import (
	"bytes"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSemanticFrameIntegrityAndReclamation(t *testing.T) {
	dir := t.TempDir()
	cache := SemanticCache{Dir: dir}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	content := bytes.Repeat([]byte("source fact"), 200)
	check(cache.Save("v1/digest", content))
	var got []byte
	if !cache.Load("v1/digest", &got) || !bytes.Equal(content, got) || cache.Load("v2/digest", &got) {
		t.Fatal("wrong parser or payload")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.seg"))
	check(err)
	if len(files) != 1 {
		t.Fatal(files)
	}
	data, err := os.ReadFile(files[0])
	check(err)
	if len(data) >= len(content) {
		t.Fatal("compressible facts saved verbatim")
	}
	data[len(data)-1] ^= 1
	check(os.WriteFile(files[0], data, 0600))
	if cache.Load("v1/digest", &got) {
		t.Fatal("accepted corrupt segment")
	}
	check(cache.Save("v1/digest", content))
	check(os.Chtimes(files[0], time.Unix(1, 0), time.Unix(1, 0)))
	keep := filepath.Join(dir, "manual.seg")
	check(os.WriteFile(keep, content, 0600))
	name, err := cache.PutIcon(content)
	check(err)
	check(cache.Trim(1<<20, time.Hour))
	if cache.Exists("v1/digest") {
		t.Fatal("retained expired segment")
	}
	if _, ok := cache.Icon(name); !ok {
		t.Fatal("lost fresh icon")
	}
	check(cache.Trim(1, time.Hour))
	if _, ok := cache.Icon(name); ok {
		t.Fatal("budget not enforced")
	}
	if _, err = os.Stat(keep); err != nil {
		t.Fatal("removed unowned file")
	}
}
func TestSemanticLocatorRejectsChangedRange(t *testing.T) {
	r := bytes.NewReader([]byte("!hello."))
	l := Locator{Offset: 1, Compressed: 5, Size: 5, CRC: crc32.ChecksumIEEE([]byte("hello"))}
	b, err := l.Read(r, 5)
	if err != nil || string(b) != "hello" {
		t.Fatal(err)
	}
	if _, err = l.Read(r, 4); !errors.Is(err, ErrArchiveChanged) {
		t.Fatal("size budget")
	}
	l.Offset = 2
	if _, err = l.Read(r, 5); !errors.Is(err, ErrArchiveChanged) {
		t.Fatal("CRC mismatch")
	}
}
