package service

import (
	"slices"
	"testing"

	"mpackstation/internal/store"
)

func TestKubeJSItemTagOverridesModAdditions(t *testing.T) {
	const tag = "c:ingots/osmium"
	const path = "data/c/tags/item/ingots/osmium.json"
	snapshot := store.CatalogHostSnapshot{
		Pack: store.PackRecord{MCVersion: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.247"},
		Sources: []store.CatalogSourceManifest{
			{Kind: "document", SourceID: "project", ProjectPath: "kubejs/" + path, EnabledResult: "unknown", ConditionResult: "unknown"},
			{Kind: "mod", SourceID: "mekanism", EnabledResult: "true", ConditionResult: "true"},
			{Kind: "mod", SourceID: "nuclearcraft", EnabledResult: "true", ConditionResult: "true"},
			{Kind: "mod", SourceID: "lodestone", EnabledResult: "true", ConditionResult: "true"},
			{Kind: "mod", SourceID: "kubejs", KubeJS2101: true, EnabledResult: "true", ConditionResult: "true"},
		},
	}
	input := catalogInputSet(snapshot)
	// The raw pack has two non-empty additions and an empty definition.
	// Check both directions and the project-file removal without launching Java.
	for _, reverse := range []bool{false, true} {
		contributions := []store.CatalogContributionRecord{}
		for i, payload := range []string{
			`{"replace":true,"values":["minecraft:diamond"]}`,
			`{"values":["mekanism:ingot_osmium"]}`,
			`{"values":["nuclearcraft:osmium_ingot"]}`,
			`{"values":[]}`,
		} {
			src := input.Sources[i]
			logical := path
			if i == 0 {
				logical = "kubejs/" + path
			}
			contributions = append(contributions, store.CatalogContributionRecord{SourceID: src.SourceID,
				Kind: "tag", Registry: "item", ResourceKey: tag, Path: logical, Payload: []byte(payload),
				Enabled: src.EnabledResult, Condition: src.ConditionResult, OrderEvidence: src.OrderEvidence})
		}
		if reverse {
			slices.Reverse(contributions)
		}
		for _, override := range []bool{true, false} {
			rows := slices.Clone(contributions)
			want := []string{"minecraft:diamond"}
			if !override {
				rows = slices.DeleteFunc(rows, func(r store.CatalogContributionRecord) bool { return r.SourceID == "project" })
				want = []string{"mekanism:ingot_osmium", "nuclearcraft:osmium_ingot"}
			}
			selected, unresolved := selectOverlayContributions(rows)
			if len(unresolved) != 0 || len(selected) != len(rows) {
				t.Fatalf("selected %d of %d sources, unresolved %v", len(selected), len(rows), unresolved)
			}
			builder := newCatalogBuilder()
			for _, record := range selected {
				builder.add(catalogContribution(record))
			}
			c := builder.finish()
			if len(c.Tags) != 1 || c.Tags[0].MemberCertainty == "possible" ||
				!slices.Equal(c.Tags[0].Members, want) || len(c.Tags[0].Definitions) != len(rows) {
				t.Fatalf("override=%t reverse=%t: wrong membership or lost provenance: %+v", override, reverse, c.Tags)
			}
			last := c.Tags[0].Definitions[len(rows)-1]
			if last.Replace != override || (override && last.Path != "kubejs/"+path) {
				t.Fatalf("override=%t reverse=%t: unexpected final operation %+v", override, reverse, last)
			}
		}
	}
	for _, change := range []func(*store.CatalogHostSnapshot){
		func(s *store.CatalogHostSnapshot) { s.Pack.Loader = "fabric" },
		func(s *store.CatalogHostSnapshot) { s.Sources[4].EnabledResult = "false" },
		func(s *store.CatalogHostSnapshot) { s.Sources[0].EnabledResult = "false" },
		func(s *store.CatalogHostSnapshot) { s.Sources[0].ConditionResult = "false" },
		func(s *store.CatalogHostSnapshot) { s.Sources[0].ProjectPath = path },
		func(s *store.CatalogHostSnapshot) {
			s.Sources[0].ProjectPath = "kubejs/data/c/tags/items/ingots/osmium.json"
		},
	} {
		test := snapshot
		test.Sources = slices.Clone(snapshot.Sources)
		change(&test)
		if catalogSourceOrder(catalogInputSet(test).Sources[0].OrderEvidence).Known {
			t.Fatalf("inferred order without evidence: %+v", test)
		}
	}
}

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
