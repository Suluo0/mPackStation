package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func TestPruneFailedCatalogProjectionPreservesPublishedGenerationsAndEvidence(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	old := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:old"}}}, "old")
	current := publishQueryFixture(t, f, Catalog{BuiltAt: 2, Items: []CatalogItem{{ID: "demo:current"}}}, "current")
	state, err := f.repo.ReadCatalogState(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	revision, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`CREATE TRIGGER refuse_generation_pointer BEFORE UPDATE OF current_generation_id ON packs
BEGIN SELECT RAISE(ABORT,'test final publication failure'); END`); err != nil {
		t.Fatal(err)
	}
	catalog := Catalog{BuiltAt: 3, Revision: state.SourceRevision,
		Items: []CatalogItem{{ID: "demo:failed", Evidence: "reference", IconStatus: "missing", Names: []CatalogName{{Locale: "zh_cn", Name: "竹子"}}}},
		Tags:  []CatalogTag{{ID: "demo:plants", Registry: "item", Status: "resolved", Members: []string{"demo:failed"}}},
		Recipes: []CatalogRecipe{{ID: "demo:recipe", Type: "minecraft:crafting_shapeless", Status: "parsed",
			Payload: json.RawMessage(`{"type":"minecraft:crafting_shapeless"}`)}},
	}
	if err := f.repo.PublishCatalogGeneration(ctx, "journal-pack", revision, catalog, "test", "fail"); err == nil || !strings.Contains(err.Error(), "test final publication failure") {
		t.Fatalf("expected a fully projected but unpublished generation: %v", err)
	}
	var failed, diagnostics string
	if err := f.db.QueryRow(`SELECT id,diagnostics FROM catalog_generations WHERE status='failed'`).Scan(&failed, &diagnostics); err != nil {
		t.Fatal(err)
	}
	if count, err := f.repo.PruneFailedCatalogProjection(ctx, 0); err != nil || count != 0 {
		t.Fatalf("pruned a recent generation: %d, %v", count, err)
	}
	if err := f.repo.WithTx(ctx, func(tx *Repository) error {
		count, err := tx.PruneFailedCatalogProjection(ctx, time.Now().Add(time.Second).UnixMilli())
		if err == nil && count == 0 {
			t.Fatal("no derived rows pruned")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM catalog_entries WHERE generation_id=?`, failed).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("failed projection remained: %d %v", rows, err)
	}
	var retained string
	if err := f.db.QueryRow(`SELECT diagnostics FROM catalog_generations WHERE id=? AND status='failed'`, failed).Scan(&retained); err != nil || retained != diagnostics {
		t.Fatalf("failed generation diagnostic changed: %s %v", retained, err)
	}
	for generation, want := range map[string]string{old: "demo:old", current: "demo:current"} {
		page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Generation: generation, Kind: "item_model"})
		if err != nil || len(page.Resources) != 1 || page.Resources[0].ID != want {
			t.Fatalf("published generation %s: %+v, %v", generation, page, err)
		}
	}
	if err := CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}
