package platform

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenDirectoryRejectsInvalidTargetsBeforeDispatch(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "not-a-directory")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"", ".", "https://example.com", file, filepath.Join(root, "missing")} {
		if err := OpenDirectory(context.Background(), target); err == nil {
			t.Fatalf("invalid target accepted: %q", target)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := OpenDirectory(ctx, root); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled request dispatched: %v", err)
	}
}
