package platform

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadGitLimitsAndCancellation(t *testing.T) {
	if !GitAvailable() {
		t.Fatal("Git required for read boundary regression")
	}
	dir := t.TempDir()
	if _, err := RunGit(dir, "init"); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("payload", 10_000)
	if err := os.WriteFile(filepath.Join(dir, "large.txt"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	hash, err := RunGit(dir, "hash-object", "-w", "large.txt")
	if err != nil {
		t.Fatal(err)
	}
	hash = strings.TrimSpace(hash)
	if _, err := ReadGit(context.Background(), dir, 128, "cat-file", "-p", hash); !errors.Is(err, ErrGitOutputLimit) {
		t.Fatalf("oversized output not rejected: %v", err)
	}
	out, err := ReadGit(context.Background(), dir, len(body)+1, "cat-file", "-p", hash)
	if err != nil || string(out) != body {
		t.Fatalf("bounded read: len=%d %v", len(out), err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadGit(ctx, dir, 128, "status"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation ignored: %v", err)
	}
}
