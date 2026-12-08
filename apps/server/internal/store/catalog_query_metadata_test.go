package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func metadataCatalog() Catalog {
	return Catalog{
		BuiltAt: 1,
		Items: []CatalogItem{
			{ID: "demo:door", Names: []CatalogName{{Locale: "zh_cn", Name: "竹门"}}},
			{ID: "demo:planks", Names: []CatalogName{{Locale: "zh_cn", Name: "木板"}}},
			{ID: "minecraft:iron_ingot", Names: []CatalogName{{Locale: "zh_cn", Name: "铁锭"}}},
			{ID: "legacy:thing", Names: []CatalogName{{Locale: "zh_cn", Name: "旧物"}}},
		},
		Tags: []CatalogTag{
			{ID: "demo:tools", Registry: "item", Status: "resolved", Members: []string{"demo:door", "demo:planks", "reference:only"}},
			{ID: "minecraft:pickaxes", Registry: "item", Status: "resolved", Members: []string{"demo:door", "reference:two"}},
			// The same tag ID in another registry is a different content key, so its
			// larger membership must not move the item numbers or share a key ID.
			{ID: "demo:tools", Registry: "block", Status: "resolved", Members: []string{"demo:door", "demo:planks", "legacy:thing", "minecraft:iron_ingot", "reference:two"}},
		},
		Recipes: []CatalogRecipe{
			{ID: "demo:door_recipe", Type: "minecraft:crafting_shaped", Source: "demo", Path: "data/demo/recipe/door.json", Status: "parsed", Payload: []byte(`{}`), Refs: []CatalogRecipeRef{{Role: "output", Kind: "item", ID: "demo:door", Count: 1}, {Role: "input", Kind: "item", ID: "demo:planks", Slot: 0, Count: 4}, {Role: "input", Kind: "item", ID: "minecraft:iron_ingot", Slot: 1, Count: 1}}},
			{ID: "demo:ingot_recipe", Type: "minecraft:crafting_shapeless", Source: "demo", Path: "data/demo/recipe/ingot.json", Status: "partial", Payload: []byte(`{}`), Refs: []CatalogRecipeRef{{Role: "output", Kind: "item", ID: "reference:only", Count: 1}, {Role: "input", Kind: "item_tag", ID: "demo:tools", Count: 1}}},
			{ID: "demo:tag_recipe", Type: "demo:mystery", Source: "demo", Path: "data/demo/recipe/tag.json", Status: "unsupported", Payload: []byte(`{}`), Refs: []CatalogRecipeRef{{Role: "output", Kind: "item_tag", ID: "demo:tools", Count: 1}}},
		},
	}
}

func TestCatalogStatisticsCountWholeGenerationNotCurrentPage(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	generation := publishQueryFixture(t, f, metadataCatalog(), "metadata-first")
	counts, err := f.repo.CountCatalogResources(ctx, "journal-pack", generation, storeCountRequest())
	if err != nil {
		t.Fatal(err)
	}
	// Tag membership creates item_model rows for reference-only IDs, so the
	// published index holds six items while the compatibility catalog had four.
	// The count is the projection total, not the old snapshot length.
	if counts.Totals[0] != 6 || counts.Totals[1] != 3 || counts.Relation != 2 {
		t.Fatal("unexpected generation totals", counts)
	}
	if counts.Generation != generation || counts.Stale || counts.Completeness == "" {
		t.Fatal("statistics must bind the requested generation", counts.CatalogGenerationView)
	}
	if !counts.HasRelation {
		t.Fatal("relation count requested but not returned")
	}
	// Zero and unavailable stay different: an empty scope counts as zero, while a
	// generation without the current query projection must report a conflict.
	empty, err := f.repo.CountCatalogResources(ctx, "journal-pack", generation, CatalogCountRequest{Scopes: []CatalogScope{{Kind: "structure", Registry: "structure"}}})
	if err != nil || empty.Totals[0] != 0 {
		t.Fatal("missing scope must count as zero", empty, err)
	}
	if _, err = f.db.Exec(`UPDATE catalog_generations SET query_version='resource-query-v2' WHERE pack_id='journal-pack' AND id=?`, generation); err != nil {
		t.Fatal(err)
	}
	if _, err = f.repo.CountCatalogResources(ctx, "journal-pack", generation, storeCountRequest()); !errors.Is(err, ErrCatalogQueryNotBuilt) {
		t.Fatal("stale projection must require rebuild", err)
	}
	if _, err = f.repo.CountCatalogResources(ctx, "other-pack", generation, storeCountRequest()); !errors.Is(err, ErrNotFound) {
		t.Fatal("counts must stay inside the requested pack", err)
	}
}

