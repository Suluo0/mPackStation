package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func orderingPageIDs(page resourcefs.Page) []string {
	ids := make([]string, len(page.Resources))
	for i, item := range page.Resources {
		ids[i] = item.ID
	}
	return ids
}

func TestCatalogOrderingPagesMatchProductionFrontend(t *testing.T) {
	body, err := os.ReadFile("testdata/frontend-sort.json")
	if err != nil {
		t.Fatal(err)
	}
	var oracle struct {
		Items []struct{ ID, DisplayName string }
		Cases []struct {
			Sort, Dir string
			IDs       []string
		}
	}
	if err = json.Unmarshal(body, &oracle); err != nil {
		t.Fatal(err)
	}
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	c := Catalog{BuiltAt: 1}
	for _, item := range oracle.Items {
		c.Items = append(c.Items, CatalogItem{ID: item.ID, Names: []CatalogName{{Locale: "zh_cn", Name: item.DisplayName}}})
	}
	generation := publishQueryFixture(t, f, c, "ordering")
	for _, tc := range oracle.Cases {
		t.Run(tc.Sort+"/"+tc.Dir, func(t *testing.T) {
			q := resourcefs.Query{Kind: "item_model", Registry: "item", Sort: tc.Sort, Order: tc.Dir, Limit: 7, WithTotal: true}
			read := func(q resourcefs.Query) resourcefs.Page {
				t.Helper()
				p, e := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
				if e != nil {
					t.Fatal(e)
				}
				if p.Generation != generation {
					t.Fatal(p.Generation)
				}
				return p
			}
			first := read(q)
			if first.Total == nil || *first.Total != int64(len(tc.IDs)) || first.PreviousCursor != "" {
				t.Fatal(first)
			}
			all := orderingPageIDs(first)
			previous := first
			page := first
			for page.NextCursor != "" {
				q.Cursor = page.NextCursor
				q.WithTotal = false
				page = read(q)
				if page.Total != nil || page.PreviousCursor == "" {
					t.Fatal(page)
				}
				backQ := q
				backQ.Cursor = page.PreviousCursor
				back := read(backQ)
				if !reflect.DeepEqual(orderingPageIDs(back), orderingPageIDs(previous)) {
					t.Fatal("previous", orderingPageIDs(back), orderingPageIDs(previous))
				}
				all = append(all, orderingPageIDs(page)...)
				previous = page
			}
			if !reflect.DeepEqual(all, tc.IDs) {
				t.Fatal("full seek order", all, tc.IDs)
			}
			q.Cursor = ""
			q.Seek = "last"
			q.WithTotal = true
			last := read(q)
			if last.NextCursor != "" || last.PreviousCursor == "" || !reflect.DeepEqual(orderingPageIDs(last), tc.IDs[len(tc.IDs)-7:]) || *last.Total != int64(len(tc.IDs)) {
				t.Fatal("last", last)
			}
			q.Seek = ""
			q.Cursor = last.PreviousCursor
			back := read(q)
			if !reflect.DeepEqual(orderingPageIDs(back), tc.IDs[len(tc.IDs)-14:len(tc.IDs)-7]) {
				t.Fatal("last previous", back)
			}
			for _, change := range []resourcefs.Query{{Sort: "def", Order: tc.Dir}, {Sort: tc.Sort, Order: "desc"}} {
				altered := q
				altered.Sort, altered.Order = change.Sort, change.Order
				if altered.Sort == q.Sort && altered.Order == q.Order {
					continue
				}
				if _, e := f.repo.QueryCatalogResources(ctx, "journal-pack", altered); !errors.Is(e, ErrCatalogCursorConflict) {
					t.Fatal("cursor reinterpreted", e)
				}
			}
		})
	}
}

func TestCatalogOrderingSeekUsesStoredIndexes(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	g := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:door", Names: []CatalogName{{Locale: "zh_cn", Name: "竹门"}}}}}, "plans")
	for _, sort := range []string{"def", "id", "type", "name"} {
		for _, seek := range []string{"", "last", "cursor"} {
			q := resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "zh_cn", Sort: sort, Limit: 60}
			cursor := queryCursor{Sort: "a", Tie: "demo:a", Key: "a"}
			if seek == "cursor" {
				q.Cursor = "cursor"
			} else {
				q.Seek = seek
			}
			statement, args := catalogQueryStatement("journal-pack", g, q, cursor)
			rows, err := f.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+statement, args...)
			if err != nil {
				t.Fatal(err)
			}
			details := []string{}
			for rows.Next() {
				var a, b, c int
				var detail string
				if err = rows.Scan(&a, &b, &c, &detail); err != nil {
					rows.Close()
					t.Fatal(err)
				}
				details = append(details, detail)
			}
			err = errors.Join(rows.Err(), rows.Close())
			if err != nil {
				t.Fatal(err)
			}
			plan := strings.Join(details, "\n")
			if strings.Contains(plan, "USE TEMP B-TREE FOR ORDER BY") {
				t.Fatal(sort, seek, plan)
			}
			want := "catalog_query_" + sort + "_order"
			if sort == "def" {
				want = "catalog_query_browse"
			}
			if !strings.Contains(plan, want) {
				t.Fatal(sort, seek, plan)
			}
		}
	}
}

