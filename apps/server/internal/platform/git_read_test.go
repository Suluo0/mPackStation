package platform

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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

func TestGitExecutionErrorDistinguishesWindowsPathRejection(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Git for Windows diagnostics")
	}
	failed := errors.New("git failed")
	shortDir := `C:\repository`
	longDir := filepath.Join(shortDir, strings.Repeat("x", 230))
	for _, test := range []struct {
		dir, diagnostic string
		pathRejected    bool
	}{
		{shortDir, "fatal: cannot stat a file: Filename too long", true},
		{longDir, "error: unable to write file .git/objects/46/example: Invalid argument", true},
		{longDir, "error: invalid object 100644 xyz\nerror: Error building trees", false},
		{shortDir, "error: unable to write file .git/objects/46/example: Invalid argument", false},
		{longDir, "error: unable to write file .git/objects/46/example: Permission denied", false},
		{longDir, "error: failed to read index: Input/output error", false},
	} {
		err := gitExecutionError(test.dir, failed, test.diagnostic)
		if errors.Is(err, ErrGitPathUnavailable) != test.pathRejected || !errors.Is(err, failed) {
			t.Fatalf("unexpected classification for %q: %v", test.diagnostic, err)
		}
	}
}
