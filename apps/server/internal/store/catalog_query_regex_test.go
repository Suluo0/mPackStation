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
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func TestCatalogRegexMatchesProductionFrontendOracle(t *testing.T) {
	body, err := os.ReadFile("testdata/frontend-regex.json")
	if err != nil {
		t.Fatal(err)
	}
	var oracle struct {
		Cases []struct {
			Q, F    string
			Query   resourcefs.Query
			Matches []string
		}
	}
	var items catalogFilterOracle
	if err = json.Unmarshal(body, &oracle); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(body, &items); err != nil {
		t.Fatal(err)
	}
	f := filterCatalogFixture(t, items)
	for _, test := range oracle.Cases {
		q := test.Query
		q.Kind, q.Registry, q.Limit = "item_model", "item", 200
		page, err := f.repo.QueryCatalogResources(context.Background(), "journal-pack", q)
		if err != nil {
			t.Fatal(test.Q, test.F, err)
		}
		got := resourceIDs(page.Resources)
		sort.Strings(got)
		if !reflect.DeepEqual(got, test.Matches) {
			t.Fatalf("q=%q f=%q got=%v want=%v", test.Q, test.F, got, test.Matches)
		}
	}
	if countCatalogRegexSessions() != 0 || len(catalogRegexSlots) != 0 {
		t.Fatal("query retained a compiled session")
	}
}

func TestCatalogRegexSQLBudgetAndTwoSessionAdmission(t *testing.T) {
	ctx := context.Background()
	q := resourcefs.Query{Kind: "item_model", Registry: "item", Text: "/.", Limit: 60}
	f := newProjectJournalFixture(t, true)
	generation := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:one"}, {ID: "demo:two"}}}, "regex-budget")
	s, err := newCatalogRegexSession(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	s.maxTerms = 1
	stmt, args := catalogQueryStatementWithRegex("journal-pack", generation, q, queryCursor{}, s)
	rows, sqlErr := f.db.QueryContext(s.ctx, stmt, args...)
	if sqlErr == nil {
		for rows.Next() {
		}
		sqlErr = errors.Join(rows.Err(), rows.Close())
	}
	if !errors.Is(s.failure(sqlErr), ErrCatalogSearchBudget) {
		t.Fatal("SQL callback lost the execution error", sqlErr)
	}
	s.close()
	first, err := newCatalogRegexSession(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	defer first.close()
	second, err := newCatalogRegexSession(ctx, resourcefs.Query{Text: "/two"})
	if err != nil {
		t.Fatal(err)
	}
	defer second.close()
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Millisecond)
	defer cancel()
	if third, err := newCatalogRegexSession(waitCtx, q); third != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("admission ignored cancellation", third, err)
	}
	if yes, err := first.match(0, "one"); !yes || err != nil {
		t.Fatal(yes, err)
	}
	if yes, err := second.match(0, "one"); yes || err != nil {
		t.Fatal("pattern leaked between requests", yes, err)
	}
}

func countCatalogRegexSessions() int {
	count := 0
	catalogRegexSessions.Range(func(_, _ any) bool { count++; return true })
	return count
}

