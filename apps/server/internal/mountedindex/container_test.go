package mountedindex

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/binary"
	"encoding/gob"
	"os"
	"path/filepath"
	"testing"
)

func TestContainerReadsMixedLegacyAndCompressedFrames(t *testing.T) {
	name := filepath.Join(t.TempDir(), "index")
	index := &Index{}
	var legacy bytes.Buffer
	if err := gob.NewEncoder(&legacy).Encode(segmentRecord{"legacy", index}); err != nil {
		t.Fatal(err)
	}
	size := binary.LittleEndian.AppendUint64(nil, uint64(legacy.Len()))
	sum := sha256.Sum256(legacy.Bytes())
	frame := bytes.Join([][]byte{[]byte(containerMagic), size, sum[:], legacy.Bytes(), []byte(segmentCommit)}, nil)
	if err := os.WriteFile(name, frame, 0600); err != nil {
		t.Fatal(err)
	}
	container, err := openContainer(name)
	if err != nil {
		t.Fatal(err)
	}
	key := string(bytes.Repeat([]byte("mostly-repeated-same-prefix"), 100))
	if _, saved, err := container.Append(key, index); err != nil || !saved {
		t.Fatalf("append saved=%v err=%v", saved, err)
	}
	if err := container.Close(); err != nil {
		t.Fatal(err)
	}
	observed, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(observed, frame) || binary.LittleEndian.Uint64(observed[len(frame):])&compressedSegmentFlag == 0 {
		t.Fatal("did not preserve the legacy frame and append compression")
	}
	container, err = openContainer(name)
	if err != nil {
		t.Fatal(err)
	}
	defer container.Close()
	for _, want := range []string{"legacy", key} {
		if _, _, found := container.Lookup(want); !found {
			t.Fatalf("index missing %q", want[:min(len(want), 20)])
		}
	}
}

func TestInflateSegmentEnforcesDecodedBudgetAndChecksum(t *testing.T) {
	original := bytes.Repeat([]byte("abcdefghijk"), 400)
	var writer *zlib.Writer
	payload, flag, err := compressSegment(original, &writer)
	if err != nil || flag == 0 {
		t.Fatalf("compression flag=%v err=%v", flag, err)
	}
	if got, err := inflateSegment(payload, int64(len(original))); err != nil || !bytes.Equal(got, original) {
		t.Fatalf("decode bytes=%d err=%v", len(got), err)
	}
	if _, err := inflateSegment(payload, int64(len(original)-1)); err == nil {
		t.Fatal("decoded beyond limit")
	}
	if _, err := inflateSegment(payload[:len(payload)-1], int64(len(original))); err == nil {
		t.Fatal("accepted truncated stream")
	}
}
