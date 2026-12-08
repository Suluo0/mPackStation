package store

// Regression tests for B-13 (2026-10-13): provider credentials must not reach
// the database in the clear. The pre-fix PutSecret wrote the raw value into the
// ciphertext column with a hard-coded key_version of 1.

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"mpackstation/internal/platform"
)

func newSecretRepository(t *testing.T) (*Repository, *sql.DB, *platform.SecretBox) {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "secrets.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	box, err := platform.NewSecretBox(filepath.Join(t.TempDir(), "secretbox.key"))
	if err != nil {
		t.Fatal(err)
	}
	// Composition installs the process box at startup; the fixture does the
	// same so repositories built without an explicit box (reader views,
	// transactions) resolve this one instead of the user's key.
	previous, previousErr, installed := InstalledSecretBox()
	SetDefaultSecretBox(box, nil)
	t.Cleanup(func() {
		if installed {
			SetDefaultSecretBox(previous, previousErr)
			return
		}
		ResetDefaultSecretBox()
	})
	return NewRepositoryWithSecrets(db, box), db, box
}

func TestPutSecretNeverStoresPlaintext(t *testing.T) {
	repo, db, _ := newSecretRepository(t)
	ctx := context.Background()
	const secret = "curseforge-live-key"
	if err := repo.PutSecret(ctx, "curseforge_api_key", secret, 1); err != nil {
		t.Fatal(err)
	}
	var stored string
	var version int
	if err := db.QueryRowContext(ctx, `SELECT ciphertext, key_version FROM secrets WHERE key='curseforge_api_key'`).Scan(&stored, &version); err != nil {
		t.Fatal(err)
	}
	if stored == secret {
		t.Fatal("credential stored in plain text")
	}
	if version != platform.SecretVersionCurrent {
		t.Fatalf("key_version = %d, want %d", version, platform.SecretVersionCurrent)
	}
	opened, err := repo.GetSecret(ctx, "curseforge_api_key")
	if err != nil {
		t.Fatal(err)
	}
	if opened != secret {
		t.Fatalf("round trip = %q, want %q", opened, secret)
	}
}

// A database copied from an older installation still yields its key; the next
// write upgrades the row to the sealed envelope.
func TestGetSecretReadsLegacyPlaintextRow(t *testing.T) {
	repo, db, _ := newSecretRepository(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT INTO secrets(key,ciphertext,key_version,updated_at) VALUES('curseforge_api_key','legacy-key',1,1)`); err != nil {
		t.Fatal(err)
	}
	opened, err := repo.GetSecret(ctx, "curseforge_api_key")
	if err != nil {
		t.Fatal(err)
	}
	if opened != "legacy-key" {
		t.Fatalf("legacy read = %q", opened)
	}
	if err := repo.PutSecret(ctx, "curseforge_api_key", "legacy-key", 2); err != nil {
		t.Fatal(err)
	}
	var version int
	if err := db.QueryRowContext(ctx, `SELECT key_version FROM secrets WHERE key='curseforge_api_key'`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != platform.SecretVersionCurrent {
		t.Fatalf("rewritten legacy version = %d, want %d", version, platform.SecretVersionCurrent)
	}
}

// Without a sealing key the write is refused rather than downgraded to plain
// text.
func TestPutSecretFailsClosedWithoutSealingKey(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "secrets.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := &Repository{db: db, secretsErr: platform.ErrSecretBoxUnavailable}
	if err := repo.PutSecret(context.Background(), "curseforge_api_key", "key", 1); !errors.Is(err, platform.ErrSecretBoxUnavailable) {
		t.Fatalf("put without box = %v, want ErrSecretBoxUnavailable", err)
	}
	var count int
	if err := db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM secrets`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("failed closed write still produced %d rows", count)
	}
}

func TestGetSecretAbsentReturnsEmpty(t *testing.T) {
	repo, _, _ := newSecretRepository(t)
	value, err := repo.GetSecret(context.Background(), "missing")
	if err != nil || value != "" {
		t.Fatalf("absent secret = %q err %v", value, err)
	}
}
