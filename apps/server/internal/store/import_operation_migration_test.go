package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportPreviewMigrationPreservesLegacyRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema51.db")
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
	for _, migration := range migrations {
		if migration.version > 51 {
			break
		}
		if err := applyMigration(db, migration); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO import_previews(id,token_hash,input_hash,source,staged_path,expires_at,consumed_at,created_at,consumed_task_id)
		VALUES('old',?,?,'local_zip','legacy.mrpack',10,1,1,'old-task')`, strings.Repeat("a", 64), strings.Repeat("b", 64)); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	var fixed bool
	var inputHash, stagePath, taskID, packID string
	if err := upgraded.QueryRow(`SELECT input_fixed,input_hash,staged_path,consumed_task_id,result_pack_id FROM import_previews WHERE id='old'`).
		Scan(&fixed, &inputHash, &stagePath, &taskID, &packID); err != nil {
		t.Fatal(err)
	}
	if fixed || inputHash != strings.Repeat("b", 64) || stagePath != "legacy.mrpack" || taskID != "old-task" || packID != "" {
		t.Fatalf("legacy preview changed: %t, %s, %s, %s, %s", fixed, inputHash, stagePath, taskID, packID)
	}
	if _, err := upgraded.Exec(`UPDATE import_previews SET result_pack_id='target' WHERE id='old'`); err != nil {
		t.Fatal(err)
	}
	if _, err := upgraded.Exec(`UPDATE import_previews SET result_pack_id='another' WHERE id='old'`); err == nil {
		t.Fatal("import result may be overwritten")
	}
}
