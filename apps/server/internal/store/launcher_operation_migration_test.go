package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestLauncherOperationMigrationPreservesSession(t *testing.T) {
	for _, previous := range []int{49, 50} {
		t.Run(fmt.Sprintf("schema%d", previous), func(t *testing.T) {
			launcherMigrationFixture(t, previous)
		})
	}
}

func launcherMigrationFixture(t *testing.T, previous int) {
	path := filepath.Join(t.TempDir(), "schema50.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := configure(db); err != nil {
		t.Fatal(err)
	}
	if err := ensureMigrationTable(db); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if err := applyMigrationBatch(db, migrations[:previous]); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	if err := repo.CreateRunSession(context.Background(), RunSessionRecord{ID: "existing-session", VersionID: "1.20.1", Status: "lost", StartedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		db, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		repo = NewRepository(db)
		session, err := repo.GetRunSession(context.Background(), "existing-session")
		if err != nil || session.Status != "lost" {
			t.Fatalf("previous session changed: %#v, %v", session, err)
		}
		var version int
		if err := db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil || version != CurrentSchemaVersion {
			t.Fatalf("version=%d, %v", version, err)
		}
		if err := CheckIntegrity(db); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
