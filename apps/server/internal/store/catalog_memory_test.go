package store

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func TestMemoryCatalogOrderAndPaginationMatchWorkbench(t *testing.T) {
	raw, err := os.ReadFile("testdata/frontend-sort.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Items []struct{ ID, DisplayName string }
		Cases []struct {
			Sort, Dir string
			IDs       []string
		}
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	var c Catalog
	for _, it := range fixture.Items {
		c.Items = append(c.Items, CatalogItem{ID: it.ID, Names: []CatalogName{{Name: it.DisplayName, Locale: "zh_cn"}}})
	}
	rows, err := BuildCatalogRows(t.Context(), "pack", "zh_cn", c, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	m, err := rows.Finish(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	m.Generation = "view-test.zh_cn"
	for _, tc := range fixture.Cases {
		t.Run(tc.Sort+"-"+tc.Dir, func(t *testing.T) {
			q := resourcefs.Query{Sort: tc.Sort, Order: tc.Dir, Kind: "item_model", Registry: "item", Limit: 7, Locale: "zh_cn"}
			var ids []string
			for {
				page, err := m.query(t.Context(), q)
				if err != nil {
					t.Fatal(err)
				}
				for _, r := range page.Resources {
					ids = append(ids, r.ID)
				}
				if page.NextCursor == "" {
					break
				}
				if page.NextCursor == q.Cursor || len(ids) >= len(tc.IDs) {
					t.Fatal("unexpected cursor")
				}
				q.Cursor = page.NextCursor
			}
			if !slices.Equal(ids, tc.IDs) {
				t.Fatalf("got %v, want %v", ids, tc.IDs)
			}
		})
	}
}

func TestMemoryCatalogRecipeChangesPreservePinnedPostings(t *testing.T) {
	def := func(id, input, output string) *MountedDefinition {
		refs := []CatalogRecipeRef{{Role: "input", Kind: "item", ID: input}, {Role: "output", Kind: "item", ID: output}}
		return &MountedDefinition{Source: "recipes", Fact: &MountedRecipe{Recipe: CatalogRecipe{ID: id, Status: "parsed", Refs: refs}, Mentions: refs}}
	}
	a, b := def("demo:a", "demo:x", "demo:y"), def("demo:b", "demo:x", "demo:y")
	items := []CatalogItem{}
	for _, id := range []string{"demo:x", "demo:y", "demo:z"} {
		items = append(items, CatalogItem{ID: id, ModelPath: id, Source: "assets"})
	}
	c := Catalog{Items: items, Recipes: []CatalogRecipe{a.Fact.Recipe, b.Fact.Recipe}}
	original := map[string]*MountedDefinition{"demo:a": a, "demo:b": b}
	builder, err := BuildCatalogRows(t.Context(), "pack", "zh_cn", c, original, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := builder.Finish(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	second := first.ReviseRecipes(2, map[string]*MountedDefinition{"demo:a": def("demo:a", "demo:y", "demo:z")}, nil, nil)
	if second == nil {
		t.Fatal("expected delta")
	}
	third := second.ReviseRecipes(3, map[string]*MountedDefinition{"demo:b": def("demo:b", "demo:y", "demo:z")}, nil, nil)
	if third == nil {
		t.Fatal("expected second delta")
	}
	last := third.ReviseRecipes(4, original, nil, nil)
	for i, m := range []*MemoryCatalog{first, second, third, last} {
		if m == nil {
			t.Fatalf("missing generation %d", i)
		}
		want := []int{0, 1, 2, 0}[i]
		if got := len(m.related(resourcefs.Query{RelatedTo: "demo:y", Role: "output"})); got != 2-want {
			t.Fatalf("generation %d still has %d outputs", i, got)
		}
		if len(m.reverse["item\x00demo:z"]) != want || len(m.reverse["item\x00demo:x"]) != 2-want || m.craftable != []int64{1, 2, 1, 1}[i] {
			t.Fatalf("generation %d postings %+v craftable %d", i, m.reverse, m.craftable)
		}
	}
}
