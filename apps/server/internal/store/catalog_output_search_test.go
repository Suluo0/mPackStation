package store

import (
	"context"
	"errors"
	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"testing"
)

func TestRecipeOutputSearchNamesIDsPinyinRegexAndPinnedCounts(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	c := detailCatalog()
	c.Recipes = append(c.Recipes,
		CatalogRecipe{ID: "demo:another_door", Status: "parsed", Payload: []byte(`{}`), Refs: []CatalogRecipeRef{{Role: "output", Kind: "item", ID: "demo:door", Count: 1}}},
		CatalogRecipe{ID: "demo:input_only", Status: "parsed", Payload: []byte(`{}`), Refs: []CatalogRecipeRef{{Role: "input", Kind: "item", ID: "demo:door", Count: 1}, {Role: "output", Kind: "item", ID: "demo:planks", Count: 1}}},
		CatalogRecipe{ID: "demo:mention_only", Status: "unsupported", Payload: []byte(`{"item":"demo:door"}`)},
		CatalogRecipe{ID: "demo:unpublished", Status: "parsed", Payload: []byte(`{}`), Refs: []CatalogRecipeRef{{Role: "output", Kind: "item", ID: "foreign:result", Count: 1}}})
	g := publishQueryFixture(t, f, c, "output-search")
	ctx := context.Background()
	query := func(text string) resourcefs.Query {
		return resourcefs.Query{Generation: g, Kind: "recipe", Registry: "recipe", OutputText: text, Limit: 1, WithTotal: true}
	}
	for _, text := range []string{"竹门", "demo:door", "zhumen", "/门"} {
		q := query(text)
		page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
		if err != nil || page.Total == nil || *page.Total != 2 || len(page.Resources) != 1 || page.NextCursor == "" {
			t.Fatal("whole output match count/page", text, page, err)
		}
		q.Cursor = page.NextCursor
		second, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
		if err != nil || len(second.Resources) != 1 || second.Resources[0].ID == page.Resources[0].ID {
			t.Fatal(second, err)
		}
		q.OutputText = "木板"
		if _, err = f.repo.QueryCatalogResources(ctx, "journal-pack", q); !errors.Is(err, ErrCatalogCursorConflict) {
			t.Fatal("cursor crossed output filter", err)
		}
	}
	for _, test := range []struct{ text, id string }{{"木板", "demo:input_only"}, {"foreign:result", "demo:unpublished"}, {"/foreign:result", "demo:unpublished"}} {
		page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", query(test.text))
		if err != nil || page.Total == nil || *page.Total != 1 || len(page.Resources) != 1 || page.Resources[0].ID != test.id {
			t.Fatal(test, page, err)
		}
	}
	c.BuiltAt = 2
	c.Items[0].Names = []CatalogName{{Locale: "zh_cn", Name: "新门"}}
	publishQueryFixture(t, f, c, "output-search-next")
	old, err := f.repo.QueryCatalogResources(ctx, "journal-pack", query("竹门"))
	if err != nil || old.Total == nil || *old.Total != 2 || !old.Stale {
		t.Fatal("output names drifted across generation", old, err)
	}
	bad := query("x")
	bad.Kind = "item_model"
	if _, err = f.repo.QueryCatalogResources(ctx, "journal-pack", bad); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("output filter accepted on item page", err)
	}
	bad = query("x\x00")
	if _, err = f.repo.QueryCatalogResources(ctx, "journal-pack", bad); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("NUL output filter accepted", err)
	}
}
