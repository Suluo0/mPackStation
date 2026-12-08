package store

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func TestNameOrderStorageGrowsWithActualTranslationsNotLocaleProduct(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	items := []CatalogItem{}
	for i := 0; i < 40; i++ {
		items = append(items, CatalogItem{ID: fmt.Sprintf("demo:item_%02d", i), Names: []CatalogName{{Locale: "en_us", Name: fmt.Sprintf("Item %02d", i)}}})
	}
	items[0].Names = append(items[0].Names, CatalogName{Locale: "zh_cn", Name: "竹门"}, CatalogName{Locale: "fr_fr", Name: "Item 00"}, CatalogName{Locale: "de_de", Name: "Andere"})
	g := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: items}, "sparse-size")
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM catalog_query_name_orders WHERE pack_id='journal-pack' AND generation_id=?`, g).Scan(&count); err != nil || count != 42 {
		t.Fatalf("name order rows=%d, expected 40 shared fallbacks + 2 different translations: %v", count, err)
	}
	// Model the old dense representation by adding its redundant fallback rows.
	// Existing cursor anchors must produce exactly the same next page under it.
	ctx := context.Background()
	q := resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "zh_cn", Sort: "name", Limit: 7}
	first, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
	if err != nil {
		t.Fatal(err)
	}
	q.Cursor = first.NextCursor
	sparseNext, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`INSERT OR IGNORE INTO catalog_query_name_orders(pack_id,generation_id,key_id,locale,kind,registry,name_order,base_order) SELECT pack_id,generation_id,key_id,'zh_cn',kind,registry,name_order,base_order FROM catalog_query_name_orders WHERE pack_id='journal-pack' AND generation_id=? AND locale=''`, g); err != nil {
		t.Fatal(err)
	}
	denseNext, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
	if err != nil || !reflect.DeepEqual(orderingPageIDs(denseNext), orderingPageIDs(sparseNext)) || denseNext.NextCursor != sparseNext.NextCursor || denseNext.PreviousCursor != sparseNext.PreviousCursor {
		t.Fatal(sparseNext, denseNext, err)
	}
}
