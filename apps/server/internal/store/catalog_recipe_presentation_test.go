package store

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func TestRecipePresentationStaysInPublishedGeneration(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	first := detailCatalog()
	first.Recipes[0].Payload = []byte(`{"pattern":[" A","AA"],"experience":0.7,"cookingtime":200,"ignored":{"huge":"body stays separate"}}`)
	first.Recipes[0].Diagnostics = []string{"first diagnostic"}
	generation := publishQueryFixture(t, f, first, "presentation-first")
	key := detailKeyID("recipe", "recipe", first.Recipes[0].ID)
	next := detailCatalog()
	next.BuiltAt = 2
	next.Recipes[0].Status = "partial"
	next.Recipes[0].Payload = []byte(`{"pattern":["BBB"]}`)
	publishQueryFixture(t, f, next, "presentation-next")
	detail, err := f.repo.ReadCatalogResourceDetail(ctx, "journal-pack", generation, key, "zh_cn")
	if err != nil {
		t.Fatal(err)
	}
	p := detail.Recipe
	if p == nil || p.ParseStatus != "parsed" || !reflect.DeepEqual(p.Pattern, []string{" A", "AA"}) || p.CookingTime == nil || *p.CookingTime != 200 || p.Experience == nil || *p.Experience != .7 || !reflect.DeepEqual(p.Diagnostics, []string{"first diagnostic"}) {
		t.Fatalf("old display facts changed: %+v", p)
	}
	if detail.DefinitionState != nil {
		t.Fatal("fixture without winner must not invent parser runtime facts")
	}
	// Simulate a generation published before migration 0045: do not refill its
	// absent presentation from the newer mutable catalog.
	if _, err = f.db.Exec(`DELETE FROM catalog_recipe_presentations WHERE pack_id=? AND generation_id=?`, "journal-pack", generation); err != nil {
		t.Fatal(err)
	}
	detail, err = f.repo.ReadCatalogResourceDetail(ctx, "journal-pack", generation, key, "zh_cn")
	if err != nil || detail.Recipe != nil {
		t.Fatal("historical display must remain explicitly unknown", detail, err)
	}
}

func TestRecipeMentionsRemainSeparateFromIngredients(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	c := detailCatalog()
	c.Recipes = append(c.Recipes, CatalogRecipe{ID: "demo:opaque", Type: "unknown:machine", Status: "unsupported", Payload: []byte(`{"example":"demo:door","nested":["#demo:tools","demo:door"],"notAnId":"some demo:door text"}`)})
	g := publishQueryFixture(t, f, c, "mentions")
	ctx := context.Background()
	for _, id := range []string{"demo:door", "demo:planks"} {
		q := resourcefs.Query{Generation: g, Kind: "recipe", Registry: "recipe", RelatedTo: id, RelatedRegistry: "item", Role: "mention", Limit: 20, WithTotal: true}
		page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
		if err != nil || len(page.Resources) != 1 || page.Resources[0].ID != "demo:opaque" {
			t.Fatal("direct/tag mentions not preserved", id, page, err)
		}
		for _, ref := range page.Resources[0].Relations {
			if ref.Role != "mention" || ref.Certainty != "mentioned" {
				t.Fatal("invented semantic edge", ref)
			}
		}
		q.Role = "input"
		page, err = f.repo.QueryCatalogResources(ctx, "journal-pack", q)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range page.Resources {
			if row.ID == "demo:opaque" {
				t.Fatal("mention leaked into uses", row)
			}
		}
	}
	if _, err := f.db.Exec(`UPDATE catalog_generations SET recipe_presentation_version='' WHERE pack_id=? AND id=?`, "journal-pack", g); err != nil {
		t.Fatal(err)
	}
	_, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Generation: g, Kind: "recipe", Registry: "recipe", RelatedTo: "demo:door", RelatedRegistry: "item", Role: "mention", Limit: 20})
	if !errors.Is(err, ErrCatalogQueryNotBuilt) {
		t.Fatal("unindexed historical mentions looked like no matches", err)
	}
}

func TestDetailReportsSelectedParserStateWithoutInferringFromAvailability(t *testing.T) {
	f, sink, file, resources := newProjectParseFixture(t)
	ctx := context.Background()
	resources[0].ParseState, resources[0].RuntimeState = "partial", "dynamic"
	if err := sink.PublishFile(ctx, "instance", file, "display-state", resources); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE pack_content_sources SET descriptor=json_set(descriptor,'$.resource_enabled',1) WHERE selection_id IS NULL`); err != nil {
		t.Fatal(err)
	}
	c := Catalog{BuiltAt: 1, Recipes: []CatalogRecipe{{ID: "demo:a", Type: "minecraft:crafting_shapeless", Status: "parsed", Payload: []byte(`{}`)}}}
	g := publishQueryFixture(t, f, c, "parser-state")
	key := detailKeyID("recipe", "recipe", "demo:a")
	detail, err := f.repo.ReadCatalogResourceDetail(ctx, "journal-pack", g, key, "zh_cn")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Resource.Availability != "available" || detail.Recipe == nil || detail.Recipe.ParseStatus != "parsed" {
		t.Fatal("catalog publication facts lost", detail)
	}
	if detail.DefinitionState == nil || detail.DefinitionState.ParseStatus != "partial" || detail.DefinitionState.RuntimeStatus != "dynamic" {
		t.Fatal("selected parser state was inferred from catalog availability", detail)
	}
}

func TestUnparsedRecipeFilterCountsWholeGenerationAndBindsCursor(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	c := detailCatalog()
	c.Recipes = append(c.Recipes, CatalogRecipe{ID: "demo:unknown", Type: "custom:machine", Status: "unsupported", Payload: []byte(`{}`)}, CatalogRecipe{ID: "demo:partial", Status: "partial", Payload: []byte(`{}`)})
	g := publishQueryFixture(t, f, c, "unparsed-filter")
	q := resourcefs.Query{Generation: g, Kind: "recipe", Registry: "recipe", ParseState: "unparsed", Limit: 1, WithTotal: true}
	page, err := f.repo.QueryCatalogResources(context.Background(), "journal-pack", q)
	if err != nil || page.Total == nil || *page.Total != 2 || len(page.Resources) != 1 || page.Resources[0].ID != "demo:partial" || page.NextCursor == "" {
		t.Fatal("filtered counts/page wrong", page, err)
	}
	q.Cursor = page.NextCursor
	page, err = f.repo.QueryCatalogResources(context.Background(), "journal-pack", q)
	if err != nil || len(page.Resources) != 1 || page.Resources[0].ID != "demo:unknown" {
		t.Fatal(page, err)
	}
	q.ParseState = ""
	if _, err = f.repo.QueryCatalogResources(context.Background(), "journal-pack", q); !errors.Is(err, ErrCatalogCursorConflict) {
		t.Fatal("cursor crossed parse filter", err)
	}
	q.Cursor, q.ParseState = "", "parsed"
	if _, err = f.repo.QueryCatalogResources(context.Background(), "journal-pack", q); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("unrecognized parse filter accepted", err)
	}
}