func TestCatalogNamespacesPageCountThenNameAcrossWholeGeneration(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	generation := publishQueryFixture(t, f, metadataCatalog(), "metadata-ns")
	page, err := f.repo.ListCatalogNamespaces(ctx, "journal-pack", CatalogNamespaceQuery{Kind: "item_model", Registry: "item", Generation: generation, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	want := []CatalogNamespace{{Namespace: "demo", Count: 2}, {Namespace: "reference", Count: 2}}
	if !reflect.DeepEqual(page.Namespaces, want) || page.NextCursor == "" {
		t.Fatal("namespaces must order by count then name", page.Namespaces, page.NextCursor)
	}
	second, err := f.repo.ListCatalogNamespaces(ctx, "journal-pack", CatalogNamespaceQuery{Kind: "item_model", Registry: "item", Generation: generation, Limit: 2, Cursor: page.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	// Published ids carry a namespace, so the second page finishes the name order.
	wantSecond := []CatalogNamespace{{Namespace: "legacy", Count: 1}, {Namespace: "minecraft", Count: 1}}
	if !reflect.DeepEqual(second.Namespaces, wantSecond) || second.NextCursor != "" {
		t.Fatal("second page must finish without repeats", second.Namespaces, second.NextCursor)
	}
	// A page that covers the whole set is the last one; an exact-multiple page
	// must not leave a cursor that would repeat the first row.
	full, err := f.repo.ListCatalogNamespaces(ctx, "journal-pack", CatalogNamespaceQuery{Kind: "item_model", Registry: "item", Generation: generation, Limit: 4})
	if err != nil || len(full.Namespaces) != 4 || full.NextCursor != "" {
		t.Fatal("pagination must terminate at the full set", full.Namespaces, err)
	}
	if _, err = f.repo.ListCatalogNamespaces(ctx, "journal-pack", CatalogNamespaceQuery{Kind: "item_model", Registry: "item", Generation: generation, Limit: 2, Prefix: "dem", Cursor: page.NextCursor}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("cursor must reject a changed scope", err)
	}
	// The prefix helper keeps the old cross-source meaning: a case-insensitive
	// namespace substring that never searches item names or paths.
	for _, tc := range []struct {
		prefix, ns string
		count      int64
	}{{"dem", "demo", 2}, {"LEGAC", "legacy", 1}, {"pickaxe", "", 0}, {"iron", "", 0}} {
		found, err := f.repo.ListCatalogNamespaces(ctx, "journal-pack", CatalogNamespaceQuery{Kind: "item_model", Registry: "item", Generation: generation, Prefix: tc.prefix})
		if err != nil {
			t.Fatal(err)
		}
		if tc.count == 0 {
			if len(found.Namespaces) != 0 {
				t.Fatal("prefix must not search names or paths", tc.prefix, found.Namespaces)
			}
			continue
		}
		if len(found.Namespaces) != 1 || found.Namespaces[0].Namespace != tc.ns || found.Namespaces[0].Count != tc.count {
			t.Fatal("unexpected namespace hint", tc, found.Namespaces)
		}
	}
	if _, err = f.repo.ListCatalogNamespaces(ctx, "journal-pack", CatalogNamespaceQuery{Kind: "item_model", Registry: "item", Generation: generation, Limit: 201}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("namespace page size must stay bounded", err)
	}
	if _, err = f.repo.ListCatalogNamespaces(ctx, "journal-pack", CatalogNamespaceQuery{Kind: "item_model", Registry: "item", Generation: generation, Prefix: "\x00"}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("prefix must reject control characters", err)
	}
}

func TestCatalogTagSuggestionsRankByConfirmedMembers(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	generation := publishQueryFixture(t, f, metadataCatalog(), "metadata-tags")
	page, err := f.repo.ListCatalogTagSuggestions(ctx, "journal-pack", CatalogTagSuggestionQuery{Registry: "item", Generation: generation})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Tags) != 2 {
		t.Fatal("expected both published tags", page.Tags)
	}
	want := []CatalogTagSuggestion{
		{KeyID: NewScopedID("key", "journal-pack", "tag\x00item\x00demo:tools"), ID: "demo:tools", Members: 3},
		{KeyID: NewScopedID("key", "journal-pack", "tag\x00item\x00minecraft:pickaxes"), ID: "minecraft:pickaxes", Members: 2},
	}
	if !reflect.DeepEqual(page.Tags, want) {
		t.Fatal("tag suggestions must rank by membership", page.Tags)
	}
	// The same tag ID under another registry is a different content key: the block
	// page must show its own five members and must not shift the item ranking.
	block, err := f.repo.ListCatalogTagSuggestions(ctx, "journal-pack", CatalogTagSuggestionQuery{Registry: "block", Generation: generation})
	if err != nil || len(block.Tags) != 1 || block.Tags[0].ID != "demo:tools" || block.Tags[0].Members != 5 {
		t.Fatal("registry isolation must keep tag keys apart", block.Tags, err)
	}
	if block.Tags[0].KeyID == want[0].KeyID {
		t.Fatal("one id in two registries cannot share a key", block.Tags[0], want[0])
	}
	again, err := f.repo.ListCatalogTagSuggestions(ctx, "journal-pack", CatalogTagSuggestionQuery{Registry: "item", Generation: generation})
	if err != nil || !reflect.DeepEqual(again.Tags, want) {
		t.Fatal("the item page must be unaffected by block membership", again.Tags, err)
	}
	filtered, err := f.repo.ListCatalogTagSuggestions(ctx, "journal-pack", CatalogTagSuggestionQuery{Registry: "item", Generation: generation, Needle: "pickaxe"})
	if err != nil || len(filtered.Tags) != 1 || filtered.Tags[0].ID != "minecraft:pickaxes" {
		t.Fatal("needle must filter tag ids", filtered, err)
	}
	bounded, err := f.repo.ListCatalogTagSuggestions(ctx, "journal-pack", CatalogTagSuggestionQuery{Registry: "item", Generation: generation, Limit: 1})
	if err != nil || len(bounded.Tags) != 1 {
		t.Fatal("suggestions must respect the limit", bounded, err)
	}
}

func TestCatalogFilterCountsMatchResourcePageTotals(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	generation := publishQueryFixture(t, f, metadataCatalog(), "metadata-filters")
	conditions := []resourcefs.Filter{{Field: "tag", Text: "tools"}, {Field: "namespace", Text: "dem"}, {Field: "text", Text: "竹"}}
	counts, err := f.repo.CountCatalogFilters(ctx, "journal-pack", resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "zh_cn", Generation: generation, FilterMode: "and", Filters: conditions})
	if err != nil {
		t.Fatal(err)
	}
	want := []CatalogConditionCount{{Value: "tools", Count: 3}, {Value: "dem", Count: 2}, {Value: "竹", Count: 1}}
	if !reflect.DeepEqual(counts.Conditions, want) {
		t.Fatal("condition counts differ from the expected independent hits", counts.Conditions)
	}
	if counts.Combined != 1 {
		t.Fatal("combined count must apply the and mode to every condition", counts.Combined)
	}
	// The same condition must produce the same number through the page endpoint,
	// otherwise two panels would disagree about one filter.
	for i, filter := range conditions {
		page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "zh_cn", Generation: generation, WithTotal: true, Filters: []resourcefs.Filter{filter}})
		if err != nil || page.Total == nil || *page.Total != want[i].Count {
			t.Fatal("condition count diverged from the resource page total", filter, page.Total, err)
		}
	}
	orMode, err := f.repo.CountCatalogFilters(ctx, "journal-pack", resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "zh_cn", Generation: generation, FilterMode: "or", Filters: conditions})
	if err != nil || orMode.Combined != 3 {
		t.Fatal("or mode must union the independent condition sets", orMode, err)
	}
	orPage, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "zh_cn", Generation: generation, FilterMode: "or", WithTotal: true, Filters: conditions})
	if err != nil || orPage.Total == nil || *orPage.Total != orMode.Combined {
		t.Fatal("combined counts must match the paged query in both modes", orPage.Total, err)
	}
	if _, err = f.repo.CountCatalogFilters(ctx, "journal-pack", resourcefs.Query{Kind: "item_model", Registry: "item", Generation: generation, Text: "竹"}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("condition counts must not silently mix in q", err)
	}
	if _, err = f.repo.CountCatalogFilters(ctx, "journal-pack", resourcefs.Query{Kind: "item_model", Registry: "item", Generation: generation}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("an empty condition list is not a zero count", err)
	}
}

