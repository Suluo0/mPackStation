package service

import (
	"encoding/json"
	"reflect"
	"testing"

	"mpackstation/internal/store"
)

func TestCompactCatalogPreservesDomainFields(t *testing.T) {
	c := ItemCatalog{Generation: "generation-test", Revision: 7, BuiltAt: 9, Locale: "zh_cn", AvailableLocales: []string{"zh_cn", "en_us"}, Warnings: []string{"warning"},
		Items: []CatalogItemView{{ID: "test:item", KeyID: "key-test", DisplayName: "名称", ResolvedLocale: "zh_cn", Evidence: "model", ModelPath: "models/item.json", IconStatus: "missing", IconReason: "runtime",
			Names: []store.CatalogName{{Locale: "en_us", Name: "Item", Key: "item.test.item", Source: "test"}}, Tags: []string{"test:tag"}}},
		Tags: []CatalogTagView{{Registry: "item", ID: "test:tag", DisplayName: "类别", ResolvedLocale: "zh_cn", Status: "resolved", LabelSource: "lang", Diagnostics: []string{"tag diagnostic"}, Members: []string{"test:item"}}},
		Recipes: []CatalogRecipeView{{ID: "test:recipe", Type: "test:type", Status: "parsed", Payload: json.RawMessage(`{"custom":{"untouched":true},"pattern":["##"]}`), Diagnostics: []string{"recipe diagnostic"},
			Refs: []store.CatalogRecipeRef{{Role: "input", Kind: "item_tag", ID: "test:tag", Slot: 3, Alternative: 2, Count: 4}, {Role: "output", Kind: "item", ID: "test:item", Slot: 0, Alternative: 0, Count: 5}}}},
	}
	w := compactCatalog(c)
	if w.Version != 1 || w.Generation != "generation-test" || !reflect.DeepEqual(w.ItemKeyIDs, []string{"key-test"}) || w.Revision != 7 || w.BuiltAt != 9 || w.Locale != c.Locale || !reflect.DeepEqual(w.AvailableLocales, c.AvailableLocales) || !reflect.DeepEqual(w.Warnings, c.Warnings) {
		t.Fatal("metadata changed")
	}
	s := func(v any) string { return w.Strings[v.(int)] }
	got := []string{}
	for _, v := range w.Items[0][:7] {
		got = append(got, s(v))
	}
	if !reflect.DeepEqual(got, []string{"test:item", "名称", "zh_cn", "model", "models/item.json", "missing", "runtime"}) {
		t.Fatal(got)
	}
	n := w.Items[0][7].([][4]int)[0]
	if !reflect.DeepEqual([]string{w.Strings[n[0]], w.Strings[n[1]], w.Strings[n[2]], w.Strings[n[3]]}, []string{"en_us", "Item", "item.test.item", "test"}) {
		t.Fatal("translation provenance changed")
	}
	if w.Strings[w.Items[0][8].([]int)[0]] != "test:tag" || w.Strings[w.Tags[0][6].([]int)[0]] != "test:item" {
		t.Fatal("tag links changed")
	}
	if !reflect.DeepEqual(w.Recipes[0][3], c.Recipes[0].Payload) || !reflect.DeepEqual(w.Recipes[0][4], c.Recipes[0].Diagnostics) {
		t.Fatal("raw definition/diagnostics changed")
	}
	refs := w.Recipes[0][5].([][6]int)
	if refs[0][0] != 0 || refs[0][1] != 1 || w.Strings[refs[0][2]] != "test:tag" || refs[0][3] != 3 || refs[0][4] != 2 || refs[0][5] != 4 || refs[1][0] != 1 || refs[1][1] != 0 || w.Strings[refs[1][2]] != "test:item" || refs[1][5] != 5 {
		t.Fatal("reference roles, slots or quantities changed")
	}
	seen := map[string]bool{}
	for _, v := range w.Strings {
		if seen[v] {
			t.Fatal("dictionary contains duplicates")
		}
		seen[v] = true
	}
	empty := compactCatalog(ItemCatalog{AvailableLocales: []string{}, Warnings: []string{}})
	if empty.Items == nil || empty.Tags == nil || empty.Recipes == nil || empty.Strings == nil {
		t.Fatal("empty lists became null")
	}
	if _, err := json.Marshal(w); err != nil {
		t.Fatal(err)
	}
}
