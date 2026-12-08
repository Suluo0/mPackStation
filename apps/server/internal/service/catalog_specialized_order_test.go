package service

import (
	"reflect"
	"testing"

	"mpackstation/internal/catalogresolver"
	"mpackstation/internal/store"
)

func TestCatalogSpecializedResourcesRequireEvidenceForDestructiveOrder(t *testing.T) {
	rank := func(n int64) catalogresolver.SourceOrder {
		return catalogresolver.SourceOrder{Known: true, Scheme: "fixture-loader", Rank: n}
	}
	for _, reverse := range []bool{false, true} {
		resources := []catalogResource{
			{source: "low", path: "assets/demo/lang/en_us.json", payload: []byte(`{"item.demo.recipe":"Older","item.demo.equal":"Equal"}`), bound: catalogresolver.BoundContribution{Order: rank(1)}},
			{source: "high", path: "assets/demo/lang/en_us.json", payload: []byte(`{"item.demo.recipe":"Newer","item.demo.equal":"Equal"}`), bound: catalogresolver.BoundContribution{Order: rank(2)}},
			{source: "low", path: "data/demo/tags/item/test.json", payload: []byte(`{"values":["demo:removed","demo:original"]}`), bound: catalogresolver.BoundContribution{Order: rank(1)}},
			{source: "high", path: "data/demo/tags/item/test.json", payload: []byte(`{"replace":true,"values":["demo:removed","demo:kept"],"remove":["demo:removed"]}`), bound: catalogresolver.BoundContribution{Order: rank(2)}},
		}
		if reverse {
			resources[0], resources[1] = resources[1], resources[0]
			resources[2], resources[3] = resources[3], resources[2]
		}
		for _, known := range []bool{true, false} {
			b := newCatalogBuilder()
			for _, resource := range resources {
				if !known {
					resource.bound.Order = catalogresolver.SourceOrder{}
				}
				b.add(resource)
			}
			c := b.finish()
			names := b.names("item.demo.recipe")
			var tag store.CatalogTag
			for _, value := range c.Tags {
				if value.ID == "demo:test" {
					tag = value
				}
			}
			if len(tag.Definitions) != 2 || len(tag.Entries) != 5 {
				t.Fatalf("raw tag entries lost: %+v", tag)
			}
			if known {
				if len(names) != 1 || names[0].Name != "Newer" || !reflect.DeepEqual(tag.Members, []string{"demo:kept"}) || tag.Status != "resolved" {
					t.Fatalf("ordered language or tag: %+v %+v", names, tag)
				}
			} else if len(names) != 0 || len(tag.Members) != 0 || tag.Status != "partial" {
				t.Fatalf("unsupported precedence manufactured a winner: %+v %+v", names, tag)
			}
			if equal := b.names("item.demo.equal"); len(equal) != 1 || equal[0].Name != "Equal" {
				t.Fatalf("equal translations required order evidence: %+v", equal)
			}
		}
	}
}
