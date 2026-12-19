package store

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func TestTermReuseRecipeRelationsMatchIndependentPublication(t *testing.T) {
	ctx := t.Context()
	const pack = "journal-pack"
	f, fresh := newProjectJournalFixture(t, true), newProjectJournalFixture(t, true)
	makeCatalog := func(member, output string) Catalog {
		return Catalog{
			Items: []CatalogItem{{ID: "demo:brick", Names: []CatalogName{{Locale: "zh_cn", Name: "红砖"}}}},
			Tags:  []CatalogTag{{Registry: "item", ID: "demo:plants", Status: "resolved", Members: []string{member}}},
			Recipes: []CatalogRecipe{
				{ID: "demo:stable", Type: "demo:custom", Status: "partial", Diagnostics: []string{"unknown"}, Payload: []byte(`{"pattern":["AB"]}`), Refs: []CatalogRecipeRef{
					{Role: "input", Kind: "item_tag", ID: "demo:plants", Count: 1},
					{Role: "output", Kind: "item", ID: "demo:brick", Count: 2}}},
				{ID: "demo:edit", Status: "parsed", Payload: []byte(`{}`), Refs: []CatalogRecipeRef{{Role: "output", Kind: "item", ID: output, Count: 1}}},
			},
		}
	}
	old := makeCatalog("demo:oak", "demo:gold")
	old.Recipes = append(old.Recipes, CatalogRecipe{ID: "demo:gone", Status: "parsed", Refs: []CatalogRecipeRef{{Role: "output", Kind: "item", ID: "demo:gone", Count: 1}}})
	before := publishQueryFixture(t, f, old, "old")
	after := publishQueryFixture(t, f, makeCatalog("demo:birch", "demo:iron"), "edit")
	cold := publishQueryFixture(t, fresh, makeCatalog("demo:birch", "demo:iron"), "cold")
	if n := tagMemberRows(t, f.db, "SELECT count(*) FROM catalog_query_recipe_refs WHERE generation_id=?", after); n != 1 {
		t.Fatalf("rewrote stable relations: %d", n)
	}
	if n := tagMemberRows(t, f.db, "SELECT count(*) FROM catalog_recipe_presentations WHERE generation_id=?", after); n != 1 {
		t.Fatalf("rewrote stable presentation: %d", n)
	}
	for _, tc := range []struct {
		q    resourcefs.Query
		want int
	}{
		{resourcefs.Query{RelatedRegistry: "item", RelatedTo: "demo:birch", Role: "input"}, 1},
		{resourcefs.Query{RelatedRegistry: "item", RelatedTo: "demo:oak", Role: "input"}, 0},
		{resourcefs.Query{RelatedRegistry: "item", RelatedTo: "demo:brick", Role: "output"}, 1},
		{resourcefs.Query{OutputText: "红砖"}, 1}, {resourcefs.Query{OutputText: "gold"}, 0},
		{resourcefs.Query{OutputText: "gone"}, 0}, {resourcefs.Query{OutputText: "iron"}, 1},
		{resourcefs.Query{ParseState: "unparsed"}, 1}, {resourcefs.Query{}, 2},
	} {
		q := tc.q
		q.Kind, q.Registry, q.Locale, q.WithTotal = "recipe", "recipe", "zh_cn", true
		q.Generation = after
		got, err := f.repo.QueryCatalogResources(ctx, pack, q)
		if err != nil || len(got.Resources) != tc.want {
			t.Fatal("incremental", q, got, err)
		}
		q.Generation = cold
		want, err := fresh.repo.QueryCatalogResources(ctx, pack, q)
		if err != nil || !reflect.DeepEqual(got.Resources, want.Resources) || got.Total == nil || want.Total == nil || *got.Total != *want.Total || int(*got.Total) != tc.want {
			t.Fatal("cold", q, want, got, err)
		}
	}
	for g, want := range map[string]int64{before: 3, after: 2} {
		count, err := f.repo.CountCatalogResources(ctx, pack, g, CatalogCountRequest{Scopes: []CatalogScope{{Kind: "recipe", Registry: "recipe"}}, Relation: &CatalogRelationCount{Role: "output", RefKind: "item"}})
		if err != nil || count.Relation != want {
			t.Fatal("count", count, err)
		}
		detail, err := f.repo.ReadCatalogResourceDetail(ctx, pack, g, detailKeyID("recipe", "recipe", "demo:stable"), "zh_cn")
		if err != nil || detail.Recipe == nil || detail.Recipe.ParseStatus != "partial" || len(detail.Resource.Relations) != 2 {
			t.Fatal("detail", detail, err)
		}
	}
}

