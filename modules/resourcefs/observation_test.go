package resourcefs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBoundedObservationPreservesBytesAndMetadata(t *testing.T) {
	directory := t.TempDir()
	name := filepath.Join(directory, "file.txt")
	if err := os.WriteFile(name, []byte("abcd"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(directory, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(name)
	root, err := OpenRoot(directory, Options{MaxFileBytes: 10})
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx := context.Background()
	entry, err := root.StatEntry(ctx, "sub")
	if err != nil || !entry.Directory {
		t.Fatal(entry, err)
	}
	if _, err = root.StatEntry(ctx, "../escape"); !errors.Is(err, ErrPath) {
		t.Fatal(err)
	}
	if _, err = root.InspectBounded(ctx, "file.txt", "", 3); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	f, err := root.InspectBounded(ctx, "file.txt", "", 4)
	if err != nil || f.Size != 4 {
		t.Fatal(f, err)
	}
	if _, err = root.InspectBounded(ctx, "file.txt", operationFingerprint([]byte("other")), 4); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = root.StatEntry(cancelled, "file.txt"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	after, _ := os.Stat(name)
	body, _ := os.ReadFile(name)
	if string(body) != "abcd" || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("observation rewrote file")
	}
	root.Close()
	if _, err = root.StatEntry(ctx, "file.txt"); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
}