func TestCatalogStatisticsFollowRebuiltGeneration(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	old := publishQueryFixture(t, f, metadataCatalog(), "metadata-old")
	next := metadataCatalog()
	next.Items = append(next.Items, CatalogItem{ID: "demo:hinge", Names: []CatalogName{{Locale: "zh_cn", Name: "铰链"}}})
	newer := publishQueryFixture(t, f, next, "metadata-new")
	historical, err := f.repo.CountCatalogResources(ctx, "journal-pack", old, storeCountRequest())
	if err != nil {
		t.Fatal(err)
	}
	if historical.Totals[0] != 6 || !historical.Stale || historical.Generation != old {
		t.Fatal("a retained generation must keep its own numbers and mark stale", historical)
	}
	current, err := f.repo.CountCatalogResources(ctx, "journal-pack", "", storeCountRequest())
	if err != nil {
		t.Fatal(err)
	}
	if current.Totals[0] != 7 || current.Stale || current.Generation != newer {
		t.Fatal("the current generation must report the rebuilt count", current)
	}
}

func storeCountRequest() CatalogCountRequest {
	return CatalogCountRequest{
		Scopes:   []CatalogScope{{Kind: "item_model", Registry: "item"}, {Kind: "recipe", Registry: "recipe"}},
		Relation: &CatalogRelationCount{Role: "output", RefKind: "item"},
	}
}

