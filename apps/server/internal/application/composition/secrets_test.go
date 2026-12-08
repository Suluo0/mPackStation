package composition

// Regression test for B-13 (2026-10-13, second pass): composition owns the
// sealing key and must install it before any repository is built. Without this
// step the read-only reader view that the server opens at startup cannot
// decrypt stored credentials.

import (
	"context"
	"mpackstation/internal/config"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"mpackstation/internal/store"
)

func TestHTTPInstallsProcessSecretBox(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "secretbox.key")
	previous := SecretKeyPath
	SecretKeyPath = func() string { return keyPath }
	t.Cleanup(func() {
		SecretKeyPath = previous
		store.ResetDefaultSecretBox()
	})

	db, err := store.Open(filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	reader, err := store.OpenReadOnly(filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })

	services, err := HTTP(db, reader, nil, nil, config.Default())
	if err != nil {
		t.Fatalf("assemble application: %v", err)
	}
	box, boxErr, installed := store.InstalledSecretBox()
	if !installed {
		t.Fatal("composition did not install a sealing box")
	}
	if box == nil || boxErr != nil {
		t.Fatalf("installed box = %v err %v", box, boxErr)
	}
	// A repository built afterwards through the production reader constructor
	// must seal and open with that box.
	repo := store.NewRepositoryWithReader(db, reader)
	ctx := context.Background()
	if err := repo.PutSecret(ctx, "composition-fixture", "synthetic", 1); err != nil {
		t.Fatalf("repository built after composition cannot seal: %v", err)
	}
	value, err := repo.GetSecret(ctx, "composition-fixture")
	if err != nil || value != "synthetic" {
		t.Fatalf("round trip after composition = %q err %v", value, err)
	}
	if services.API == nil {
		t.Fatal("composition produced no API service")
	}
	// The key lives outside the database and is created owner-only where the OS
	// honours POSIX bits; on Windows the ACL check needs an explicit change and
	// is recorded as a platform limitation (see platform/secretbox_test.go).
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("sealing key missing: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("sealing key mode = %v, want owner-only", info.Mode().Perm())
	}
}
