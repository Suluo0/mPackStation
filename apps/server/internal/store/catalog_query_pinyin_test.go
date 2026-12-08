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
	"sort"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func TestCatalogPinyinSearchMatchesProductionFrontendOracle(t *testing.T) {
	body, err := os.ReadFile("../catalogtext/testdata/frontend-pinyin.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases       []struct{ ID, Name string }
		SearchCases []struct {
			Q       string
			Matches []string
		}
	}
	if err = json.Unmarshal(body, &fixture); err != nil {
		t.Fatal(err)
	}
	f := newProjectJournalFixture(t, true)
	c := Catalog{BuiltAt: 1}
	for _, item := range fixture.Cases {
		c.Items = append(c.Items, CatalogItem{ID: item.ID, Names: []CatalogName{{Locale: "zh_cn", Name: item.Name}}})
	}
	publishQueryFixture(t, f, c, "phonetics")
	// Each query's oracle is evaluated against all names, including names which
	// did not generate that query themselves. This catches index false positives.
	if len(fixture.SearchCases) < 100 {
		t.Fatal("incomplete query/name oracle")
	}
	for _, oracle := range fixture.SearchCases {
		q, want := oracle.Q, oracle.Matches
		page, err := f.repo.QueryCatalogResources(context.Background(), "journal-pack", resourcefs.Query{Kind: "item_model", Registry: "item", Text: q, Limit: 200})
		if err != nil {
			t.Fatal(q, err)
		}
		got := []string{}
		for _, res := range page.Resources {
			got = append(got, res.ID)
		}
		sort.Strings(got)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("q=%q got=%v want=%v", q, got, want)
		}
	}
}

func TestCatalogPinyinIndexedMixedSearchPagesAndRevisionIsolation(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	c := Catalog{BuiltAt: 1, Items: []CatalogItem{
		{ID: "demo:exact", Names: []CatalogName{{Locale: "en_us", Name: "zmen"}}},
		{ID: "demo:door", Names: []CatalogName{{Locale: "zh_cn", Name: "竹门"}}},
		{ID: "demo:egg", Names: []CatalogName{{Locale: "fr_fr", Name: "悦灵刷怪蛋"}}},
		{ID: "demo:skip", Names: []CatalogName{{Locale: "zh_cn", Name: "竹铁门"}}},
	}}
	first := publishQueryFixture(t, f, c, "first")
	page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Text: " ZMEN ", Limit: 1})
	if err != nil || len(page.Resources) != 1 || page.Resources[0].ID != "demo:exact" || page.NextCursor == "" {
		t.Fatal(page, err)
	}
	second, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Text: "zmen", Limit: 1, Cursor: page.NextCursor})
	if err != nil || len(second.Resources) != 1 || second.Resources[0].ID != "demo:door" || second.NextCursor != "" {
		t.Fatal(second, err)
	}
	for _, q := range []string{"sgdan", "shuaguaidan", "sgd", "shua"} {
		page, err = f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Text: q, Kind: "item_model", Registry: "item"})
		if err != nil || len(page.Resources) != 1 || page.Resources[0].ID != "demo:egg" {
			t.Fatal(q, page, err)
		}
	}
	for _, q := range []string{"zm", "zhumen", "zmen"} {
		page, err = f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Text: q, Kind: "item_model", Registry: "item"})
		if err != nil {
			t.Fatal(err)
		}
		for _, res := range page.Resources {
			if res.ID == "demo:skip" {
				t.Fatal("mixed query skipped a syllable", q, res)
			}
		}
	}
	newGen := publishQueryFixture(t, f, Catalog{BuiltAt: 2, Items: []CatalogItem{{ID: "demo:door", Names: []CatalogName{{Locale: "zh_cn", Name: "铁锭"}}}}}, "rename")
	page, err = f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Text: "zmen"})
	if err != nil || len(page.Resources) != 0 || page.Generation != newGen {
		t.Fatal(page, err)
	}
	page, err = f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Text: "zmen", Generation: first})
	if err != nil || len(page.Resources) != 2 || !page.Stale {
		t.Fatal(page, err)
	}
	page, err = f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Text: "td"})
	if err != nil || len(page.Resources) != 1 || page.Resources[0].Name != "铁锭" {
		t.Fatal(page, err)
	}
}

func TestCatalogPinyinSearchFindsBeyondFirstPageWithoutDroppingMatches(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	c := Catalog{BuiltAt: 1}
	for i := 0; i < 241; i++ {
		c.Items = append(c.Items, CatalogItem{ID: fmt.Sprintf("demo:egg_%03d", i), Names: []CatalogName{{Locale: "zh_cn", Name: "悦灵刷怪蛋"}}})
	}
	publishQueryFixture(t, f, c, "paged-phonetics")
	for _, text := range []string{"shuaguaidan", "sgd", "sgdan"} {
		q := resourcefs.Query{Kind: "item_model", Registry: "item", Text: text, Limit: 50}
		ids := map[string]bool{}
		for {
			page, err := f.repo.QueryCatalogResources(context.Background(), "journal-pack", q)
			if err != nil {
				t.Fatal(text, err)
			}
			if len(page.Resources) > 50 {
				t.Fatal("unbounded page", len(page.Resources))
			}
			for _, res := range page.Resources {
				if ids[res.ID] {
					t.Fatal("duplicate phonetic result", res.ID)
				}
				ids[res.ID] = true
			}
			if page.NextCursor == "" {
				break
			}
			q.Cursor = page.NextCursor
		}
		if len(ids) != 241 || !ids["demo:egg_240"] {
			t.Fatal(text, "incomplete phonetic search", len(ids))
		}
	}
}

