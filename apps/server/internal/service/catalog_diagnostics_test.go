package service

import (
	"slices"
	"strings"
	"testing"

	"mpackstation/internal/store"
)

func TestCatalogLegacyWarningsBoundedWithoutChangingStoredEvidence(t *testing.T) {
	raw := "部分普通资源存在无法证明的来源覆盖顺序，已保留为未决资源：" +
		strings.Repeat("tag\x00item\x00data/demo/tags/item/iron.json\x00\x00, ", 4000)
	warnings := []string{"普通警告", raw, "图标大小超限"}
	view := catalogView(store.Catalog{Warnings: warnings}, "zh_cn")
	if len(view.Warnings) != 3 || view.Warnings[0] != warnings[0] || view.Warnings[2] != warnings[2] ||
		len(view.Warnings[1]) > 256 || !strings.Contains(view.Warnings[1], "部分资源") || strings.ContainsRune(view.Warnings[1], 0) {
		t.Fatalf("legacy warning summary was not bounded: %d bytes", len(strings.Join(view.Warnings, "")))
	}
	if warnings[1] != raw {
		t.Fatal("read changed the historical warning")
	}
}

func TestCatalogTagDiagnosticsIndependentOfSourceOrder(t *testing.T) {
	sources := []catalogResource{
		{source: "one", path: "data/demo/tags/item/armor.json", payload: []byte(`{"values":["#demo:upper"]}`)},
		{source: "two", path: "data/demo/tags/item/armor.json", payload: []byte(`{"values":["#demo:boots"]}`)},
	}
	var previous []string
	for i := 0; i < 2; i++ {
		builder := newCatalogBuilder()
		for _, s := range sources {
			builder.add(s)
		}
		catalog := builder.finish()
		idx := slices.IndexFunc(catalog.Tags, func(tag store.CatalogTag) bool { return tag.ID == "demo:armor" })
		if idx < 0 {
			t.Fatal("missing tag")
		}
		tag := catalog.Tags[idx]
		if tag.Status != "partial" || len(tag.Diagnostics) != 2 || len(tag.Definitions) != 2 || tag.Definitions[0].Source != sources[0].source {
			t.Fatalf("lost tag details or changed source order: %+v", tag)
		}
		if i > 0 && !slices.Equal(tag.Diagnostics, previous) {
			t.Fatalf("diagnostic order drifted: %v vs %v", tag.Diagnostics, previous)
		}
		previous = tag.Diagnostics
		slices.Reverse(sources)
	}
}
