package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

func TestCompatibilityCatalogStagingKeepsOldDataUntilValidatedSwap(t *testing.T) {
	for _, scenario := range []string{"success", "changed source", "duplicate", "missing reference", "canceled"} {
		t.Run(scenario, func(t *testing.T) {
			db, err := Open(filepath.Join(t.TempDir(), "compatibility.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			repo := NewRepository(db)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			for _, pack := range []string{"p", "other"} {
				if _, err := db.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES(?,?,1,1,1)`, pack, pack); err != nil {
					t.Fatal(err)
				}
				old := Catalog{Revision: 1, BuiltAt: 1, Items: []CatalogItem{{ID: "demo:old", Evidence: "model", Source: "old", IconStatus: "missing"}}}
				if err := repo.ReplaceCatalog(ctx, pack, old, "old-"+pack); err != nil {
					t.Fatal(err)
				}
			}
			catalog := Catalog{Revision: 1, BuiltAt: 2}
			for i := 0; i < 650; i++ {
				catalog.Items = append(catalog.Items, CatalogItem{ID: fmt.Sprintf("demo:item_%03d", i), Evidence: "model", Source: "demo", IconStatus: "missing", Names: []CatalogName{{Locale: "zh_cn", Name: fmt.Sprint(i), Key: fmt.Sprint(i), Source: "demo"}}})
			}
			catalog.Icons = []CatalogIcon{{ItemID: "demo:item_000", Mime: "image/png", Data: []byte{1, 2, 3}, Width: 16, Height: 16, Source: "demo"}}
			catalog.Blocks = []CatalogBlock{{ID: "demo:block", Evidence: "model", Source: "demo", Names: []CatalogName{{Locale: "zh_cn", Name: "Block", Source: "demo"}}, ItemIDs: []string{"demo:item_000"}}}
			catalog.Tags = []CatalogTag{{Registry: "item", ID: "demo:tag", Status: "resolved", Names: []CatalogName{{Locale: "zh_cn", Name: "Tag", Source: "demo"}}, Definitions: []CatalogDefinition{{Source: "demo", Path: "tag.json", Payload: []byte(`{"values":["demo:item_000"]}`)}}, Entries: []CatalogTagEntry{{TargetKind: "member", TargetID: "demo:item_000", Required: true, Operation: "add"}}, Members: []string{"demo:item_000"}}}
			catalog.Recipes = []CatalogRecipe{{ID: "demo:recipe", Type: "demo:crafting", Source: "demo", Path: "recipe.json", Status: "parsed", Payload: []byte(`{}`), Refs: []CatalogRecipeRef{{Role: "output", Kind: "item", ID: "demo:item_000", Count: 1}}}}
			if scenario == "duplicate" {
				catalog.Items[640].ID = catalog.Items[0].ID
			}
			if scenario == "missing reference" {
				catalog.Blocks[0].ItemIDs = []string{"demo:absent"}
			}
			stage := newCompatibilityCatalogStage(repo, ctx)
			defer stage.cleanup()
			if err := stage.create(); err != nil {
				t.Fatal(err)
			}
			if err := stage.populate("p", catalog); err != nil {
				t.Fatal(err)
			}
			// At this point staging has committed multiple batches. The sole connection
			// is available for a user read and another write, while the old catalog is intact.
			var id string
			if err := db.QueryRow(`SELECT item_id FROM pack_catalog_items WHERE pack_id='p'`).Scan(&id); err != nil || id != "demo:old" {
				t.Fatalf("partially published staging: %s %v", id, err)
			}
			if scenario == "changed source" {
				if _, err := db.Exec(`UPDATE pack_catalog_state SET source_revision=2 WHERE pack_id='p'`); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "canceled" {
				cancel()
			}
			err = stage.publish("p", 1, catalog, "new", DirectCatalogPublication("p", 1))
			if scenario == "success" && err != nil {
				t.Fatal(err)
			}
			if scenario != "success" && err == nil {
				t.Fatal("invalid/incomplete catalog was published")
			}
			if scenario == "changed source" && !errors.Is(err, ErrConflict) {
				t.Fatalf("wrong conflict: %v", err)
			}
			if scenario == "canceled" && !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel ignored: %v", err)
			}
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM pack_catalog_items WHERE pack_id='p'`).Scan(&count); err != nil {
				t.Fatal(err)
			}
			expected := 1
			if scenario == "success" {
				expected = 650
			}
			if count != expected {
				t.Fatalf("catalog was partially replaced: %d", count)
			}
			var built int64
			if err := db.QueryRow(`SELECT built_at FROM pack_catalog_state WHERE pack_id='p'`).Scan(&built); err != nil {
				t.Fatal(err)
			}
			if (scenario == "success" && built != 2) || (scenario != "success" && built != 1) {
				t.Fatalf("wrong published state: %d", built)
			}
			if err := db.QueryRow(`SELECT item_id FROM pack_catalog_items WHERE pack_id='other'`).Scan(&id); err != nil || id != "demo:old" {
				t.Fatalf("other pack changed: %s %v", id, err)
			}
			if scenario == "success" {
				for _, table := range compatibilityCatalogTables {
					if err := db.QueryRow("SELECT COUNT(*) FROM " + table + " WHERE pack_id='p'").Scan(&count); err != nil || count == 0 {
						t.Fatalf("missing projection %s: %d %v", table, count, err)
					}
				}
			}
			stage.cleanup()
			if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_temp_master WHERE name LIKE ?`, stage.prefix+"%").Scan(&count); err != nil || count != 0 {
				t.Fatalf("temporary build not cleaned: %d %v", count, err)
			}
			rows, err := db.Query(`PRAGMA foreign_key_check`)
			if err != nil {
				t.Fatal(err)
			}
			if rows.Next() {
				t.Fatal("foreign key violation after swap")
			}
			rows.Close()
		})
	}
}