func TestCatalogTotalUsesAllFilteredResultsAndLocaleFallback(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	c := Catalog{BuiltAt: 1, Items: []CatalogItem{
		{ID: "demo:a", Names: []CatalogName{{Locale: "zh_cn", Name: "竹门"}, {Locale: "en_us", Name: "Z door"}}},
		{ID: "demo:b", Names: []CatalogName{{Locale: "en_us", Name: "A door"}}},
		{ID: "other:c", Names: []CatalogName{{Locale: "zh_cn", Name: "竹子"}}},
	}}
	publishQueryFixture(t, f, c, "totals")
	for _, tc := range []struct {
		Query resourcefs.Query
		IDs   []string
		Total int64
	}{
		{resourcefs.Query{Locale: "zh_cn", Sort: "name"}, []string{"demo:a", "other:c", "demo:b"}, 3},
		{resourcefs.Query{Locale: "fr_fr", Sort: "name"}, []string{"demo:b", "other:c", "demo:a"}, 3},
		{resourcefs.Query{Text: "door", Sort: "def", Limit: 1}, []string{"demo:a"}, 2},
		{resourcefs.Query{Text: "竹", Namespace: "demo", Sort: "def"}, []string{"demo:a"}, 1},
		{resourcefs.Query{Text: "/[d]oor", Sort: "def", Limit: 1}, []string{"demo:a"}, 2},
		{resourcefs.Query{Text: "missing", Sort: "name"}, []string{}, 0},
	} {
		q := tc.Query
		q.Kind, q.Registry, q.WithTotal = "item_model", "item", true
		p, e := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
		if e != nil || p.Total == nil || *p.Total != tc.Total || !reflect.DeepEqual(orderingPageIDs(p), tc.IDs) {
			t.Fatal(tc, p, e)
		}
	}
	for _, q := range []resourcefs.Query{{Sort: "bad"}, {Order: "bad"}, {Seek: "bad"}, {Seek: "last", Cursor: "cursor"}} {
		if _, e := f.repo.QueryCatalogResources(ctx, "journal-pack", q); !errors.Is(e, ErrInvalidArgument) {
			t.Fatal(q, e)
		}
	}
}

func TestCatalogOrderingHistoricalGenerationAndRankedNavigation(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	c := Catalog{BuiltAt: 1, Items: []CatalogItem{
		{ID: "demo:contains", Names: []CatalogName{{Locale: "zh_cn", Name: "red iron"}}},
		{ID: "demo:exact", Names: []CatalogName{{Locale: "zh_cn", Name: "iron"}}},
		{ID: "demo:prefix", Names: []CatalogName{{Locale: "zh_cn", Name: "iron ore"}}},
	}}
	old := publishQueryFixture(t, f, c, "old-order")
	for _, dir := range []string{"asc", "desc"} {
		q := resourcefs.Query{Text: "iron", Order: dir, Limit: 1, WithTotal: true}
		first, e := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
		if e != nil || first.Total == nil || *first.Total != 3 {
			t.Fatal(first, e)
		}
		expected := []string{"demo:exact", "demo:prefix", "demo:contains"}
		if dir == "desc" {
			expected = []string{"demo:contains", "demo:prefix", "demo:exact"}
		}
		if first.Resources[0].ID != expected[0] {
			t.Fatal(first)
		}
		q.Cursor = first.NextCursor
		second, e := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
		if e != nil || second.Resources[0].ID != expected[1] {
			t.Fatal(second, e)
		}
		q.Cursor = second.PreviousCursor
		back, e := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
		if e != nil || back.Resources[0].ID != expected[0] || back.PreviousCursor != "" {
			t.Fatal(back, e)
		}
		q.Cursor = ""
		q.Seek = "last"
		last, e := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
		if e != nil || last.Resources[0].ID != expected[2] || last.NextCursor != "" {
			t.Fatal(last, e)
		}
	}
	latest := publishQueryFixture(t, f, Catalog{BuiltAt: 2, Items: []CatalogItem{{ID: "demo:new"}}}, "new-order")
	q := resourcefs.Query{Generation: old, Sort: "name", WithTotal: true, Limit: 1, Seek: "last"}
	historical, e := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
	if e != nil || !historical.Stale || historical.Generation == latest || *historical.Total != 3 || historical.Resources[0].ID != "demo:contains" {
		t.Fatal(historical, e)
	}
	q.Generation = ""
	q.Seek = ""
	q.Cursor = historical.PreviousCursor
	previous, e := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
	if e != nil || previous.Generation != old || !previous.Stale || *previous.Total != 3 || previous.Resources[0].ID != "demo:prefix" {
		t.Fatal(previous, e)
	}
}

