package store

import (
	"context"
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
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	if err := repo.CreateRunSession(context.Background(), RunSessionRecord{ID: "existing-session", VersionID: "1.20.1", Status: "lost", StartedAt: 1}); err != nil {
		t.Fatal(err)
	}
	// The previous schema differs only by this new table. Restore that precise
	// fixture shape, then exercise the normal migration runner and checksums.
	if _, err := db.Exec(`DROP TABLE launcher_operations`); err != nil {
		t.Fatal(err)
	}
	if previous == 49 {
		for _, column := range []string{"expected_parser_version", "expected_environment_sha256", "source_rules_version", "condition_rules_version"} {
			if _, err := db.Exec(`ALTER TABLE catalog_generation_sources DROP COLUMN ` + column); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version>?`, previous); err != nil {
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
		if err := db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil || version != 51 {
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
