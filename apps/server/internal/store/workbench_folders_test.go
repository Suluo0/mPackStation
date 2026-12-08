package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestWorkbenchFolderUpgradeFrom33PreservesLegacyCategoriesAndReopens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if db != nil {
			_ = db.Close()
		}
	}()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA foreign_keys=ON`); err != nil {
		t.Fatal(err)
	}
	if err := ensureMigrationTable(db); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.version > 33 {
			break
		}
		if err := applyMigration(db, m); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO packs(id,name,mc_version,loader,created_at,updated_at,last_edited_at) VALUES('folder-pack','Folders','1.20.1','fabric',1,1,1)`); err != nil {
		t.Fatal(err)
	}
	for i, category := range []string{"Tech", "tech", "科技/机器"} {
		if _, err := db.Exec(`INSERT INTO pack_mods(id,pack_id,source,display_name,file_name,status,category,added_at,updated_at) VALUES(?,'folder-pack','local','Old','old.jar','disabled',?,1,1)`, NewScopedID("mod", "folder-pack", string(rune('a'+i))), category); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	r := NewRepository(db)
	folders, err := r.ListWorkbenchFolders(context.Background(), "folder-pack", "mods")
	if err != nil || len(folders) != 3 {
		t.Fatalf("legacy folders: %#v %v", folders, err)
	}
	keys := map[string]bool{}
	for _, f := range folders {
		keys[f.CategoryKey] = true
		if f.ParentID != "" || f.Name != f.CategoryKey {
			t.Fatalf("legacy label changed: %#v", f)
		}
	}
	for _, key := range []string{"Tech", "tech", "科技/机器"} {
		if !keys[key] {
			t.Fatal("category lost", key)
		}
	}
	root := WorkbenchFolderRecord{ID: "wdir-empty", PackID: "folder-pack", Area: "items", Name: "空目录", CreatedAt: 1, UpdatedAt: 1}
	if err := r.CreateWorkbenchFolder(context.Background(), root, "create-empty"); err != nil {
		t.Fatal(err)
	}
	root.ID, root.ParentID, root.Name = "wdir-child", "wdir-empty", "子目录"
	if err := r.CreateWorkbenchFolder(context.Background(), root, "create-child"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	folders, err = NewRepository(db).ListWorkbenchFolders(context.Background(), "folder-pack", "items")
	if err != nil || len(folders) != 2 {
		t.Fatalf("directories not persisted: %#v %v", folders, err)
	}
	var version, count int
	if err := db.QueryRow(`SELECT MAX(version),count(*) FROM schema_migrations`).Scan(&version, &count); err != nil || version != CurrentSchemaVersion || count != CurrentSchemaVersion {
		t.Fatalf("migration replay: %d/%d %v", version, count, err)
	}
}