func TestCatalogOrderingUpgradeFrom38PreservesDataWithoutImplicitBuild(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if db != nil {
			_ = db.Close()
		}
	}()
	db.SetMaxOpenConns(1)
	if err = configure(db); err != nil {
		t.Fatal(err)
	}
	if err = ensureMigrationTable(db); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.version > 38 {
			break
		}
		if err = applyMigration(db, m); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{
		`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('old','Old',1,1,1)`,
		`INSERT INTO catalog_generations(pack_id,id,config_revision,input_sha256,resolver_version,status,completeness,started_at,query_version) VALUES('old','oldgen',1,'','test','building','complete',1,'resource-query-v2')`,
		`INSERT INTO content_keys(pack_id,id,kind,registry,resource_key) VALUES('old','oldkey','item_model','item','demo:door')`,
		`INSERT INTO catalog_entries(pack_id,generation_id,key_id,availability,completeness) VALUES('old','oldgen','oldkey','available','complete')`,
		`INSERT INTO catalog_query_entries(pack_id,generation_id,key_id,kind,registry,resource_id,sort_key) VALUES('old','oldgen','oldkey','item_model','item','demo:door','demo:door')`,
		`UPDATE catalog_generations SET status='ready' WHERE id='oldgen'`,
		`UPDATE packs SET current_generation_id='oldgen' WHERE id='old'`,
	} {
		if _, err = db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	tableCount(t, db, "catalog_query_entries", 1)
	tableCount(t, db, "catalog_query_name_orders", 0)
	if _, err = NewRepository(db).QueryCatalogResources(context.Background(), "old", resourcefs.Query{Sort: "name", WithTotal: true}); !errors.Is(err, ErrCatalogQueryNotBuilt) {
		t.Fatal(err)
	}
	if err = CheckIntegrity(db); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	tableCount(t, db, "catalog_query_entries", 1)
	tableCount(t, db, "schema_migrations", CurrentSchemaVersion)
}

func TestCatalogOrderingScopeGuardsCascadeAndPublisherBudgets(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	old := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:door", Names: []CatalogName{{Locale: "zh_cn", Name: "竹门"}}}}}, "guard")
	tableCount(t, f.db, "catalog_query_name_orders", 2)
	for _, s := range []string{`UPDATE catalog_query_name_orders SET pack_id='wrong'`, `UPDATE catalog_query_name_orders SET registry='wrong'`, `UPDATE catalog_query_name_orders SET base_order='wrong'`, `INSERT INTO catalog_query_name_orders SELECT pack_id,generation_id,key_id,'other',kind,'wrong',name_order,base_order FROM catalog_query_name_orders LIMIT 1`} {
		if _, e := f.db.Exec(s); e == nil {
			t.Fatal("identity guard accepted", s)
		}
	}
	state, e := f.repo.ReadCatalogState(ctx, "journal-pack")
	if e != nil {
		t.Fatal(e)
	}
	revision, e := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if e != nil {
		t.Fatal(e)
	}
	bad := Catalog{BuiltAt: 2, Revision: state.SourceRevision, Items: []CatalogItem{{ID: "demo:oversized", Evidence: "reference", IconStatus: "missing", Names: []CatalogName{{Locale: "zh_cn", Name: strings.Repeat(" ", 1025) + "竹"}}}}}
	if e = f.repo.PublishCatalogGeneration(ctx, "journal-pack", revision, bad, "test", "budget-label"); !errors.Is(e, ErrInvalidArgument) {
		t.Fatal(e)
	}
	bad.Items[0].Names = nil
	for i := 0; i < 257; i++ {
		bad.Items[0].Names = append(bad.Items[0].Names, CatalogName{Locale: fmt.Sprintf("locale_%03d", i), Name: "door"})
	}
	if e = f.repo.PublishCatalogGeneration(ctx, "journal-pack", revision, bad, "test", "budget-locales"); !errors.Is(e, ErrCatalogQueryTooLarge) {
		t.Fatal(e)
	}
	p, e := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Sort: "name"})
	if e != nil || p.Generation != old || len(p.Resources) != 1 {
		t.Fatal(p, e)
	}
	if e = f.repo.WithTx(ctx, func(tx *Repository) error { return tx.DeletePack(ctx, "journal-pack") }); e != nil {
		t.Fatal(e)
	}
	tableCount(t, f.db, "catalog_query_name_orders", 0)
	if e = CheckIntegrity(f.db); e != nil {
		t.Fatal(e)
	}
}