// metadataOracle mirrors apps/web3/tests/generate-metadata-contract.mjs. Every
// expected number there comes from the production client functions the workbench
// used before these endpoints existed (indexCatalog/craftableItemCount/
// tagSuggestions/matchNamespace/applyFilter), so a difference is a real口径
// change instead of a hand-written wish.
type metadataOracle struct {
	Source string `json:"source"`
	Stats  struct {
		Items, Recipes, Craftable int64
	} `json:"stats"`
	Catalog struct {
		Items []struct {
			ID    string        `json:"id"`
			Tags  []string      `json:"tags"`
			Names []CatalogName `json:"names"`
		} `json:"items"`
		Tags []struct {
			ID, Registry, Status string
			Members              []string
		} `json:"tags"`
		Recipes []struct {
			ID, Type, Source, Path, Status string
			Refs                           []CatalogRecipeRef
		} `json:"recipes"`
	} `json:"catalog"`
	Namespaces     []CatalogNamespace `json:"namespaces"`
	TagCases       []metadataOracleTag
	NamespaceHints []struct {
		Needle string            `json:"needle"`
		Hit    *CatalogNamespace `json:"hit"`
	} `json:"namespaceHints"`
	FilterCases []struct {
		Wire       struct{ F, Fmode string }
		Query      resourcefs.Query
		Conditions []CatalogConditionCount
		Combined   int64
	} `json:"filterCases"`
}

type metadataOracleTag struct {
	Needle      string `json:"needle"`
	Suggestions []struct {
		ID      string `json:"id"`
		Members int64  `json:"members"`
	} `json:"suggestions"`
}

func readMetadataOracle(t *testing.T) metadataOracle {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "frontend-metadata.json"))
	if err != nil {
		t.Fatal(err)
	}
	var oracle metadataOracle
	if err = json.Unmarshal(body, &oracle); err != nil {
		t.Fatal(err)
	}
	if oracle.Source == "" || len(oracle.Catalog.Items) == 0 || len(oracle.FilterCases) == 0 {
		t.Fatal("metadata oracle is not a generated production fixture", oracle.Source)
	}
	return oracle
}

func (o metadataOracle) catalog() Catalog {
	c := Catalog{BuiltAt: 1}
	for _, item := range o.Catalog.Items {
		c.Items = append(c.Items, CatalogItem{ID: item.ID, Tags: item.Tags, Names: item.Names})
	}
	for _, tag := range o.Catalog.Tags {
		c.Tags = append(c.Tags, CatalogTag{ID: tag.ID, Registry: tag.Registry, Status: tag.Status, Members: tag.Members})
	}
	for _, recipe := range o.Catalog.Recipes {
		c.Recipes = append(c.Recipes, CatalogRecipe{ID: recipe.ID, Type: recipe.Type, Source: recipe.Source, Path: recipe.Path, Status: recipe.Status, Payload: json.RawMessage(`{}`), Refs: recipe.Refs})
	}
	return c
}

