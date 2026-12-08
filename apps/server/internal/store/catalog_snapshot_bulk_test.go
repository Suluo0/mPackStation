package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

func TestCatalogSourceSnapshotReadsAllSupportedRowsAtPackRevision(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "snapshot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewRepository(db)
	ctx := context.Background()
	for _, pack := range []string{"p", "other"} {
		if _, err := db.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES(?,?,1,1,1)`, pack, pack); err != nil {
			t.Fatal(err)
		}
	}
	for _, mod := range []struct{ id, pack, status string }{{"m", "p", "installed"}, {"removed", "p", "removed"}, {"other-mod", "other", "installed"}} {
		if _, err := db.Exec(`INSERT INTO pack_mods(id,pack_id,source,display_name,status,added_at,updated_at) VALUES(?,?,'local',?,?,1,1)`, mod.id, mod.pack, mod.id, mod.status); err != nil {
			t.Fatal(err)
		}
		var records []ModContentRecord
		for i := 0; i < 601; i++ {
			kind := []string{"item_model", "texture", "lang", "tag", "recipe", "item_icon"}[i%6]
			records = append(records, ModContentRecord{ID: fmt.Sprintf("%s-%04d", mod.id, i), PackID: mod.pack, ModID: mod.id, Modid: "demo", Version: "1", Kind: kind, Path: fmt.Sprintf("path/%04d", i), Payload: `{}`, ParsedAt: 1})
		}
		if err := repo.ReplaceModContent(ctx, mod.pack, mod.id, records); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := repo.CatalogSourceSnapshot(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Content) != 501 {
		t.Fatalf("lost supported rows past pagination boundary or leaked scope: %d", len(snapshot.Content))
	}
	for _, row := range snapshot.Content {
		if row.PackID != "p" || row.ModID != "m" || row.Kind == "item_icon" {
			t.Fatalf("wrong catalog input: %#v", row)
		}
	}
	if len(snapshot.Mods) != len(snapshot.Runs) {
		t.Fatal("member/run alignment changed")
	}
	var revision int64
	if err := db.QueryRow(`SELECT source_revision FROM pack_catalog_state WHERE pack_id='p'`).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	if snapshot.Revision != revision {
		t.Fatalf("snapshot revision %d != %d", snapshot.Revision, revision)
	}
}
