package resourcefs_test

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func TestInspectAndBoundedRead(t *testing.T) {
	root, dir := writableRoot(t, 64)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(dir, "file"), []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}
	read, _, err := root.Read(ctx, "file", "")
	if err != nil {
		t.Fatal(err)
	}
	inspected, err := root.Inspect(ctx, "file", read.Revision)
	if err != nil || inspected != read {
		t.Fatalf("inspect=%+v read=%+v err=%v", inspected, read, err)
	}
	revision, err := root.Revision(ctx, "file")
	if err != nil || revision != read.Revision {
		t.Fatal(revision, err)
	}
	if _, err = root.Inspect(ctx, "file", strings.Repeat("0", 64)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatal(err)
	}
	if _, _, err = root.ReadBounded(ctx, "file", "", 6); !errors.Is(err, resourcefs.ErrTooLarge) {
		t.Fatal(err)
	}
	if _, _, err = root.ReadBounded(ctx, "file", read.Revision, 7); err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int64{0, -1, math.MaxInt64} {
		if _, _, err = root.ReadBounded(ctx, "file", "", limit); !errors.Is(err, resourcefs.ErrTooLarge) {
			t.Fatal(limit, err)
		}
	}
	if err = os.WriteFile(filepath.Join(dir, "large"), []byte(strings.Repeat("a", 65)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err = root.Inspect(ctx, "large", ""); !errors.Is(err, resourcefs.ErrTooLarge) {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = root.Inspect(canceled, "file", ""); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err = root.Inspect(ctx, "../file", ""); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatal(err)
	}
	if _, err = resourcefs.OpenRoot(dir, resourcefs.Options{MaxFileBytes: math.MaxInt64}); !errors.Is(err, resourcefs.ErrTooLarge) {
		t.Fatal(err)
	}
	if err = root.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = root.Inspect(ctx, "file", ""); !errors.Is(err, resourcefs.ErrClosed) {
		t.Fatal(err)
	}
}

type budgetParser struct{ called bool }

func (*budgetParser) Version() string           { return "test-v1" }
func (*budgetParser) Supports(name string) bool { return strings.HasSuffix(name, ".json") }
func (*budgetParser) MaxInputBytes() int64      { return 4 }
func (p *budgetParser) Parse(context.Context, resourcefs.File, []byte) ([]resourcefs.ParsedResource, error) {
	p.called = true
	return nil, nil
}

func TestParsingProjectRejectsUnsupportedAndOverBudgetBeforeParse(t *testing.T) {
	root, dir := writableRoot(t, 64)
	parser := &budgetParser{}
	p, err := resourcefs.NewParsingProject("scope", root, newJournal(), parser)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = p.IndexFile(ctx, "missing.txt"); !errors.Is(err, resourcefs.ErrUnsupported) {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "large.json"), []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = p.IndexFile(ctx, "large.json"); !errors.Is(err, resourcefs.ErrTooLarge) || parser.called {
		t.Fatal(err, parser.called)
	}
	if _, err = p.Query(ctx, resourcefs.Query{}); !errors.Is(err, resourcefs.ErrNotReady) {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "small.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = p.IndexFile(ctx, "small.json"); err != nil || !parser.called {
		t.Fatal(err, parser.called)
	}
}
