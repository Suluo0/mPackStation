package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogGenerationBatchesPublishOnlyCompleteCurrentInputs(t *testing.T) {
	for _, scenario := range []string{"success", "config changed", "parse changed", "write failed"} {
		t.Run(scenario, func(t *testing.T) {
			db, err := Open(filepath.Join(t.TempDir(), "catalog.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			repo := NewRepository(db)
			ctx := context.Background()
			exec := func(query string, args ...any) {
				t.Helper()
				if _, err := db.Exec(query, args...); err != nil {
					t.Fatal(err)
				}
			}
			exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('p','Pack',1,1,1)`)
			exec(`INSERT INTO pack_mods(id,pack_id,source,display_name,status,added_at,updated_at) VALUES('m','p','local','Mod','installed',1,1)`)
			err = repo.EnsurePackSelection(ctx, PackScopedSelection{PackID: "p", PackModID: "m", ModID: "demo", SelectionID: "selection", VersionID: "version", SourceID: "source", ManifestSHA256: strings.Repeat("a", 64), Acquisition: "local", VersionStatus: "ready", CreatedAt: 1})
			if err != nil {
				t.Fatal(err)
			}
			exec(`INSERT INTO parse_runs(pack_id,id,source_id,phase,config_revision,parser_version,execution_status,completeness,created_at) VALUES('p','run','source','metadata',1,'test','succeeded','complete',1)`)
			var revision int64
			if err := db.QueryRow(`SELECT source_revision FROM pack_catalog_state WHERE pack_id='p'`).Scan(&revision); err != nil {
				t.Fatal(err)
			}
			old := Catalog{Revision: revision, BuiltAt: 1, Items: []CatalogItem{{ID: "demo:old"}}}
			if err := repo.PublishCatalogGeneration(ctx, "p", 1, old, "test", "old"); err != nil {
				t.Fatal(err)
			}
			var oldID string
			if err := db.QueryRow(`SELECT current_generation_id FROM packs WHERE id='p'`).Scan(&oldID); err != nil {
				t.Fatal(err)
			}
			catalog := Catalog{Revision: revision, BuiltAt: 2}
			for i := 0; i < 650; i++ {
				catalog.Items = append(catalog.Items, CatalogItem{ID: fmt.Sprintf("demo:item_%03d", i), Names: []CatalogName{{Locale: "zh_cn", Name: fmt.Sprint(i)}}})
			}
			catalog.Icons = []CatalogIcon{{ItemID: "demo:item_000", Mime: "image/png", Data: []byte("icon bytes"), Width: 16, Height: 16}}
			switch scenario {
			case "config changed":
				exec(`CREATE TRIGGER change_config AFTER INSERT ON catalog_entries WHEN NEW.generation_id<>` + quoteCatalogTest(oldID) + ` BEGIN UPDATE packs SET config_revision=config_revision+1 WHERE id='p'; END`)
			case "parse changed":
				exec(`CREATE TRIGGER change_run AFTER INSERT ON catalog_entries WHEN NEW.generation_id<>` + quoteCatalogTest(oldID) + ` BEGIN INSERT OR IGNORE INTO parse_runs(pack_id,id,source_id,phase,config_revision,parser_version,execution_status,completeness,created_at) VALUES('p','new-run','source','metadata',1,'test','succeeded','complete',2); END`)
			case "write failed":
				// This row comes after at least one committed batch; no partial generation
				// may become visible even when earlier batches cannot be rolled back.
				keyID := NewScopedID("key", "p", "item_model\x00item\x00demo:item_300")
				exec(`CREATE TRIGGER reject_late_row BEFORE INSERT ON catalog_entries WHEN NEW.key_id=` + quoteCatalogTest(keyID) + ` BEGIN SELECT RAISE(ABORT,'late write failed'); END`)
			}
			err = repo.PublishCatalogGeneration(ctx, "p", 1, catalog, "test", "new")
			if scenario == "success" && err != nil {
				t.Fatal(err)
			}
			if scenario != "success" && err == nil {
				t.Fatal("invalid or incomplete generation was published")
			}
			if (scenario == "config changed" || scenario == "parse changed") && !errors.Is(err, ErrConflict) {
				t.Fatalf("expected conflict, got %v", err)
			}
			var currentID, oldStatus, newStatus string
			var entries int
			if err := db.QueryRow(`SELECT current_generation_id FROM packs WHERE id='p'`).Scan(&currentID); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT status FROM catalog_generations WHERE pack_id='p' AND id=?`, oldID).Scan(&oldStatus); err != nil {
				t.Fatal(err)
			}
			newID := NewScopedID("generation", "p", fmt.Sprintf("%d\x00%d\x00%d\x00%s", 1, revision, 2, "new"))
			if err := db.QueryRow(`SELECT status FROM catalog_generations WHERE pack_id='p' AND id=?`, newID).Scan(&newStatus); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM catalog_entries WHERE pack_id='p' AND generation_id=?`, newID).Scan(&entries); err != nil {
				t.Fatal(err)
			}
			if scenario == "success" {
				if currentID != newID || oldStatus != "superseded" || newStatus != "ready" || entries != 650 {
					t.Fatalf("publication mismatch: %s %s %s %d", currentID, oldStatus, newStatus, entries)
				}
				var icons int
				if err := db.QueryRow(`SELECT COUNT(*) FROM catalog_icons WHERE generation_id=?`, newID).Scan(&icons); err != nil || icons != 1 {
					t.Fatalf("icon not published: %d, %v", icons, err)
				}
			} else {
				if currentID != oldID || oldStatus != "ready" || newStatus != "failed" || entries == 0 {
					t.Fatalf("old catalog or batch persistence changed: %s %s %s %d", currentID, oldStatus, newStatus, entries)
				}
			}
			rows, err := db.Query(`PRAGMA foreign_key_check`)
			if err != nil {
				t.Fatal(err)
			}
			if rows.Next() {
				t.Fatal("catalog foreign key violation")
			}
			rows.Close()
		})
	}
}

func quoteCatalogTest(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }

func TestCatalogGenerationRejectsCallerTransaction(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "nested.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewRepository(db)
	err = repo.WithTx(context.Background(), func(tx *Repository) error {
		return tx.PublishCatalogGeneration(context.Background(), "p", 1, Catalog{}, "test", "")
	})
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("outer transaction can retain write lock: %v", err)
	}
}

func TestCatalogTagDiagnosticsKeepRegistryInIdentity(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "tag-identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('p','Pack',1,1,1)`); err != nil {
		t.Fatal(err)
	}
	var revision int64
	if err := db.QueryRow(`SELECT source_revision FROM pack_catalog_state WHERE pack_id='p'`).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	catalog := Catalog{Revision: revision, BuiltAt: 1, Tags: []CatalogTag{
		{Registry: "item", ID: "demo:ores", Status: "partial", Diagnostics: []string{"missing item tag"}},
		{Registry: "block", ID: "demo:ores", Status: "partial", Diagnostics: []string{"missing block tag"}},
	}}
	if err := NewRepository(db).PublishCatalogGeneration(context.Background(), "p", 1, catalog, "test", "tags"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM catalog_tag_issues WHERE pack_id='p'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("item/block diagnostics collided: %d", count)
	}
}
