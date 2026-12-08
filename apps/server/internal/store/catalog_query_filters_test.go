package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

type catalogFilterOracle struct {
	Items []struct {
		ID, DisplayName string
		Tags            []string
		Names           []struct{ Locale, Name string }
	}
	Cases []struct {
		Wire    struct{ Q, F, Fmode, NS string }
		Query   resourcefs.Query
		Matches []string
	}
	TagCases []struct {
		Q       string
		Aliases []string
		Matches []struct {
			ID    string
			Score int
		}
	}
}

func TestCatalogTagAndCombinedFiltersPageAllMembersAcrossVersions(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	c := Catalog{BuiltAt: 1}
	all, concept := []string{}, []string{}
	for i := 0; i < 241; i++ {
		id := fmt.Sprintf("demo:item_%03d", i)
		all = append(all, id)
		c.Items = append(c.Items, CatalogItem{ID: id, Names: []CatalogName{{Locale: "zh_cn", Name: "竹门"}}})
		if i >= 120 {
			concept = append(concept, id)
		}
	}
	c.Tags = []CatalogTag{{ID: "demo:tools", Registry: "item", Status: "resolved", Members: all}, {ID: "minecraft:pickaxes", Registry: "item", Status: "resolved", Members: concept}}
	generation := publishQueryFixture(t, f, c, "filter-pages")
	queries := []resourcefs.Query{
		{Text: "#tools", Aliases: []string{"minecraft:pickaxes"}},
		{FilterMode: "and", Filters: []resourcefs.Filter{{Field: "tag", Text: "tools", Aliases: []string{"minecraft:pickaxes"}}, {Field: "text", Text: "zmen"}}},
		{Text: "@dem", FilterMode: "or", Filters: []resourcefs.Filter{{Field: "tag", Text: "tools"}, {Field: "text", Text: "no_such_name"}}},
	}
	var firstCursor string
	readPages := func(q resourcefs.Query) []string {
		t.Helper()
		ids := []string{}
		for pageNumber := 0; ; pageNumber++ {
			if pageNumber >= 8 {
				t.Fatal("pagination did not terminate", q)
			}
			page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
			if err != nil || page.Generation != generation || len(page.Resources) > q.Limit {
				t.Fatal(page, err)
			}
			if firstCursor == "" && q.Text == "#tools" {
				firstCursor = page.NextCursor
			}
			for _, res := range page.Resources {
				ids = append(ids, res.ID)
			}
			if page.NextCursor == "" {
				return ids
			}
			q.Cursor = page.NextCursor
		}
	}
	for i, q := range queries {
		q.Kind, q.Registry, q.Limit = "item_model", "item", 37
		got := readPages(q)
		want := all
		if i == 0 {
			want = append(append([]string{}, concept...), all[:120]...)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatal("missing, duplicated or incorrectly ordered members", q, got, want)
		}
	}
	// A cursor stays on its published tag memberships after a new publication.
	c.Tags = []CatalogTag{{ID: "demo:tools", Registry: "item", Status: "resolved", Members: all[:5]}}
	newGeneration := publishQueryFixture(t, f, c, "filter-pages-new")
	q := queries[0]
	q.Kind, q.Registry, q.Limit, q.Cursor = "item_model", "item", 37, firstCursor
	oldTail := readPages(q)
	wantOld := append(append([]string{}, concept[37:]...), all[:120]...)
	if !reflect.DeepEqual(oldTail, wantOld) {
		t.Fatal("cursor mixed new tag memberships into historical results", oldTail)
	}
	q.Cursor = ""
	page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
	if err != nil || page.Generation != newGeneration || !reflect.DeepEqual(resourceIDs(page.Resources), all[:5]) {
		t.Fatal("current query did not use new membership", page, err)
	}
}

func resourceIDs(resources []resourcefs.Resource) []string {
	ids := make([]string, len(resources))
	for i, resource := range resources {
		ids[i] = resource.ID
	}
	return ids
}

func readCatalogFilterOracle(t *testing.T) catalogFilterOracle {
	t.Helper()
	body, err := os.ReadFile("testdata/frontend-filters.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture catalogFilterOracle
	if err = json.Unmarshal(body, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Items) < 10 || len(fixture.Cases) < 1000 {
		t.Fatal("incomplete frontend oracle")
	}
	return fixture
}
func filterCatalogFixture(t *testing.T, fixture catalogFilterOracle) *projectJournalFixture {
	t.Helper()
	f := newProjectJournalFixture(t, true)
	c := Catalog{BuiltAt: 1}
	tagMembers := map[string][]string{}
	for _, item := range fixture.Items {
		entry := CatalogItem{ID: item.ID, Names: []CatalogName{{Locale: "zh_cn", Name: item.DisplayName}}}
		for _, name := range item.Names {
			if name.Locale != "zh_cn" {
				entry.Names = append(entry.Names, CatalogName{Locale: name.Locale, Name: name.Name})
			}
		}
		c.Items = append(c.Items, entry)
		for _, tag := range item.Tags {
			tagMembers[tag] = append(tagMembers[tag], item.ID)
		}
	}
	ids := make([]string, 0, len(tagMembers))
	for id := range tagMembers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		c.Tags = append(c.Tags, CatalogTag{ID: id, Registry: "item", Status: "resolved", Members: tagMembers[id]})
	}
	// Block registry membership must never become an item tag match.
	c.Tags = append(c.Tags, CatalogTag{ID: "demo:blocks_only", Registry: "block", Status: "resolved", Members: []string{"minecraft:stone"}})
	publishQueryFixture(t, f, c, "filters")
	return f
}

