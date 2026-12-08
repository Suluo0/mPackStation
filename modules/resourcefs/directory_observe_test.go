package resourcefs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestBoundedDirectoryObservationAtHighFanout(t *testing.T) {
	dir := t.TempDir()
	for i := 4095; i >= 0; i-- {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file-%04d", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := OpenRoot(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	observed, err := root.ObserveDirectory(context.Background(), ".", 4096, 128<<10)
	if err != nil || len(observed) != 4096 || observed[0].Name != "file-0000" || observed[4095].Name != "file-4095" {
		t.Fatalf("directory len=%d err=%v", len(observed), err)
	}
	if partial, err := root.ObserveDirectory(context.Background(), ".", 4095, 128<<10); !errors.Is(err, ErrDirectoryObservationTooLarge) || partial != nil {
		t.Fatalf("count budget len=%d err=%v", len(partial), err)
	}
	if partial, err := root.ObserveDirectory(context.Background(), ".", 4096, 1024); !errors.Is(err, ErrDirectoryObservationTooLarge) || partial != nil {
		t.Fatalf("path budget len=%d err=%v", len(partial), err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if partial, err := root.ObserveDirectory(ctx, ".", 4096, 128<<10); !errors.Is(err, context.Canceled) || partial != nil {
		t.Fatalf("canceled directory len=%d err=%v", len(partial), err)
	}
}
