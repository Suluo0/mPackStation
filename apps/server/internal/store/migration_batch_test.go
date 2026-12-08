package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrationBatchRollsBackEarlierDDLAndReceipts(t *testing.T) {
	for _, failure := range []string{
		`INSERT INTO missing_table VALUES(1)`,
		`CREATE TABLE child(parent_id INTEGER REFERENCES parent(id) DEFERRABLE INITIALLY DEFERRED); INSERT INTO child VALUES(42)`,
	} {
		t.Run(failure, func(t *testing.T) {
			db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "batch.db"))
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
			if _, err := db.Exec(`CREATE TABLE existing(id INTEGER PRIMARY KEY); INSERT INTO existing VALUES(7)`); err != nil {
				t.Fatal(err)
			}
			pending := []migration{
				{version: 1, name: "first", hash: strings.Repeat("a", 64), sql: `CREATE TABLE parent(id INTEGER PRIMARY KEY)`},
				{version: 2, name: "second", hash: strings.Repeat("b", 64), sql: failure},
			}
			if err := applyMigrationBatch(db, pending); err == nil {
				t.Fatal("accepted invalid batch")
			}
			var created, receipts, retained int
			if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('parent','child')`).Scan(&created); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT count(*) FROM schema_migrations`).Scan(&receipts); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT id FROM existing`).Scan(&retained); err != nil {
				t.Fatal(err)
			}
			if created != 0 || receipts != 0 || retained != 7 {
				t.Fatal(created, receipts, retained)
			}
		})
	}
}

func TestCurrentSchemaStartupStillRejectsBrokenReferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an external writer that bypassed the production connection's FK guard.
	if _, err := db.Exec(`PRAGMA foreign_keys=OFF`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO pack_catalog_state(pack_id) VALUES('missing-pack')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if reopened != nil {
		reopened.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "foreign key violation") {
		t.Fatal("current schema skipped integrity check", err)
	}
}