func TestCatalogFiltersMatchFullProductionFrontendMatrix(t *testing.T) {
	oracle := readCatalogFilterOracle(t)
	f := filterCatalogFixture(t, oracle)
	for _, test := range oracle.Cases {
		q := test.Query
		q.Kind, q.Registry, q.Locale, q.Limit = "item_model", "item", "zh_cn", 200
		page, err := f.repo.QueryCatalogResources(context.Background(), "journal-pack", q)
		if err != nil {
			t.Fatal(test.Wire, err)
		}
		got := []string{}
		for _, res := range page.Resources {
			got = append(got, res.ID)
		}
		sort.Strings(got)
		if !reflect.DeepEqual(got, test.Matches) {
			t.Fatalf("wire=%+v query=%+v got=%v want=%v", test.Wire, q, got, test.Matches)
		}
	}
	page, err := f.repo.QueryCatalogResources(context.Background(), "journal-pack", resourcefs.Query{Kind: "item_model", Registry: "item", Text: "#blocks_only"})
	if err != nil || len(page.Resources) != 0 {
		t.Fatal("block tag leaked into items", page, err)
	}
	for _, test := range oracle.TagCases {
		q := resourcefs.Query{Kind: "item_model", Registry: "item", Text: test.Q, Aliases: test.Aliases}
		page, err := f.repo.QueryCatalogResources(context.Background(), "journal-pack", q)
		if err != nil {
			t.Fatal(err)
		}
		want := append([]struct {
			ID    string
			Score int
		}(nil), test.Matches...)
		sort.Slice(want, func(i, j int) bool {
			if want[i].Score != want[j].Score {
				return want[i].Score < want[j].Score
			}
			return want[i].ID < want[j].ID
		})
		if len(page.Resources) != len(want) {
			t.Fatal(test.Q, page, want)
		}
		for i, res := range page.Resources {
			if res.ID != want[i].ID {
				t.Fatal("tag ranking changed", test.Q, page, want)
			}
		}
	}
}

func TestCatalogFilterCursorBindingBudgetsAndNamespaceRangePlan(t *testing.T) {
	oracle := readCatalogFilterOracle(t)
	f := filterCatalogFixture(t, oracle)
	ctx := context.Background()
	q := resourcefs.Query{Kind: "item_model", Registry: "item", Filters: []resourcefs.Filter{{Field: "namespace", Text: "demo"}}, Limit: 1}
	page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
	if err != nil || page.NextCursor == "" {
		t.Fatal(page, err)
	}
	for _, mode := range []string{"field", "value", "aliases", "mode", "ns", "text"} {
		changed := q
		changed.Filters = append([]resourcefs.Filter(nil), q.Filters...)
		changed.Cursor = page.NextCursor
		switch mode {
		case "field":
			changed.Filters[0].Field = "text"
		case "value":
			changed.Filters[0].Text = "ae"
		case "aliases":
			changed.Filters[0].Aliases = []string{"demo:doors"}
		case "mode":
			changed.FilterMode = "or"
		case "ns":
			changed.Namespace = "demo"
		case "text":
			changed.Text = "#tools"
		}
		if _, err = f.repo.QueryCatalogResources(ctx, "journal-pack", changed); !errors.Is(err, ErrCatalogCursorConflict) {
			t.Fatal(mode, err)
		}
	}
	for _, bad := range []resourcefs.Query{{FilterMode: "broken"}, {Filters: make([]resourcefs.Filter, 17)}, {Filters: []resourcefs.Filter{{Field: "wrong", Text: "x"}}}, {Filters: []resourcefs.Filter{{Field: "tag", Text: ""}}}, {Namespace: string([]byte{0xff})}, {Aliases: make([]string, 17)}} {
		if _, err = f.repo.QueryCatalogResources(ctx, "journal-pack", bad); !errors.Is(err, ErrInvalidArgument) {
			t.Fatal(bad, err)
		}
	}
	for _, expression := range []resourcefs.Query{{Text: "/["}, {Filters: []resourcefs.Filter{{Field: "text", Text: "/["}}}} {
		if page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", expression); err != nil || len(page.Resources) != 0 {
			t.Fatal(err)
		}
	}
	q = resourcefs.Query{Kind: "item_model", Registry: "item", Text: "@ae", Limit: 60}
	statement, args := catalogQueryStatement("journal-pack", page.Generation, q, queryCursor{})
	rows, err := f.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+statement, args...)
	if err != nil {
		t.Fatal(err)
	}
	var plan strings.Builder
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err = rows.Scan(&id, &parent, &unused, &detail); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		plan.WriteString(detail)
		plan.WriteByte('\n')
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.String(), "catalog_query_browse") || !strings.Contains(plan.String(), "sort_key>?") || strings.Contains(plan.String(), "USE TEMP B-TREE FOR ORDER BY") {
		t.Fatal(plan.String())
	}
	t.Log(plan.String())
}
