package blobstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func TestProjectFileFacadeUsesRootAndBudget(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "one.json"), []byte(`{"value":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	body, err := ReadProjectFile(context.Background(), dir, "one.json", 64)
	if err != nil || string(body) != `{"value":1}` {
		t.Fatalf("read: %q %v", body, err)
	}
	if _, err = ReadProjectFile(context.Background(), dir, "one.json", 4); !errors.Is(err, resourcefs.ErrTooLarge) {
		t.Fatal(err)
	}
	if _, err = ReadProjectFile(context.Background(), dir, "../outside", 64); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = ReadProjectFile(canceled, dir, "one.json", 64); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
