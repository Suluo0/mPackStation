package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/provider"
)

func TestParseModContentUsesBoundInstanceArchiveOffline(t *testing.T) {
	jar := buildMinimalJar(t)
	a, packID, modID := modContentFixtureWithJar(t, jar)
	ctx := context.Background()
	mod, err := a.repo.GetPackModInPack(ctx, packID, modID)
	if err != nil {
		t.Fatal(err)
	}
	instance := t.TempDir()
	if err := os.Mkdir(filepath.Join(instance, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(instance, "mods", mod.FileName), jar, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.repo.SetPackInstanceDir(ctx, packID, instance); err != nil {
		t.Fatal(err)
	}
	a.SetProviderRegistry(provider.NewRegistry())
	result, err := a.parseAndPersistModContent(ctx, packID, modID, "offline-local", nil)
	if err != nil {
		t.Fatalf("bound local archive should parse without provider: %v", err)
	}
	if result.ParsedCount == 0 {
		t.Fatal("local archive produced no content")
	}
}

func TestInstanceArchiveRejectsChangedBytesAndUnsafeName(t *testing.T) {
	jar := buildMinimalJar(t)
	a, packID, modID := modContentFixtureWithJar(t, jar)
	ctx := context.Background()
	mod, err := a.repo.GetPackModInPack(ctx, packID, modID)
	if err != nil {
		t.Fatal(err)
	}
	instance := t.TempDir()
	if err := os.Mkdir(filepath.Join(instance, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := a.repo.SetPackInstanceDir(ctx, packID, instance); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(instance, "mods", mod.FileName), []byte("changed bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.SetProviderRegistry(provider.NewRegistry())
	if _, err := a.fetchModJarBytes(ctx, mod); err == nil || !strings.Contains(err.Error(), "校验") {
		t.Fatalf("want checksum rejection, got %v", err)
	}
	for _, name := range []string{"../outside.jar", `..\outside.jar`, "/outside.jar"} {
		mod.FileName = name
		if _, err := a.fetchModJarBytes(ctx, mod); err == nil {
			t.Fatalf("accepted unsafe name %q", name)
		}
	}
}

func TestInstanceArchiveRejectsSymlinkEscape(t *testing.T) {
	jar := buildMinimalJar(t)
	a, packID, modID := modContentFixtureWithJar(t, jar)
	ctx := context.Background()
	mod, err := a.repo.GetPackModInPack(ctx, packID, modID)
	if err != nil {
		t.Fatal(err)
	}
	instance := t.TempDir()
	if err := os.Mkdir(filepath.Join(instance, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.jar")
	if err := os.WriteFile(outside, jar, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(instance, "mods", mod.FileName)); err != nil {
		t.Skipf("OS does not permit symlink creation: %v", err)
	}
	if err := a.repo.SetPackInstanceDir(ctx, packID, instance); err != nil {
		t.Fatal(err)
	}
	a.SetProviderRegistry(provider.NewRegistry())
	if _, err := a.fetchModJarBytes(ctx, mod); err == nil {
		t.Fatal("accepted archive outside instance mods directory")
	}
}
