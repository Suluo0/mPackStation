package service

// Regression test for B-13 (2026-10-13, second pass): the production
// constructor chain must carry the sealing box. service.New is what composition
// calls with the read-only reader the server opens at startup; the first fix
// only proved the store-level constructor with an explicit box.

import (
	"context"
	"path/filepath"
	"testing"

	"mpackstation/internal/platform"
	"mpackstation/internal/store"
)

func TestNewAPIRepositorySealsCredentials(t *testing.T) {
	dir := t.TempDir()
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

	previous, previousErr, installed := store.InstalledSecretBox()
	box, err := platform.NewSecretBox(filepath.Join(dir, "secretbox.key"))
	if err != nil {
		t.Fatal(err)
	}
	store.SetDefaultSecretBox(box, nil)
	t.Cleanup(func() {
		if installed {
			store.SetDefaultSecretBox(previous, previousErr)
			return
		}
		store.ResetDefaultSecretBox()
	})

	api := New(db, reader)
	if api == nil || api.repo == nil {
		t.Fatal("service.New built no repository")
	}
	ctx := context.Background()
	const secret = "synthetic-fixture"
	if err := api.repo.PutSecret(ctx, "curseforge_api_key", secret, 1); err != nil {
		t.Fatalf("production service repository cannot seal: %v", err)
	}
	var stored string
	if err := db.QueryRowContext(ctx, `SELECT ciphertext FROM secrets WHERE key='curseforge_api_key'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == secret {
		t.Fatal("production service repository stored the credential in plain text")
	}
	value, err := api.repo.GetSecret(ctx, "curseforge_api_key")
	if err != nil {
		t.Fatalf("production service repository cannot open: %v", err)
	}
	if value != secret {
		t.Fatalf("round trip = %q", value)
	}
	// The reader-routed view is the one the server actually uses; it must agree.
	if err := api.repo.WithReadTx(ctx, func(tx *store.Repository) error {
		value, err := tx.GetSecret(ctx, "curseforge_api_key")
		if err != nil {
			return err
		}
		if value != secret {
			t.Errorf("read transaction value = %q", value)
		}
		return nil
	}); err != nil {
		t.Fatalf("read transaction: %v", err)
	}
}
