package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunArtifactUpgradeRebuildIsolationAndRollback(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v57.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	legacy.SetMaxOpenConns(1)
	if err = configure(legacy); err != nil {
		t.Fatal(err)
	}
	if err = ensureMigrationTable(legacy); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if err = applyMigrationBatch(legacy, migrations[:57]); err != nil {
		t.Fatal(err)
	}
	if _, err = legacy.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at)
		VALUES('one','one',1,1,1),('two','two',1,1,1)`); err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 64)
	for i, a := range []struct{ id, pack, kind, status string }{
		{"old", "one", "mrpack", "ready"}, {"new", "one", "mrpack", "ready"},
		{"zip", "one", "zip", "ready"}, {"bad", "one", "mrpack", "failed"},
		{"other", "two", "mrpack", "ready"},
	} {
		if _, err = legacy.Exec(`INSERT INTO artifacts(id,pack_id,path,file_name,sha256,size_bytes,kind,status,created_at)
			VALUES(?,?,'output','file',?,1,?,?,?)`, a.id, a.pack, sha, a.kind, a.status, i+1); err != nil {
			t.Fatal(err)
		}
	}
	if err = legacy.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewRepository(db)
	assertSelected := func(pack, want string) {
		t.Helper()
		if got, err := repo.RunArtifactID(ctx, pack); err != nil || got != want {
			t.Fatalf("selection for %s: %s, want %s: %v", pack, got, want, err)
		}
	}
	assertSelected("one", "new")
	assertSelected("two", "other")
	old, err := repo.GetArtifact(ctx, "old")
	if err != nil {
		t.Fatal(err)
	}
	if err = repo.SelectRunArtifact(ctx, old); err != nil {
		t.Fatal(err)
	}
	assertSelected("one", "old")
	sentinel := errors.New("interrupted")
	err = repo.WithTx(ctx, func(tx *Repository) error {
		next := old
		next.ID = "new"
		if err := tx.SelectRunArtifact(ctx, next); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	for _, id := range []string{"other", "bad", "zip", "missing"} {
		invalid := old
		invalid.ID = id
		if err := repo.SelectRunArtifact(ctx, invalid); !errors.Is(err, ErrConflict) {
			t.Fatalf("allowed %s as run artifact: %v", id, err)
		}
	}
	if _, err := db.Exec("UPDATE pack_run_artifacts SET artifact_id='other' WHERE pack_id='one'"); err == nil {
		t.Fatal("cross-pack artifact reference accepted")
	}
	assertSelected("one", "old")
	assertSelected("two", "other")
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	repo = NewRepository(reopened)
	assertSelected("one", "old")
	if _, err = reopened.Exec("DELETE FROM packs WHERE id='one'"); err != nil {
		t.Fatal(err)
	}
	assertSelected("one", "")
	assertSelected("two", "other")
	if err = CheckIntegrity(reopened); err != nil {
		t.Fatal(err)
	}
}
