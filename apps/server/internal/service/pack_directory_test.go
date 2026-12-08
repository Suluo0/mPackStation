package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenPackDirectoryBoundTargetAndFailures(t *testing.T) {
	db, app, packID, _ := newP7Fixture(t)
	defer db.Close()
	ctx := context.Background()
	other, err := app.CreatePack(ctx, CreatePackInput{Name: "Other", MCVersion: "1.20.1", Loader: "fabric"}, "directory-other")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	selected := filepath.Join(root, "中文 pack & spaces")
	if err := os.Mkdir(selected, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := app.repo.SetPackInstanceDir(ctx, other.ID, selected); err != nil {
		t.Fatal(err)
	}
	var opened []string
	app.SetDirectoryOpener(func(_ context.Context, dir string) error {
		opened = append(opened, dir)
		return nil
	})
	result, err := app.OpenPackDirectory(ctx, other.ID)
	if err != nil || result.PackID != other.ID || result.Status != "requested" || len(opened) != 1 || opened[0] != selected {
		t.Fatalf("wrong target/dispatch: result=%+v opened=%v err=%v", result, opened, err)
	}
	checkFailure := func(id, code string) {
		t.Helper()
		_, err := app.OpenPackDirectory(ctx, id)
		var domain *DomainError
		if !errors.As(err, &domain) || domain.Code != code {
			t.Fatalf("want %s, got %v", code, err)
		}
		if len(opened) != 1 {
			t.Fatalf("failed request opened a directory: %v", opened)
		}
	}
	checkFailure("", "bad_request")
	checkFailure("missing-pack", "pack_not_found")
	checkFailure(packID, "pack_directory_missing")
	if _, err := os.Stat(filepath.Join(app.dataDir, "instances", "P7")); !os.IsNotExist(err) {
		t.Fatalf("open created a directory: %v", err)
	}

	// Even with a usable fallback, a dead explicit binding must not silently
	// open the fallback. This is different from launcher target inference.
	fallback := filepath.Join(app.dataDir, "instances", "Other")
	if err := os.MkdirAll(fallback, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(selected); err != nil {
		t.Fatal(err)
	}
	checkFailure(other.ID, "pack_directory_missing")
	if err := app.repo.SetPackInstanceDir(ctx, other.ID, "relative-folder"); err != nil {
		t.Fatal(err)
	}
	checkFailure(other.ID, "pack_directory_invalid")
	if err := app.repo.SetPackInstanceDir(ctx, other.ID, root); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("desktop dispatch failed")
	app.SetDirectoryOpener(func(context.Context, string) error { return cause })
	_, err = app.OpenPackDirectory(ctx, other.ID)
	var domain *DomainError
	if !errors.As(err, &domain) || domain.Code != "directory_open_failed" || !errors.Is(err, cause) {
		t.Fatalf("opener failure lost: %v", err)
	}
}

func TestOpenPackDirectoryExistingDefaultDoesNotBind(t *testing.T) {
	db, app, packID, _ := newP7Fixture(t)
	defer db.Close()
	ctx := context.Background()
	target, err := app.PackRunTarget(ctx, packID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(target.MinecraftDir, 0o755); err != nil {
		t.Fatal(err)
	}
	app.SetDirectoryOpener(func(_ context.Context, dir string) error {
		if dir != target.MinecraftDir {
			t.Fatalf("wrong directory: %s", dir)
		}
		return nil
	})
	if _, err := app.OpenPackDirectory(ctx, packID); err != nil {
		t.Fatal(err)
	}
	pack, err := app.repo.GetPack(ctx, packID)
	if err != nil || pack.InstanceDir != "" {
		t.Fatalf("open changed binding: %+v %v", pack, err)
	}
}
