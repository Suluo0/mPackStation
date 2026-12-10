package mountedindex

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"mpackstation/internal/workgate"

	"mpackstation/internal/catalogrecipe"
)

func TestStaticRecipeTagValues(t *testing.T) {
	got, ok := staticRecipeTagValues([]byte(`{"replace":false,"values":["demo:metal","iron_ingot","#ingots/iron",{"id":"demo:required","required":true},{"id":"demo:optional","required":false},{"id":"#demo:nested","required":false}]}`))
	want := []string{"demo:metal", "minecraft:iron_ingot", "#minecraft:ingots/iron", "demo:required", "#demo:nested"}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("additive values: %v, %v", got, ok)
	}
	for _, body := range []string{
		`{"replace":true,"values":["demo:metal"]}`,
		`{"replace":true,"replace":false,"values":["demo:metal"]}`,
		`{"remove":["demo:metal"],"values":[]}`,
		`{"conditions":[{}],"values":["demo:metal"]}`,
		`{"fabric:load_conditions":[{}],"values":["demo:metal"]}`,
		`{"values":[{"id":"demo:metal","condition":{}}]}`,
		`{"values":[{"id":"demo:metal","id":"demo:other"}]}`,
		`{"values":[{"id":"demo:metal","required":null}]}`,
		`{"values":["unmatched id"]}`,
		`{"values":null}`,
		`{"values":["demo:metal"]} {}`,
	} {
		if values, ok := staticRecipeTagValues([]byte(body)); ok {
			t.Errorf("uncertain tag accepted: %s => %v", body, values)
		}
	}
}

