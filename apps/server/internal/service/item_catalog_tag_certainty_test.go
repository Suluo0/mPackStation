package service

import (
	"slices"
	"testing"

	"mpackstation/internal/store"
)

func TestCatalogUnknownTagOrderKeepsCandidatesAndRawOperations(t *testing.T) {
	tagPath := func(id string) string { return "data/demo/tags/item/" + id + ".json" }
	resources := []catalogResource{
		{source: "first", path: tagPath("mixed"), payload: []byte(`{"values":["demo:old","demo:removed"]}`)},
		{source: "second", path: tagPath("mixed"), payload: []byte(`{"replace":true,"values":["demo:new"],"remove":["demo:removed"]}`)},
		{source: "first", path: tagPath("parent"), payload: []byte(`{"values":["#demo:mixed"]}`)},
		{source: "first", path: tagPath("conditional"), payload: []byte(`{"values":["demo:conditional_item"],"neoforge:conditions":[{"type":"neoforge:mod_loaded","modid":"optional"}]}`)},
		{source: "first", path: tagPath("certain"), payload: []byte(`{"values":["demo:kept","demo:removed"],"remove":["demo:removed"]}`)},
	}
	for _, reverse := range []bool{false, true} {
		if reverse {
			slices.Reverse(resources)
		}
		builder := newCatalogBuilder()
		for _, resource := range resources {
			builder.add(resource)
		}
		catalog := builder.finish()
		tags := make(map[string]store.CatalogTag)
		for _, tag := range catalog.Tags {
			tags[tag.ID] = tag
		}
		for _, id := range []string{"demo:mixed", "demo:parent"} {
			tag := tags[id]
			if tag.Status != "partial" || tag.MemberCertainty != "possible" || !slices.Equal(tag.Members, []string{"demo:new", "demo:old", "demo:removed"}) {
				t.Fatalf("tag %s reverse=%v: %+v", id, reverse, tag)
			}
		}
		mixed := tags["demo:mixed"]
		if len(mixed.Definitions) != 2 || len(mixed.Entries) != 4 || !slices.ContainsFunc(mixed.Entries, func(entry store.CatalogTagEntry) bool {
			return entry.Operation == "remove" && entry.TargetID == "demo:removed"
		}) {
			t.Fatalf("raw tag operations lost: %+v", mixed)
		}
		conditional := tags["demo:conditional"]
		if conditional.MemberCertainty != "possible" || len(conditional.Entries) != 1 || !slices.Equal(conditional.Members, []string{"demo:conditional_item"}) {
			t.Fatalf("conditional contribution lost: %+v", conditional)
		}
		certain := tags["demo:certain"]
		if certain.Status != "resolved" || !slices.Equal(certain.Members, []string{"demo:kept"}) {
			t.Fatalf("single-source removal failed: %+v", certain)
		}
		for _, item := range catalog.Items {
			if slices.Contains(item.Tags, "demo:mixed") || slices.Contains(item.Tags, "demo:parent") || slices.Contains(item.Tags, "demo:conditional") {
				t.Fatalf("possible membership exposed as confirmed: %+v", item)
			}
		}
	}
}