func TestCatalogPinyinSQLPlansIntegrityAndScopeGuards(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	g := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:door", Names: []CatalogName{{Locale: "zh_cn", Name: "竹门"}}}}}, "first")
	statement, args := catalogQueryStatement("journal-pack", g, resourcefs.Query{Text: "zmen", Locale: "zh_cn", Limit: 60}, queryCursor{})
	rows, err := f.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+statement, args...)
	if err != nil {
		t.Fatal(err)
	}
	var details []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err = rows.Scan(&id, &parent, &unused, &detail); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		details = append(details, detail)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		t.Fatal(err)
	}
	plan := strings.Join(details, "\n")
	if !strings.Contains(plan, "catalog_pinyin_seed") || !strings.Contains(plan, "catalog_pinyin_fts VIRTUAL TABLE INDEX") || !strings.Contains(plan, "term_id=? AND syllable_no=?") {
		t.Fatal(plan)
	}
	t.Log(plan)
	var term int64
	if err = f.db.QueryRow(`SELECT term_id FROM catalog_query_pinyin LIMIT 1`).Scan(&term); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE catalog_query_pinyin SET pack_id='other' WHERE term_id=?`,
		`INSERT INTO catalog_query_pinyin_syllables(term_id,pack_id,generation_id,syllable_no,syllable,first_letter) VALUES(?,'other','wrong',9,'zhu','z')`,
		`UPDATE catalog_query_pinyin_syllables SET syllable='wrong' WHERE term_id=?`,
	} {
		if _, err = f.db.Exec(q, term); err == nil {
			t.Fatal("scope/identity guard failed", q)
		}
	}
	if _, err = f.db.Exec(`INSERT INTO catalog_query_pinyin(term_id,pack_id,generation_id,key_id,full_text,initials,grams) SELECT id,pack_id,generation_id,key_id,'bad','b','b' FROM catalog_query_terms WHERE role='id' LIMIT 1`); err == nil {
		t.Fatal("ID accepted as phonetic display name")
	}
	if _, err = f.db.Exec(`INSERT INTO catalog_pinyin_fts(catalog_pinyin_fts,rank) VALUES('integrity-check',1)`); err != nil {
		t.Fatal(err)
	}
	if err = f.repo.WithTx(ctx, func(tx *Repository) error { return tx.DeletePack(ctx, "journal-pack") }); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "catalog_query_pinyin", 0)
	tableCount(t, f.db, "catalog_query_pinyin_syllables", 0)
	var count int
	if err = f.db.QueryRow(`SELECT count(*) FROM catalog_pinyin_fts WHERE catalog_pinyin_fts MATCH ?`, catalogQueryScopeToken("journal-pack", g)).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	if err = CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogPinyinUpgradeFrom37KeepsOldDataAndRequiresRebuild(t *testing.T) {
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
		if m.version > 37 {
			break
		}
		if err = applyMigration(db, m); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('old','Old',1,1,1)`,
		`INSERT INTO catalog_generations(pack_id,id,config_revision,input_sha256,resolver_version,status,completeness,started_at,query_version) VALUES('old','oldgen',1,'','test','building','complete',1,'resource-query-v1')`,
		`INSERT INTO content_keys(pack_id,id,kind,registry,resource_key) VALUES('old','oldkey','item_model','item','demo:door')`,
		`INSERT INTO catalog_entries(pack_id,generation_id,key_id,availability,completeness) VALUES('old','oldgen','oldkey','available','complete')`,
		`INSERT INTO catalog_query_entries(pack_id,generation_id,key_id,kind,registry,resource_id,sort_key) VALUES('old','oldgen','oldkey','item_model','item','demo:door','demo:door')`,
		`INSERT INTO catalog_query_terms(pack_id,generation_id,key_id,term_no,role,locale,value,normalized,grams) VALUES('old','oldgen','oldkey',0,'id','','demo:door','demo:door','scopeold g64656d')`,
		`UPDATE catalog_generations SET status='ready' WHERE id='oldgen'`,
		`UPDATE packs SET current_generation_id='oldgen' WHERE id='old'`,
	} {
		if _, err = db.Exec(q); err != nil {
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
	tableCount(t, db, "catalog_query_terms", 1)
	tableCount(t, db, "catalog_query_pinyin", 0)
	if _, err = NewRepository(db).QueryCatalogResources(context.Background(), "old", resourcefs.Query{Text: "zm"}); !errors.Is(err, ErrCatalogQueryNotBuilt) {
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
	tableCount(t, db, "schema_migrations", CurrentSchemaVersion)
}
