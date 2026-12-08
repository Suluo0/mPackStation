package resourcefs_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// This wrapper exposes only Journal, proving file use does not need fake index
// methods or a production in-memory query fallback.
type onlyJournal struct{ resourcefs.Journal }

func TestFileProjectRejectsUnavailableIndexAndEnforcesWritePolicy(t *testing.T) {
	ctx := context.Background()
	root, err := resourcefs.OpenRoot(t.TempDir(), resourcefs.Options{Writable: true, WriteAllowed: func(name string) bool { return name == "allowed.json" }})
	if err != nil {
		t.Fatal(err)
	}
	p, err := resourcefs.NewFileProject("notes", root, onlyJournal{newJournal()})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err = p.Save(ctx, "denied", "denied.json", "", []byte("no")); !errors.Is(err, resourcefs.ErrReadOnly) {
		t.Fatalf("policy not enforced: %v", err)
	}
	if err = root.Mkdir(ctx, "denied"); !errors.Is(err, resourcefs.ErrReadOnly) {
		t.Fatalf("directory policy not enforced: %v", err)
	}
	f, err := p.Save(ctx, "allowed", "allowed.json", "", []byte("yes"))
	if err != nil {
		t.Fatal(err)
	}
	_, body, err := p.Read(ctx, f.Path, f.Revision)
	if err != nil || string(body) != "yes" {
		t.Fatalf("read %s %v", body, err)
	}
	entries, err := p.List(ctx, ".")
	if err != nil || len(entries) != 1 {
		t.Fatalf("list %+v %v", entries, err)
	}
	if _, err = p.Query(ctx, resourcefs.Query{}); !errors.Is(err, resourcefs.ErrNotReady) {
		t.Fatalf("fake index readiness: %v", err)
	}
	if err = p.IndexFile(ctx, f.Path); !errors.Is(err, resourcefs.ErrNotReady) {
		t.Fatalf("implicit indexing: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err = p.IndexFile(canceled, f.Path); !errors.Is(err, context.Canceled) {
		t.Fatalf("index cancellation: %v", err)
	}
	if err = p.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = p.List(ctx, "."); !errors.Is(err, resourcefs.ErrClosed) {
		t.Fatalf("closed list: %v", err)
	}
}
