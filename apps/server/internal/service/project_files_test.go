package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func TestProjectFilesDurableSaveUsesBoundRootAndProtectsDependencies(t *testing.T) {
	db, a, packID, _ := newP7Fixture(t)
	defer db.Close()
	ctx := context.Background()
	if _, err := a.OpenProjectFiles(ctx, packID); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("unbound project opened: %v", err)
	}
	directory := t.TempDir()
	if err := a.repo.SetPackInstanceDir(ctx, packID, directory); err != nil {
		t.Fatal(err)
	}
	p, err := a.OpenProjectFiles(ctx, packID)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	f, err := p.Save(ctx, "native-file", "recipe.json", "", []byte(`{"type":"minecraft:crafting_shapeless"}`))
	if err != nil {
		t.Fatal(err)
	}
	got, body, err := p.Read(ctx, "recipe.json", f.Revision)
	if err != nil || got.Revision != f.Revision || string(body) != `{"type":"minecraft:crafting_shapeless"}` {
		t.Fatalf("read %+v %s %v", got, body, err)
	}
	for _, name := range []string{"mods/new.jar", "Mods/other.jar", "libraries/a.jar", ".git/config", "logs/latest.log", "saves/world.dat", "screenshots/a.png"} {
		if _, err = p.Save(ctx, "blocked-"+name, name, "", []byte("x")); !errors.Is(err, resourcefs.ErrReadOnly) {
			t.Fatalf("protected path %s: %v", name, err)
		}
		if _, err = os.Stat(filepath.Join(directory, filepath.FromSlash(name))); !os.IsNotExist(err) {
			t.Fatalf("protected file created %s %v", name, err)
		}
	}
	changes, err := a.repo.ListProjectFileChanges(ctx, packID, 0, 60)
	if err != nil || len(changes) != 1 || changes[0].Revision != f.Revision {
		t.Fatalf("changes %+v %v", changes, err)
	}
	if err = p.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err = p.Read(ctx, "recipe.json", ""); !errors.Is(err, resourcefs.ErrClosed) {
		t.Fatalf("closed read: %v", err)
	}
}
