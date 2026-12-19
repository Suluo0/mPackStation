package store

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A new file object owner must join the reference graph before reclamation.
func TestFileReferenceGraphIncludesEveryOwner(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	var view string
	if err := f.db.QueryRow("SELECT sql FROM sqlite_schema WHERE name='file_object_references'").Scan(&view); err != nil {
		t.Fatal(err)
	}
	rows, err := f.db.Query(`SELECT s.name,k."from" FROM sqlite_schema s JOIN pragma_foreign_key_list(s.name) k
 WHERE s.type='table' AND k."table"='file_objects' AND s.name<>'file_locations'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var table, col string
		if err := rows.Scan(&table, &col); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(view, fmt.Sprintf("SELECT %s AS file_id FROM %s WHERE %s IS NOT NULL", col, table, col)) {
			t.Fatal("missing file owner", table, col)
		}
		n++
	}
	if n < 11 || rows.Err() != nil {
		t.Fatal(n, rows.Err())
	}
}

func TestRetiringIconsProtectsCurrentAndUnrelatedOwners(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := t.Context()
	c := Catalog{BuiltAt: 1}
	for _, id := range []string{"old", "shared", "source"} {
		c.Items = append(c.Items, CatalogItem{ID: "demo:" + id})
		sha := strings.Repeat("1", 40)
		if id == "shared" {
			sha = strings.Repeat("2", 40)
		} else if id == "source" {
			sha = strings.Repeat("3", 40)
		}
		c.Icons = append(c.Icons, CatalogIcon{Data: []byte(id), ItemID: "demo:" + id, Mime: "image/png", Width: 16, Height: 16, SHA1: sha, Location: "blobs/" + sha[:2] + "/" + sha})
	}
	publishQueryFixture(t, f, c, "icons")
	// Different names force a self-contained projection so no base pins the old one.
	c.Items[1].Names = []CatalogName{{Name: "updated", Locale: "en_us"}}
	publishQueryFixture(t, f, Catalog{BuiltAt: 2, Items: c.Items[1:2], Icons: c.Icons[1:2]}, "shared")
	if _, err := f.db.Exec(`INSERT INTO pack_content_sources(pack_id,id,kind,created_at) VALUES('journal-pack','owner','document',1);
 INSERT INTO source_inputs(pack_id,source_id,input_no,file_id,role,logical_path,provenance)
 SELECT 'journal-pack','owner',0,file_id,'primary','original','{}' FROM file_locations WHERE location LIKE 'blobs/33/%'`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(8 * 24 * time.Hour).UnixMilli()
	if n, err := f.repo.PruneSupersededCatalogProjection(ctx, now, now); err != nil || n == 0 {
		t.Fatal("retire", n, err)
	}
	if n := tagMemberRows(t, f.db, "SELECT count(*) FROM released_icon_locations"); n != 3 {
		t.Fatal(n)
	}
	files, err := f.repo.CollectibleCacheFiles(ctx, now)
	if err != nil || len(files) != 1 || files[0].Path != c.Icons[0].Location {
		t.Fatal(files, err)
	}
	if err = CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}
