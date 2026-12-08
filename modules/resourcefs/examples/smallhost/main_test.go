package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func TestStandaloneNonMinecraftHost(t *testing.T) {
	dir := t.TempDir()
	if err := run(dir); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "resourcefs-demo.json"))
	if err != nil || string(body) != `{"title":"A searchable note"}` {
		t.Fatalf("saved bytes: %q %v", body, err)
	}
}

func TestModificationReplacesIndexAndFailureKeepsPrevious(t *testing.T) {
	ctx := context.Background()
	root, err := resourcefs.OpenRoot(t.TempDir(), resourcefs.Options{Writable: true})
	if err != nil {
		t.Fatal(err)
	}
	store := newMemory()
	p, err := resourcefs.NewProject("notes", root, store, noteParser{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	f, err := p.Save(ctx, "first", "one.json", "", []byte(`{"title":"old title"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = p.IndexFile(ctx, "one.json"); err != nil {
		t.Fatal(err)
	}
	f, err = p.Save(ctx, "second", "one.json", f.Revision, []byte(`{"title":"new title"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = p.IndexFile(ctx, "one.json"); err != nil {
		t.Fatal(err)
	}
	old, err := p.Query(ctx, resourcefs.Query{Text: "old"})
	if err != nil || len(old.Resources) != 0 {
		t.Fatalf("old result retained: %#v %v", old, err)
	}
	newPage, err := p.Query(ctx, resourcefs.Query{Text: "new"})
	if err != nil || len(newPage.Resources) != 1 || newPage.Resources[0].File.Revision != f.Revision {
		t.Fatalf("new result: %#v %v", newPage, err)
	}
	if _, err = p.Query(ctx, resourcefs.Query{Generation: "1"}); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("stale generation accepted: %v", err)
	}
	if _, err = p.Save(ctx, "invalid", "one.json", f.Revision, []byte(`{`)); err != nil {
		t.Fatal(err)
	}
	if err = p.IndexFile(ctx, "one.json"); err == nil {
		t.Fatal("invalid JSON indexed")
	}
	page, err := p.Query(ctx, resourcefs.Query{Text: "new"})
	if err != nil || len(page.Resources) != 1 {
		t.Fatalf("failed parse erased last index: %#v %v", page, err)
	}
}