func TestRecipeRelationTagTraversalBudgetAndContext(t *testing.T) {
	tags := recipeRelationTagIndex{Parents: map[string][]string{}}
	for i := 0; i <= recipeTagQueryTags; i++ {
		tags.Parents["demo:metal"] = append(tags.Parents["demo:metal"], fmt.Sprintf("#demo:tag_%d", i))
	}
	if got, err := recipeRelationTagsContaining(context.Background(), []recipeRelationTagIndex{tags}, "demo:metal"); got != nil || !errors.Is(err, catalogrecipe.ErrBudget) {
		t.Fatalf("oversized traversal: %v (%v)", got, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := recipeRelationTagsContaining(ctx, []recipeRelationTagIndex{tags}, "demo:metal"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled traversal: %v", err)
	}
}

func TestRecipeRelationTagLookupIgnoresUnrelatedAdjacency(t *testing.T) {
	// Every source stays within its segment budget. Walking the whole pack's
	// adjacency would exhaust the foreground lookup budget.
	unrelated := make([]string, 60000)
	for i := range unrelated {
		unrelated[i] = "#demo:unrelated_" + strconv.Itoa(i)
	}
	sources := make([]recipeRelationTagIndex, recipeTagQuerySteps/len(unrelated)+1)
	for i := range sources {
		sources[i].Parents = map[string][]string{"demo:other": unrelated}
	}
	sources[0].Parents["demo:metal"] = []string{"#demo:inner"}
	sources[len(sources)-1].Parents["#demo:inner"] = []string{"#demo:outer"}
	got, err := recipeRelationTagsContaining(context.Background(), sources, "demo:metal")
	if want := []string{"#demo:inner", "#demo:outer"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("sparse lookup did unrelated work: %v (%v)", got, err)
	}
}

func TestArchiveRecipeTagRelationsAcrossSourcesReopenAndRebind(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha.jar")
	beta := filepath.Join(root, "beta.jar")
	container := filepath.Join(root, "index", "main.midx")
	const item = "demo:metal"
	const use = "data/demo/recipe/a_use.json"
	const both = "data/demo/recipes/b_both.json"
	const direct = "data/demo/recipe/c_direct.json"
	const unsafe = "data/demo/recipe/d_unsafe.json"
	const output = "data/demo/recipe/e_output.json"
	recipes := [][2]string{
		{use, `{"type":"minecraft:crafting_shapeless","ingredients":[{"tag":"c:outer"}],"result":{"id":"demo:used"}}`},
		{both, `{"type":"minecraft:crafting_shapeless","ingredients":[{"item":"demo:metal"},{"tag":"c:outer"},{"tag":"c:inner"}],"result":{"id":"demo:combined"}}`},
		{direct, `{"type":"minecraft:crafting_shapeless","ingredients":[{"item":"demo:metal"}],"result":{"id":"demo:direct"}}`},
		{unsafe, `{"type":"minecraft:crafting_shapeless","ingredients":[{"tag":"c:blocked"},{"tag":"c:removed"},{"tag":"c:conditional"},{"tag":"c:unsupported"},{"tag":"c:cycle_a"}],"result":{"id":"demo:unsafe"}}`},
		{output, `{"type":"minecraft:crafting_shapeless","ingredients":[{"item":"demo:other"}],"result":{"id":"demo:metal"}}`},
		{"data/c/tags/item/inner.json", `{"values":["#c:leaf"]}`},
		{"data/c/tags/item/outer.json", `{"values":["#c:inner"]}`},
		{"data/c/tags/item/blocked.json", `{"values":["demo:metal"]}`},
		{"data/c/tags/item/removed.json", `{"values":["demo:metal"]}`},
		{"data/c/tags/item/conditional.json", `{"values":["demo:metal"]}`},
		{"data/c/tags/item/unsupported.json", `{"values":["demo:metal"]}`},
		{"data/c/tags/item/cycle_a.json", `{"values":["#c:cycle_b"]}`},
	}
	labels := [][2]string{
		{"data/c/tags/items/leaf.json", `{"values":["demo:metal","demo:metal"]}`},
		{"data/c/tags/items/blocked.json", `{"replace":true,"values":["demo:other"]}`},
		{"data/c/tags/items/removed.json", `{"remove":["demo:metal"],"values":[]}`},
		{"data/c/tags/items/conditional.json", `{"neoforge:conditions":[{}],"values":["demo:other"]}`},
		{"data/c/tags/items/unsupported.json", `{"values":{"nested":["demo:metal"]}}`},
		{"data/c/tags/items/cycle_b.json", `{"values":["#c:cycle_a"]}`},
		{"data/c/tags/blocks/leaf.json", `{"values":["demo:non_item"]}`},
	}
	writeRecipeRelationJar(t, alpha, recipes)
	writeRecipeRelationJar(t, beta, labels)
	recipeBytes, err := os.ReadFile(alpha)
	if err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{
		Inputs:           []Input{{ModID: "recipes", File: alpha, SHA1: fmt.Sprintf("%x", sha1.Sum(recipeBytes))}, {ModID: "tags", File: beta}},
		SourceNamespaces: map[string]string{"recipes": "demo"},
	}
	w, err := OpenLazy(manifest, container, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	in := waitRecipeRelations(t, ctx, w, item, "input")
	if !in.Complete || in.Total != 3 || len(in.Hits) != 3 || in.Hits[0].Path != use || in.Hits[1].Path != direct || in.Hits[2].Path != both {
		t.Fatalf("wrong cross-source candidates, count or path order: %+v", in)
	}
	for _, hit := range in.Hits {
		if hit.Source != "recipes" || in.SourceRevisions[hit.Source] == "" {
			t.Fatalf("wrong provenance: %+v", in)
		}
	}
	limited, err := w.SearchRecipeRelations(ctx, item, "input", 1)
	if err != nil || limited.Total != 3 || len(limited.Hits) != 1 || limited.Hits[0].Path != use || limited.NextCursor == "" {
		t.Fatalf("unexpected limited result: %+v (%v)", limited, err)
	}
	next, err := w.SearchRecipeRelationsPage(ctx, item, "input", 2, limited.NextCursor)
	if err != nil || next.Total != 3 || !reflect.DeepEqual(next.Hits, in.Hits[1:]) || next.NextCursor != "" {
		t.Fatalf("cursor skipped or repeated a direct/tag match: %+v (%v)", next, err)
	}
	tags := waitRecipeRelations(t, ctx, w, "#c:blocked", "input")
	if tags.Total != 1 || tags.Hits[0].Path != unsafe {
		t.Fatalf("uncertain membership obscured the declared tag reference: %+v", tags)
	}
	out := waitRecipeRelations(t, ctx, w, item, "output")
	if out.Total != 1 || out.Hits[0].Path != output {
		t.Fatalf("tag traversal changed output lookup: %+v", out)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	warm, err := OpenLazy(manifest, container, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer warm.Close()
	gate := workgate.New(0)
	warm.SetBackgroundContext(gate.Bind)
	release := gate.Begin()
	defer release()
	if err := warm.MountCachedRecipeRelationSource(ctx, item); err != nil {
		t.Fatal(err)
	}
	early, err := warm.SearchRecipeRelations(ctx, item, "input", 3)
	if err != nil || early.Complete || early.Total != 2 || !reflect.DeepEqual(early.Hits, in.Hits[1:]) || early.NextCursor != "" {
		t.Fatalf("partial coverage should serve direct references only: %+v (%v)", early, err)
	}
	release()
	persisted := waitRecipeRelations(t, ctx, warm, item, "input")
	if !reflect.DeepEqual(persisted.Hits, in.Hits) || warm.Stats().RecipeRelationsReused != 2 {
		t.Fatalf("warm tag graph changed: %+v, %+v", persisted, warm.Stats())
	}
	writeRecipeRelationJar(t, beta, append([][2]string{{labels[0][0], `{"values":["demo:changed"]}`}}, labels[1:]...))
	if err := warm.Refresh("tags"); err != nil {
		t.Fatal(err)
	}
	updated := waitRecipeRelations(t, ctx, warm, item, "input")
	if !updated.Complete || updated.Total != 2 || updated.SourceRevisions["tags"] == persisted.SourceRevisions["tags"] {
		t.Fatalf("replacement left a stale tag-derived hit: %+v", updated)
	}
	if _, err := warm.SearchRecipeRelationsPage(ctx, item, "input", 1, limited.NextCursor); !errors.Is(err, ErrArchiveChanged) {
		t.Fatalf("old cursor survived tag source rebind: %v", err)
	}
}
