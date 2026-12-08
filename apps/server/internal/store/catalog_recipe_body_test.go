package store

import (
	"context"
	"errors"
	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"testing"
)

func TestPublishedRecipeBodyIsPinnedDeduplicatedAndHasRealBinding(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	c := detailCatalog()
	c.Recipes[0].Payload = []byte(`{"type":"minecraft:crafting_shaped","pattern":["AB"," A"],"custom":{"preserve":[1,2]},"result":{"id":"demo:door"}}`)
	first := publishQueryFixture(t, f, c, "body-first")
	c.BuiltAt = 2
	// Require a genuinely new generation while keeping the recipe bytes equal.
	// A build-clock-only retry now retains the original generation separately.
	c.Warnings = []string{"optional source remains unresolved"}
	second := publishQueryFixture(t, f, c, "body-same")
	c.BuiltAt = 3
	c.Recipes[0].Payload = []byte(`{"type":"custom:changed","custom":{"preserve":9}}`)
	publishQueryFixture(t, f, c, "body-changed")
	key := detailKeyID("recipe", "recipe", c.Recipes[0].ID)
	body, err := f.repo.ReadCatalogDefinition(ctx, "journal-pack", first, key)
	if err != nil || body.Origin != "published_recipe" || string(body.Body) != `{"type":"minecraft:crafting_shaped","pattern":["AB"," A"],"custom":{"preserve":[1,2]},"result":{"id":"demo:door"}}` || body.Resource.SourceID != "" || body.Resource.File.Path != "" {
		t.Fatal(body, err)
	}
	var bindings, blobs, idCount int
	if err = f.db.QueryRow(`SELECT COUNT(*) FROM catalog_recipe_body_bindings`).Scan(&bindings); err != nil {
		t.Fatal(err)
	}
	if err = f.db.QueryRow(`SELECT COUNT(*) FROM catalog_recipe_bodies`).Scan(&blobs); err != nil {
		t.Fatal(err)
	}
	if bindings != 3 || blobs != 2 {
		t.Fatal("body duplicated per generation", bindings, blobs)
	}
	if err = f.db.QueryRow(`SELECT COUNT(*) FROM catalog_recipe_body_bindings WHERE pack_id=? AND generation_id=? AND id=?`, "journal-pack", first, body.Resource.DefinitionID).Scan(&idCount); err != nil || idCount != 1 {
		t.Fatal("definition identity was not persisted", idCount, err)
	}
	same, err := f.repo.ReadCatalogDefinition(ctx, "journal-pack", second, key)
	if err != nil || same.Resource.File.Revision != body.Resource.File.Revision || same.Resource.DefinitionID == body.Resource.DefinitionID {
		t.Fatal("body/identity version semantics", same, err)
	}
	// The result is not an editable project-file revision; it is the immutable
	// published body hash. Mutating the shared blob or binding must be rejected.
	if _, err = f.db.Exec(`UPDATE catalog_recipe_bodies SET raw_text='{}'`); err == nil {
		t.Fatal("immutable body changed")
	}
	if _, err = f.db.Exec(`UPDATE catalog_recipe_body_bindings SET id='forged'`); err == nil {
		t.Fatal("immutable binding changed")
	}
	if _, err = f.repo.ReadCatalogDefinition(ctx, "other-pack", first, key); err == nil {
		t.Fatal("cross-pack body read")
	}
}

func TestPublishedRecipeBodyDetectsCorruptionAndDoesNotUseMutableCatalog(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	c := detailCatalog()
	g := publishQueryFixture(t, f, c, "body-corruption")
	key := detailKeyID("recipe", "recipe", c.Recipes[0].ID)
	if _, err := f.db.Exec(`DROP TRIGGER immutable_catalog_recipe_body`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE catalog_recipe_bodies SET raw_text='{"changed":true}'`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.ReadCatalogDefinition(ctx, "journal-pack", g, key); !errors.Is(err, ErrCatalogDefinitionIntegrity) {
		t.Fatal("corruption went unnoticed", err)
	}
	// Missing historical data is never refilled from pack_catalog_recipes.
	if _, err := f.db.Exec(`DELETE FROM catalog_recipe_body_bindings`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.ReadCatalogDefinition(ctx, "journal-pack", g, key); !errors.Is(err, ErrCatalogDefinitionNotFound) {
		t.Fatal("mutable fallback body", err)
	}
}

func TestAllRecipeRelationsAreDeduplicatedBeforePaging(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	c := detailCatalog()
	c.Recipes = append(c.Recipes, CatalogRecipe{ID: "demo:mentioned", Status: "unsupported", Payload: []byte(`{"tag":"#demo:tools"}`)})
	g := publishQueryFixture(t, f, c, "all-relations")
	q := resourcefs.Query{Generation: g, Kind: "recipe", Registry: "recipe", RelatedTo: "demo:door", RelatedRegistry: "item", Role: "all", Limit: 1, WithTotal: true}
	page, err := f.repo.QueryCatalogResources(context.Background(), "journal-pack", q)
	if err != nil || page.Total == nil || *page.Total != 2 || len(page.Resources) != 1 || page.NextCursor == "" {
		t.Fatal("direct/tag/multiple-role duplicates", page, err)
	}
	q.Cursor = page.NextCursor
	next, err := f.repo.QueryCatalogResources(context.Background(), "journal-pack", q)
	if err != nil || len(next.Resources) != 1 || next.Resources[0].KeyID == page.Resources[0].KeyID {
		t.Fatal(next, err)
	}
}