func TestCatalogMetadataHelpersMatchGeneratedFrontendOracle(t *testing.T) {
	oracle := readMetadataOracle(t)
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	generation := publishQueryFixture(t, f, oracle.catalog(), "metadata-oracle")

	counts, err := f.repo.CountCatalogResources(ctx, "journal-pack", generation, storeCountRequest())
	if err != nil {
		t.Fatal(err)
	}
	if counts.Totals[0] != oracle.Stats.Items || counts.Totals[1] != oracle.Stats.Recipes || counts.Relation != oracle.Stats.Craftable {
		t.Fatal("generation totals differ from the client computations", counts, oracle.Stats)
	}

	page, err := f.repo.ListCatalogNamespaces(ctx, "journal-pack", CatalogNamespaceQuery{Kind: "item_model", Registry: "item", Generation: generation, Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Namespaces) != len(oracle.Namespaces) {
		t.Fatal("namespace groups differ", page.Namespaces, oracle.Namespaces)
	}
	groups := map[string]int64{}
	for _, item := range page.Namespaces {
		groups[item.Namespace] = item.Count
	}
	for _, want := range oracle.Namespaces {
		if groups[want.Namespace] != want.Count {
			t.Fatal("namespace count differs from indexCatalog", want, groups[want.Namespace])
		}
	}
	for i := 1; i < len(page.Namespaces); i++ {
		previous, current := page.Namespaces[i-1], page.Namespaces[i]
		if previous.Count < current.Count || (previous.Count == current.Count && previous.Namespace > current.Namespace) {
			t.Fatal("namespaces must order by count then namespace", page.Namespaces)
		}
	}
	if page.Namespaces[0].Count != oracle.Namespaces[0].Count {
		t.Fatal("the client's leading namespace must stay the leading row", page.Namespaces, oracle.Namespaces)
	}

	for _, hint := range oracle.NamespaceHints {
		found, err := f.repo.ListCatalogNamespaces(ctx, "journal-pack", CatalogNamespaceQuery{Kind: "item_model", Registry: "item", Generation: generation, Prefix: hint.Needle})
		if err != nil {
			t.Fatal(hint.Needle, err)
		}
		if hint.Hit == nil {
			if len(found.Namespaces) != 0 {
				t.Fatal("matchNamespace found nothing here", hint.Needle, found.Namespaces)
			}
			continue
		}
		if len(found.Namespaces) == 0 || found.Namespaces[0].Count != hint.Hit.Count {
			t.Fatal("namespace hint ranking differs from matchNamespace", hint, found.Namespaces)
		}
		if groups[hint.Hit.Namespace] != hint.Hit.Count {
			t.Fatal("namespace hint size differs", hint)
		}
	}

	for _, testCase := range oracle.TagCases {
		suggestions, err := f.repo.ListCatalogTagSuggestions(ctx, "journal-pack", CatalogTagSuggestionQuery{Registry: "item", Generation: generation, Needle: testCase.Needle, Limit: 20})
		if err != nil {
			t.Fatal(testCase.Needle, err)
		}
		got := make([]string, 0, len(suggestions.Tags))
		for _, item := range suggestions.Tags {
			got = append(got, item.ID+":"+strconv.FormatInt(item.Members, 10))
		}
		want := make([]string, 0, len(testCase.Suggestions))
		for _, item := range testCase.Suggestions {
			want = append(want, item.ID+":"+strconv.FormatInt(item.Members, 10))
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatal("tag suggestions differ from tagSuggestions", testCase.Needle, got, want)
		}
	}

	for _, testCase := range oracle.FilterCases {
		query := testCase.Query
		query.Generation = generation
		counted, err := f.repo.CountCatalogFilters(ctx, "journal-pack", query)
		if err != nil {
			t.Fatal(testCase.Wire, err)
		}
		if !reflect.DeepEqual(counted.Conditions, testCase.Conditions) {
			t.Fatal("condition counts differ from applyFilter", testCase.Wire, counted.Conditions, testCase.Conditions)
		}
		if counted.Combined != testCase.Combined {
			t.Fatal("combined count differs from applyFilter", testCase.Wire, counted.Combined, testCase.Combined)
		}
	}
}
