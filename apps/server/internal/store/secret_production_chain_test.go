package store

// Regression tests for B-13 (2026-10-13, second pass): the sealing box must
// reach every repository view built by the production constructors, not only
// the one that receives it explicitly.
//
// The first fix propagated the box through NewRepositoryWithSecrets but left
// NewRepositoryWithReader, WithTx and WithReadTx building a bare
// &Repository{db: ...}. In production the server opens a read-only reader, so
// every credential read and write failed closed with "secret box unavailable".

import (
	"context"
	"path/filepath"
	"testing"

	"mpackstation/internal/platform"
)

// The review regression: a repository built exactly like service.New builds it
// must decrypt what another view of the same database sealed, and must be able
// to seal on its own.
func TestSecretProductionReaderKeepsSealingBox(t *testing.T) {
	repo, db, _ := newSecretRepository(t)
	ctx := context.Background()
	if err := repo.PutSecret(ctx, "review-fixture", "synthetic-fixture", 1); err != nil {
		t.Fatal(err)
	}
	dir, err := repo.DatabaseDir(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := OpenReadOnly(filepath.Join(dir, "secrets.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	production := NewRepositoryWithReader(db, reader)
	value, err := production.GetSecret(ctx, "review-fixture")
	if err != nil {
		t.Errorf("production reader cannot decrypt stored fixture: %v", err)
	}
	if value != "synthetic-fixture" {
		t.Errorf("reader view value = %q", value)
	}
	if err := production.PutSecret(ctx, "other-fixture", "synthetic-fixture", 2); err != nil {
		t.Fatalf("production repository cannot seal fixture: %v", err)
	}
}

// An explicitly injected box must win over the process default, and the two
// must not be confused: an explicit box is for callers that own their key.
func TestSecretExplicitBoxOverridesProcessDefault(t *testing.T) {
	_, db, _ := newSecretRepository(t)
	other, err := platform.NewSecretBox(filepath.Join(t.TempDir(), "other.key"))
	if err != nil {
		t.Fatal(err)
	}
	repo := NewRepositoryWithReaderAndSecrets(db, nil, other)
	ctx := context.Background()
	if err := repo.PutSecret(ctx, "explicit", "synthetic", 1); err != nil {
		t.Fatal(err)
	}
	// The process default (the fixture box) must not be able to open a row
	// sealed with another key.
	_, _, installed := InstalledSecretBox()
	if !installed {
		t.Fatal("fixture did not install a process box")
	}
	defaultView := NewRepository(db)
	if _, err := defaultView.GetSecret(ctx, "explicit"); err == nil {
		t.Fatal("row sealed with an explicit box opened with the default box")
	}
	if got, err := repo.GetSecret(ctx, "explicit"); err != nil || got != "synthetic" {
		t.Fatalf("explicit box round trip = %q err %v", got, err)
	}
}

// Transactions are repository views like any other; losing the box there broke
// every credential read inside a unit of work.
func TestSecretWriteTransactionKeepsSealingBox(t *testing.T) {
	repo, _, _ := newSecretRepository(t)
	ctx := context.Background()
	if err := repo.PutSecret(ctx, "review-fixture", "synthetic-fixture", 1); err != nil {
		t.Fatal(err)
	}
	err := repo.WithTx(ctx, func(tx *Repository) error {
		value, err := tx.GetSecret(ctx, "review-fixture")
		if err != nil {
			return err
		}
		if value != "synthetic-fixture" {
			t.Errorf("transaction read = %q", value)
		}
		return tx.PutSecret(ctx, "tx-fixture", "synthetic-fixture", 2)
	})
	if err != nil {
		t.Fatalf("write transaction lost secret adapter: %v", err)
	}
	if _, err := repo.GetSecret(ctx, "tx-fixture"); err != nil {
		t.Fatalf("committed transaction write unreadable: %v", err)
	}
}

func TestSecretReadTransactionKeepsSealingBox(t *testing.T) {
	repo, _, _ := newSecretRepository(t)
	ctx := context.Background()
	if err := repo.PutSecret(ctx, "review-fixture", "synthetic-fixture", 1); err != nil {
		t.Fatal(err)
	}
	err := repo.WithReadTx(ctx, func(tx *Repository) error {
		_, err := tx.GetSecret(ctx, "review-fixture")
		return err
	})
	if err != nil {
		t.Fatalf("read transaction lost secret adapter: %v", err)
	}
}

// A nested transaction reuses the outer repository, so the box is inherited by
// construction — this guards the savepoint path against a future rewrite that
// rebuilds the repository.
func TestSecretNestedTransactionKeepsSealingBox(t *testing.T) {
	repo, _, _ := newSecretRepository(t)
	ctx := context.Background()
	if err := repo.PutSecret(ctx, "nested-fixture", "synthetic-fixture", 1); err != nil {
		t.Fatal(err)
	}
	err := repo.WithTx(ctx, func(tx *Repository) error {
		return tx.WithTx(ctx, func(inner *Repository) error {
			value, err := inner.GetSecret(ctx, "nested-fixture")
			if err != nil {
				return err
			}
			if value != "synthetic-fixture" {
				t.Errorf("nested read = %q", value)
			}
			return nil
		})
	})
	if err != nil {
		t.Fatalf("nested transaction lost secret adapter: %v", err)
	}
}

// A read-only view must refuse to degrade: sealing is impossible without a
// writable database, and opening a sealed row with the wrong key must be an
// error rather than a garbage string.
func TestSecretReaderViewRejectsForeignKey(t *testing.T) {
	repo, db, box := newSecretRepository(t)
	ctx := context.Background()
	if err := repo.PutSecret(ctx, "foreign", "synthetic-fixture", 1); err != nil {
		t.Fatal(err)
	}
	other, err := platform.NewSecretBox(filepath.Join(t.TempDir(), "foreign.key"))
	if err != nil {
		t.Fatal(err)
	}
	if sealed, err := box.Seal("synthetic-fixture"); err != nil {
		t.Fatal(err)
	} else if _, err := db.ExecContext(ctx,
		`UPDATE secrets SET ciphertext=?, key_version=? WHERE key='foreign'`,
		sealed, platform.SecretVersionCurrent); err != nil {
		t.Fatal(err)
	}
	foreign := NewRepositoryWithReaderAndSecrets(db, nil, other)
	if _, err := foreign.GetSecret(ctx, "foreign"); err == nil {
		t.Fatal("sealed row opened with a foreign key")
	}
}

// Fail-closed propagation: a repository whose box failed to load must not
// silently start writing plain text through a transaction or reader view.
func TestSecretViewsFailClosedWhenBoxUnavailable(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "secrets.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	defer ResetDefaultSecretBox()
	SetDefaultSecretBox(nil, platform.ErrSecretBoxUnavailable)

	ctx := context.Background()
	if err := NewRepository(db).PutSecret(ctx, "blocked", "key", 1); err == nil {
		t.Fatal("plain repository wrote without a box")
	}
	if err := NewRepository(db).WithTx(ctx, func(tx *Repository) error {
		return tx.PutSecret(ctx, "blocked", "key", 1)
	}); err == nil {
		t.Fatal("transaction wrote without a box")
	}
	// A sealed row that cannot be opened is an error, never a silent empty
	// string: without the key the caller must not treat "no credential" and
	// "undecryptable credential" as the same thing.
	sealer, err := platform.NewSecretBox(filepath.Join(t.TempDir(), "sealer.key"))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := sealer.Seal("synthetic-fixture")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO secrets(key,ciphertext,key_version,updated_at) VALUES('sealed',?,?,1)`,
		sealed, platform.SecretVersionCurrent); err != nil {
		t.Fatal(err)
	}
	if err := NewRepository(db).WithReadTx(ctx, func(tx *Repository) error {
		_, err := tx.GetSecret(ctx, "sealed")
		return err
	}); err == nil {
		t.Fatal("read transaction opened a sealed row without a box")
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM secrets`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	// Only the row inserted directly by this fixture exists; no repository view
	// wrote anything.
	if count != 1 {
		t.Fatalf("fail-closed repositories produced %d extra rows, want only the fixture row", count)
	}
}

// The legacy v1 row is still readable through every view: an installation
// upgraded from before at-rest encryption must keep working.
func TestSecretLegacyRowReadableThroughReaderAndTransaction(t *testing.T) {
	_, db, _ := newSecretRepository(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO secrets(key,ciphertext,key_version,updated_at) VALUES('legacy','legacy-key',1,1)`); err != nil {
		t.Fatal(err)
	}
	production := NewRepositoryWithReaderAndSecrets(db, db, nil)
	if value, err := production.GetSecret(ctx, "legacy"); err != nil || value != "legacy-key" {
		t.Fatalf("legacy read through reader view = %q err %v", value, err)
	}
	if err := production.WithTx(ctx, func(tx *Repository) error {
		value, err := tx.GetSecret(ctx, "legacy")
		if err != nil || value != "legacy-key" {
			t.Errorf("legacy read through transaction = %q err %v", value, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("legacy read in transaction: %v", err)
	}
}