func TestCatalogRegexSessionCancellationBudgetIsolationAndCleanup(t *testing.T) {
	q := resourcefs.Query{Text: "/door"}
	s, err := newCatalogRegexSession(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	s.maxTerms = 1
	if yes, err := s.match(0, "door"); err != nil || !yes {
		t.Fatal(yes, err)
	}
	if yes, err := s.match(0, "door"); yes || !errors.Is(err, ErrCatalogSearchBudget) {
		t.Fatal("budget returned a partial success", yes, err)
	}
	if !errors.Is(s.failure(errors.New("SQL callback error")), ErrCatalogSearchBudget) {
		t.Fatal("typed error lost at SQL boundary")
	}
	s.close()
	ctx, cancel := context.WithCancel(context.Background())
	s, err = newCatalogRegexSession(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if yes, err := s.match(0, "door"); yes || !errors.Is(err, context.Canceled) {
		t.Fatal(yes, err)
	}
	s.close()
	ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	f := newProjectJournalFixture(t, true)
	publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:door"}}}, "regex-cancel")
	if page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q); !errors.Is(err, context.DeadlineExceeded) || len(page.Resources) != 0 || page.Generation != "" {
		t.Fatal("cancellation returned an incomplete page", page, err)
	}
	if countCatalogRegexSessions() != 0 || len(catalogRegexSlots) != 0 {
		t.Fatal("session leak")
	}
}

func TestCatalogRegexFullPagingOriginalLabelsAndFTSPlan(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	c := Catalog{BuiltAt: 1}
	for i := 0; i < 241; i++ {
		c.Items = append(c.Items, CatalogItem{ID: fmt.Sprintf("demo:door_%03d", i), Names: []CatalogName{{Locale: "zh_cn", Name: "  Door  "}}})
	}
	generation := publishQueryFixture(t, f, c, "regex-pages")
	ctx := context.Background()
	q := resourcefs.Query{Kind: "item_model", Registry: "item", Text: "/(?<=:)door_", Limit: 37}
	var ids []string
	for pages := 0; ; pages++ {
		if pages >= 8 {
			t.Fatal("pagination failed to terminate")
		}
		page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, resourceIDs(page.Resources)...)
		if page.NextCursor == "" {
			break
		}
		q.Cursor = page.NextCursor
	}
	if len(ids) != 241 {
		t.Fatal("truncated candidates", len(ids))
	}
	for i, id := range ids {
		if id != fmt.Sprintf("demo:door_%03d", i) {
			t.Fatal("duplicates or incorrect order", ids)
		}
	}
	q.Cursor = ""
	s, err := newCatalogRegexSession(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	stmt, args := catalogQueryStatementWithRegex("journal-pack", generation, q, queryCursor{}, s)
	rows, err := f.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+stmt, args...)
	if err != nil {
		t.Fatal(err)
	}
	var plan strings.Builder
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err = rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(detail)
		plan.WriteByte('\n')
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil || !strings.Contains(plan.String(), "catalog_query_fts VIRTUAL TABLE INDEX") || strings.Contains(stmt, "raw_text") {
		t.Fatal(plan.String(), err)
	}
	t.Log(plan.String())
	q.Text = "/^  door  $"
	page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
	if err != nil || len(page.Resources) != 37 || page.Resources[0].Name != "  Door  " {
		t.Fatal("regex read trimmed labels", page, err)
	}
}

func TestCatalogRegexRetainedGenerationAndChangedExpression(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	old := Catalog{BuiltAt: 1, Items: []CatalogItem{
		{ID: "demo:a", Names: []CatalogName{{Locale: "zh_cn", Name: "Door_1"}}},
		{ID: "demo:b", Names: []CatalogName{{Locale: "zh_cn", Name: "Door_2"}}},
	}}
	generation := publishQueryFixture(t, f, old, "regex-old")
	ctx := context.Background()
	q := resourcefs.Query{Kind: "item_model", Registry: "item", Text: "/^door_[0-9]$", Limit: 1}
	first, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
	if err != nil || len(first.Resources) != 1 || first.NextCursor == "" || first.Generation != generation {
		t.Fatal(first, err)
	}
	current := Catalog{BuiltAt: 2, Items: []CatalogItem{
		{ID: "demo:a", Names: []CatalogName{{Locale: "zh_cn", Name: "Stone_1"}}},
		{ID: "demo:b", Names: []CatalogName{{Locale: "zh_cn", Name: "Stone_2"}}},
	}}
	publishQueryFixture(t, f, current, "regex-new")
	if page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q); err != nil || len(page.Resources) != 0 {
		t.Fatal("current search used historical names", page, err)
	}
	q.Cursor = first.NextCursor
	second, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
	if err != nil || len(second.Resources) != 1 || second.Resources[0].ID != "demo:b" || !second.Stale || second.Generation != generation || second.NextCursor != "" {
		t.Fatal("retained regex page mixed generations", second, err)
	}
	q.Text = "/^stone_[0-9]$"
	if page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q); !errors.Is(err, ErrCatalogCursorConflict) || len(page.Resources) != 0 {
		t.Fatal("expression change reused a cursor", page, err)
	}
}
