package store

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// Compare the SQL publication itself, independently from extraction, snapshot
// compilation, compatibility writes and the OS cache. One new name also changes
// the order and pinyin. The edited recipe changes output count with the same ID.
func TestIncrementalPublicationCost(t *testing.T) {
	if os.Getenv("MPACK_INCREMENTAL_COST") != "1" {
		t.Skip("opt-in catalog cost measurement")
	}
	f := newProjectJournalFixture(t, true)
	ctx := t.Context()
	const pack = "journal-pack"
	state, err := f.repo.ReadCatalogState(ctx, pack)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := f.repo.GetPackConfigRevision(ctx, pack)
	if err != nil {
		t.Fatal(err)
	}
	const n = 1800
	c := Catalog{Revision: state.SourceRevision, BuiltAt: 1}
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("demo:key_%04d", i)
		c.Items = append(c.Items, CatalogItem{ID: id, Names: []CatalogName{
			{Locale: "en_us", Name: fmt.Sprintf("Copper crate %04d", i)}, {Locale: "zh_cn", Name: fmt.Sprintf("有色金属工具 %04d", i)},
			{Locale: "zh_tw", Name: fmt.Sprintf("有色金屬工具 %04d", i)}, {Locale: "de_de", Name: fmt.Sprintf("Kupferkiste %04d", i)}}})
		c.Recipes = append(c.Recipes, CatalogRecipe{ID: id, Status: "parsed", Payload: []byte(`{"type":"demo:test"}`), Refs: []CatalogRecipeRef{{Role: "input", Kind: "item", ID: "demo:raw", Count: 1}, {Role: "output", Kind: "item", ID: id, Count: 1}}})
	}
	measure := func(phase string, changed int) {
		t.Helper()
		var ops, statements, txns int64
		scope := ObserveCatalogPublication(ctx, func(p CatalogPublicationProgress) {
			ops += int64(p.Operations)
			statements += int64(p.Statements)
			txns += int64(p.Transactions)
		})
		size := func() int64 {
			var size int64
			if err := f.db.QueryRow("SELECT page_count*page_size FROM pragma_page_count(),pragma_page_size()").Scan(&size); err != nil {
				t.Fatal(err)
			}
			return size
		}
		before := size()
		at := time.Now()
		if err := f.repo.PublishCatalogGeneration(scope, pack, revision, c, "test", phase); err != nil {
			t.Fatal(err)
		}
		duration := time.Since(at)
		var id string
		if err := f.db.QueryRow("SELECT current_generation_id FROM packs WHERE id=?", pack).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s elapsed=%v page_growth_bytes=%d operations=%d statements=%d transactions=%d", phase, duration, size()-before, ops, statements, txns)
		for table, want := range map[string]int{"catalog_query_entries": n * 2, "catalog_query_terms": changed * 6, "catalog_query_pinyin": changed * 2, "catalog_recipe_presentations": changed, "catalog_query_recipe_refs": changed * 2, "catalog_query_name_orders": changed * 5} {
			if n := tagMemberRows(t, f.db, "SELECT count(*) FROM "+table+" WHERE generation_id=?", id); n != want {
				t.Fatalf("%s %s rows=%d want=%d", phase, table, n, want)
			}
		}
	}
	measure("cold", n)
	c.BuiltAt++
	c.Items[0].Names[1].Name = "更新后的工具"
	c.Recipes[0].Refs[1].Count = 2
	measure("changed", 1)
	if err := CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}
