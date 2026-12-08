package store

import (
	"context"
	"encoding/json"
	"testing"
)

func publishProjectRecipeFixture(t *testing.T, f *projectJournalFixture, catalog Catalog, request string) {
	t.Helper()
	ctx := context.Background()
	config, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.db.QueryRow(`SELECT source_revision FROM pack_catalog_state WHERE pack_id='journal-pack'`).Scan(&catalog.Revision); err != nil {
		t.Fatal(err)
	}
	catalog.BuiltAt = 1234
	if err = f.repo.PublishCatalogGeneration(ctx, "journal-pack", config, catalog, "test-project", request); err != nil {
		t.Fatal(err)
	}
}

func TestProjectRecipePublishesNewKeyOnlyAfterSourceEnabled(t *testing.T) {
	f, sink, file, resources := newProjectParseFixture(t)
	ctx := context.Background()
	if err := sink.PublishFile(ctx, "instance", file, "publication-v1", resources); err != nil {
		t.Fatal(err)
	}
	publishProjectRecipeFixture(t, f, Catalog{}, "disabled")
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM catalog_query_entries q JOIN packs p ON p.id=q.pack_id AND p.current_generation_id=q.generation_id WHERE q.pack_id='journal-pack' AND q.resource_id='demo:a'`).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	if _, err := f.db.Exec(`UPDATE pack_content_sources SET descriptor=json_set(descriptor,'$.resource_enabled',1) WHERE pack_id='journal-pack'`); err != nil {
		t.Fatal(err)
	}
	publishProjectRecipeFixture(t, f, Catalog{}, "enabled")
	assertProjectRecipeProjection(t, f, "minecraft:crafting_shapeless", 2, "minecraft:bamboo", "minecraft:stick")
}

func TestProjectRecipeOverrideReplacesLegacyEdgesAndRetainsNativeBody(t *testing.T) {
	f, sink, file, resources := newProjectParseFixture(t)
	ctx := context.Background()
	if err := sink.PublishFile(ctx, "instance", file, "publication-v1", resources); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE pack_content_sources SET descriptor=json_set(descriptor,'$.resource_enabled',1) WHERE pack_id='journal-pack'`); err != nil {
		t.Fatal(err)
	}
	legacy := Catalog{Recipes: []CatalogRecipe{{ID: "demo:a", Type: "minecraft:smelting", Status: "parsed", Payload: json.RawMessage(`{"type":"minecraft:smelting","ingredient":"demo:old","result":"demo:old_output"}`), Refs: []CatalogRecipeRef{{Role: "input", Kind: "item", ID: "demo:old"}, {Role: "output", Kind: "item", ID: "demo:old_output"}}}}}
	publishProjectRecipeFixture(t, f, legacy, "overridden")
	assertProjectRecipeProjection(t, f, "minecraft:crafting_shapeless", 2, "minecraft:bamboo", "minecraft:stick")
	// A later opaque machine definition must not retain the old confirmed edges.
	_, p := f.files(t)
	body := []byte(`{"type":"demo:machine","ingredients":["demo:new"],"result":"demo:new_output"}`)
	updated, err := p.Save(ctx, "opaque-save", file.Path, file.Revision, body)
	if err != nil {
		t.Fatal(err)
	}
	resources[0].File = updated
	resources[0].Definition = body
	// A new parse task captures the configuration after the save; the original
	// fixture's lease snapshot must not be reused across a configuration change.
	sink.lease.ConfigRevision, err = f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	if err = sink.PublishFile(ctx, "instance", updated, "publication-v2", resources); err != nil {
		t.Fatal(err)
	}
	publishProjectRecipeFixture(t, f, legacy, "opaque")
	var confirmed int
	if err = f.db.QueryRow(`SELECT count(*) FROM catalog_query_recipe_refs q JOIN packs p ON p.id=q.pack_id AND p.current_generation_id=q.generation_id WHERE q.pack_id='journal-pack' AND q.role IN ('input','output')`).Scan(&confirmed); err != nil || confirmed != 0 {
		t.Fatal(confirmed, err)
	}
	var status string
	if err = f.db.QueryRow(`SELECT json_extract(q.presentation,'$.parseStatus') FROM catalog_recipe_presentations q JOIN packs p ON p.id=q.pack_id AND p.current_generation_id=q.generation_id WHERE q.pack_id='journal-pack'`).Scan(&status); err != nil || status != "unsupported" {
		t.Fatal(status, err)
	}
}

func assertProjectRecipeProjection(t *testing.T, f *projectJournalFixture, recipeType string, edges int, input, output string) {
	t.Helper()
	var foundType, body string
	if err := f.db.QueryRow(`SELECT q.resource_type,d.raw_text FROM catalog_query_entries q JOIN packs p ON p.id=q.pack_id AND p.current_generation_id=q.generation_id JOIN catalog_entries e ON e.pack_id=q.pack_id AND e.generation_id=q.generation_id AND e.key_id=q.key_id JOIN content_definitions d ON d.pack_id=q.pack_id AND d.id=e.winner_definition_id WHERE q.pack_id='journal-pack' AND q.resource_id='demo:a'`).Scan(&foundType, &body); err != nil || foundType != recipeType {
		t.Fatal(foundType, err)
	}
	var count int
	var foundInput, foundOutput string
	if err := f.db.QueryRow(`SELECT count(*),max(CASE WHEN role='input' THEN target_id END),max(CASE WHEN role='output' THEN target_id END) FROM catalog_query_recipe_refs q JOIN packs p ON p.id=q.pack_id AND p.current_generation_id=q.generation_id WHERE q.pack_id='journal-pack' AND role IN ('input','output')`).Scan(&count, &foundInput, &foundOutput); err != nil || count != edges || foundInput != input || foundOutput != output {
		t.Fatal(count, foundInput, foundOutput, err)
	}
	var root map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &root) != nil {
		t.Fatal(body)
	}
	var nativeType string
	_ = json.Unmarshal(root["type"], &nativeType)
	if nativeType != foundType {
		t.Fatal("body and presentation disagree", nativeType, foundType)
	}
}