func TestTermReuseKeepsSnapshotsAndExcludesRemovedAndRenamedTerms(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := t.Context()
	const pack = "journal-pack"
	item := func(id, name string) CatalogItem {
		return CatalogItem{ID: "demo:" + id, Names: []CatalogName{{Locale: "zh_cn", Name: name, Source: "fixture"}, {Locale: "en_us", Name: id}}}
	}
	stable := item("stable", "钻石")
	old := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{stable, item("edit", "红石"), item("gone", "树叶")}}, "before")
	current := publishQueryFixture(t, f, Catalog{BuiltAt: 2, Items: []CatalogItem{stable, item("edit", "金锭"), item("added", "新物品")}}, "edit")
	var shared, ownTerms int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM catalog_query_entries WHERE generation_id=? AND term_owner=?),
 (SELECT count(*) FROM catalog_query_terms WHERE generation_id=?)`, current, old, current).Scan(&shared, &ownTerms); err != nil || shared != 1 || ownTerms != 6 {
		t.Fatalf("borrowed=%d local terms=%d err=%v", shared, ownTerms, err)
	}
	search := func(g, query, want string) {
		t.Helper()
		page, err := f.repo.QueryCatalogResources(ctx, pack, resourcefs.Query{Generation: g, Kind: "item_model", Registry: "item", Locale: "zh_cn", Text: query, WithTotal: true})
		if err != nil || want == "" && len(page.Resources) != 0 || want != "" && (len(page.Resources) != 1 || page.Resources[0].ID != "demo:"+want) {
			t.Fatal(g, query, page, err)
		}
	}
	for query, want := range map[string]string{"钻石": "stable", "zs": "stable", "zshi": "stable", "zuanshi": "stable", "/钻石": "stable", "stable": "stable", "红石": "", "hongshi": "", "gone": "", "金锭": "edit", "新物品": "added"} {
		search(current, query, want)
	}
	search(old, "红石", "edit")
	search(old, "gone", "gone")
	for _, locale := range []string{"en_us", "zh_cn", "fr_fr"} {
		seen := map[string]bool{}
		q := resourcefs.Query{Generation: current, Kind: "item_model", Registry: "item", Sort: "name", Locale: locale, Limit: 1}
		for {
			page, err := f.repo.QueryCatalogResources(ctx, pack, q)
			if err != nil || len(page.Resources) != 1 || seen[page.Resources[0].ID] {
				t.Fatal("name page", locale, page, err)
			}
			row := page.Resources[0]
			seen[row.ID] = true
			if row.ID == "demo:stable" {
				names, err := f.repo.ReadCatalogResourceNames(ctx, pack, current, row.KeyID)
				if err != nil || len(names) != 2 {
					t.Fatal(names, err)
				}
				annotation, err := f.repo.ReadCatalogAnnotations(ctx, pack, current, row.KeyID, "names", "", 10)
				if err != nil || annotation.Total != 2 {
					t.Fatal(annotation, err)
				}
			}
			q.Cursor = page.NextCursor
			if q.Cursor == "" {
				break
			}
		}
		if len(seen) != 3 {
			t.Fatal("missing sorted keys", seen)
		}
	}
	c, g, err := f.repo.ReadCatalogGeneration(ctx, pack, current, false, "zh_cn")
	if err != nil || g != current || len(c.Items) != 3 || len(c.AvailableLocales) != 2 {
		t.Fatal(c, g, err)
	}
	now := time.Now().Add(time.Hour).UnixMilli()
	if n, err := f.repo.PruneSupersededCatalogProjection(ctx, now, now); err != nil || n != 0 {
		t.Fatal("live base reclaimed", n, err)
	}
	next := publishQueryFixture(t, f, Catalog{BuiltAt: 3, Items: []CatalogItem{stable, item("next", "银锭")}}, "again")
	if n, err := f.repo.PruneSupersededCatalogProjection(ctx, now, now); err != nil || n == 0 {
		t.Fatal("obsolete child retained", n, err)
	}
	if _, err = f.repo.QueryCatalogResources(ctx, pack, resourcefs.Query{Generation: current}); !errors.Is(err, ErrCatalogCursorConflict) {
		t.Fatal("retired generation returned a partial page", err)
	}
	search(next, "钻石", "stable")
	search(old, "红石", "edit")
	if err = CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}

func TestRetiredRecipeBodyGraceAndRebinding(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := t.Context()
	recipe := CatalogRecipe{ID: "demo:test", Type: "demo:machine", Status: "parsed", Payload: json.RawMessage(`{"type":"demo:machine"}`)}
	publishQueryFixture(t, f, Catalog{BuiltAt: 1, Recipes: []CatalogRecipe{recipe}}, "original")
	publishQueryFixture(t, f, Catalog{BuiltAt: 2, Items: []CatalogItem{{ID: "demo:other"}}}, "drop")
	now := time.Now().Add(time.Hour).UnixMilli()
	prune := func(cutoff int64, want int64) {
		t.Helper()
		if n, e := f.repo.PruneReleasedRecipeBodies(ctx, cutoff); e != nil || n != want {
			t.Fatal("body GC", n, e)
		}
	}
	if n, e := f.repo.PruneSupersededCatalogProjection(ctx, 0, now); e != nil || n != 0 {
		t.Fatal("grace", n, e)
	}
	if n, e := f.repo.PruneSupersededCatalogProjection(ctx, now, now); e != nil || n == 0 {
		t.Fatal(n, e)
	}
	prune(0, 0)
	publishQueryFixture(t, f, Catalog{BuiltAt: 3, Recipes: []CatalogRecipe{recipe}}, "restore")
	prune(now, 0)
	publishQueryFixture(t, f, Catalog{BuiltAt: 4, Items: []CatalogItem{{ID: "demo:last"}}}, "drop-again")
	for range 2 {
		if _, e := f.repo.PruneSupersededCatalogProjection(ctx, now, now); e != nil {
			t.Fatal(e)
		}
	}
	prune(now, 1)
	prune(now, 0)
	if err := CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}
