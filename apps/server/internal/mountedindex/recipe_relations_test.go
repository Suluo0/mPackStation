package mountedindex

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mpackstation/internal/workgate"
)

func writeRecipeRelationJar(t *testing.T, path string, entries [][2]string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	jar := zip.NewWriter(file)
	for _, entry := range entries {
		w, err := jar.Create(entry[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(entry[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := jar.Close(); err != nil {
		t.Fatal(err)
	}
}

func waitRecipeRelations(t *testing.T, ctx context.Context, w *Workspace, item, role string) SearchResult {
	t.Helper()
	for {
		result, err := w.SearchRecipeRelations(ctx, item, role, 100)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.PendingSources) == 0 {
			return result
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestRecipeRelationsIdleWarmReuseAndSourceInvalidation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	root := t.TempDir()
	alpha, beta := filepath.Join(root, "alpha.jar"), filepath.Join(root, "beta.jar")
	index := filepath.Join(root, "index", "main.midx")
	const outputPath = "data/ae2/recipe/network/parts/cable_anchor.json"
	const usePath = "data/other/recipes/assembly.json"
	const product = "ae2:cable_anchor"
	const body = `{"type":"ae2:quartz_cutting","ingredients":[{"tag":"ae2:knife"},{"tag":"ae2:metal_ingots"}],"result":{"id":"ae2:cable_anchor","count":4}}`
	writeRecipeRelationJar(t, alpha, [][2]string{{outputPath, body}})
	writeRecipeRelationJar(t, beta, [][2]string{
		{usePath, `{"type":"minecraft:crafting_shapeless","ingredients":[{"item":"ae2:cable_anchor"},{"item":"ae2:cable_anchor"}],"result":{"id":"other:assembly"},"conditions":[{}]}`},
		{"data/other/recipe/unsupported.json", `{"type":"unknown:custom","ingredients":[{"item":"ae2:cable_anchor"}],"result":"ae2:cable_anchor"}`},
		{"notes.json", body},
	})
	alphaBytes, err := os.ReadFile(alpha)
	if err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{Inputs: []Input{{ModID: "beta", File: beta}, {ModID: "alpha", File: alpha, SHA1: fmt.Sprintf("%x", sha1.Sum(alphaBytes))}}, SourceNamespaces: map[string]string{"alpha": "ae2"}, MinecraftLanguage: filepath.Join(root, "unused-invalid-language.json")}
	w, err := OpenLazy(manifest, index, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	gate := workgate.New(0)
	w.SetBackgroundContext(gate.Bind)
	release := gate.Begin()
	defer release()
	if err := w.MountCachedRecipeRelationSource(ctx, product); err != nil {
		t.Fatal(err)
	}
	if len(w.pool.entries) != 0 {
		t.Fatal("cold cache check opened an archive")
	}
	result, err := w.SearchRecipeRelations(ctx, product, "output", 30)
	if err != nil || result.Complete || len(result.PendingSources) != 2 || len(result.Hits) != 0 {
		t.Fatalf("cold result: %+v (%v)", result, err)
	}
	if _, err := os.Stat(index); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("foreground search touched the container: %v", err)
	}
	release()
	out := waitRecipeRelations(t, ctx, w, product, "output")
	if !out.Complete || out.Total != 1 || len(out.Hits) != 1 || out.Hits[0].Source != "alpha" || out.Hits[0].Path != outputPath {
		t.Fatalf("wrong output match: %+v", out)
	}
	oldRevision := out.SourceRevisions["alpha"]
	original, _, err := w.ReadOriginal(ctx, "alpha", outputPath, oldRevision)
	if err != nil || string(original) != body {
		t.Fatalf("pinned locator did not return original bytes: %s (%v)", original, err)
	}
	in := waitRecipeRelations(t, ctx, w, product, "input")
	if !in.Complete || in.Total != 1 || in.Hits[0].Source != "beta" || in.Hits[0].Path != usePath {
		t.Fatalf("wrong input match or duplicate postings: %+v", in)
	}
	tag := waitRecipeRelations(t, ctx, w, "#ae2:knife", "input")
	if tag.Total != 1 || tag.Hits[0].Source != "alpha" {
		t.Fatalf("missing explicit tag match: %+v", tag)
	}
	plain := waitRecipeRelations(t, ctx, w, "ae2:knife", "input")
	if plain.Total != 0 {
		t.Fatalf("tag matched an ordinary item: %+v", plain)
	}
	if stats := w.Stats(); stats.RecipeRelationsBuilt != 2 || stats.Built != 0 || stats.Segments != 2 {
		t.Fatalf("unexpected locator rebuilds: %+v", stats)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	warm, err := OpenLazy(manifest, index, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer warm.Close()
	warm.SetBackgroundContext(gate.Bind)
	warmBusy := gate.Begin()
	defer warmBusy()
	if err := warm.MountCachedRecipeRelationSource(ctx, product); err != nil {
		t.Fatal(err)
	}
	warmResult, err := warm.SearchRecipeRelations(ctx, product, "output", 30)
	if err != nil || warmResult.Total != 1 || warmResult.SourceRevisions["alpha"] != oldRevision || len(warmResult.PendingSources) != 1 {
		t.Fatalf("verified namespace hit was unavailable during foreground activity: %+v (%v)", warmResult, err)
	}
	warmBusy()
	if out = waitRecipeRelations(t, ctx, warm, product, "output"); !out.Complete || out.SourceRevisions["alpha"] != oldRevision {
		t.Fatalf("warm locator changed: %+v", out)
	}
	if stats := warm.Stats(); stats.RecipeRelationsBuilt != 0 || stats.RecipeRelationsReused != 2 || stats.Segments != 2 {
		t.Fatalf("warm reopen reinterpreted archived recipes: %+v", stats)
	}
	if err := warm.Close(); err != nil {
		t.Fatal(err)
	}
	writeRecipeRelationJar(t, alpha, [][2]string{{outputPath, `{"type":"minecraft:stonecutting","ingredient":"ae2:material","result":{"id":"ae2:new_anchor","count":2}}`}})
	alphaBytes, err = os.ReadFile(alpha)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Inputs[1].SHA1 = fmt.Sprintf("%x", sha1.Sum(alphaBytes))
	changed, err := OpenLazy(manifest, index, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer changed.Close()
	if err = changed.MountCachedRecipeRelationSource(ctx, product); err != nil || changed.Stats().RecipeRelationsReused != 0 {
		t.Fatalf("changed source admitted stale cached relation: %+v (%v)", changed.Stats(), err)
	}
	if out = waitRecipeRelations(t, ctx, changed, "ae2:new_anchor", "output"); !out.Complete || out.Total != 1 || out.SourceRevisions["alpha"] == oldRevision {
		t.Fatalf("source replacement failed: %+v", out)
	}
	if _, _, err := changed.ReadOriginal(ctx, "alpha", outputPath, oldRevision); !errors.Is(err, ErrArchiveChanged) {
		t.Fatalf("old source revision could open a replacement: %v", err)
	}
	if stats := changed.Stats(); stats.RecipeRelationsBuilt != 1 || stats.RecipeRelationsReused != 1 || stats.Segments != 3 {
		t.Fatalf("source invalidation rebuilt unrelated archives: %+v", stats)
	}

}

func TestRecipeRelationsFailedDuplicateSourceKeepsOtherOrigins(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	root := t.TempDir()
	good, ambiguous := filepath.Join(root, "good.jar"), filepath.Join(root, "ambiguous.jar")
	entry := [2]string{"data/demo/recipes/a.json", `{"type":"minecraft:stonecutting","ingredient":"demo:base","result":"demo:result"}`}
	writeRecipeRelationJar(t, good, [][2]string{entry})
	writeRecipeRelationJar(t, ambiguous, [][2]string{entry, entry})
	w, err := OpenLazy(Manifest{Inputs: []Input{{ModID: "good", File: good}, {ModID: "ambiguous", File: ambiguous}}}, filepath.Join(root, "main.midx"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	result := waitRecipeRelations(t, ctx, w, "demo:result", "output")
	if result.Complete || result.Total != 1 || result.Hits[0].Source != "good" || result.FailedSources["ambiguous"] == "" {
		t.Fatalf("ambiguity either hid valid results or falsely claimed coverage: %+v", result)
	}
}

func TestRecipeRelationTagExpansionAndChangedCursor(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	root := t.TempDir()
	alpha, beta := filepath.Join(root, "alpha.jar"), filepath.Join(root, "beta.jar")
	writeRecipeRelationJar(t, alpha, [][2]string{
		{"data/c/tags/item/ingots/osmium.json", `{"values":["mekanism:ingot_osmium"]}`},
		{"data/demo/recipe/direct.json", `{"type":"minecraft:stonecutting","ingredient":"mekanism:ingot_osmium","result":"demo:plate"}`},
	})
	writeRecipeRelationJar(t, beta, [][2]string{
		{"data/mekanism/recipe/steel_casing.json", `{"type":"minecraft:crafting_shapeless","ingredients":[{"tag":"c:ingots/osmium"}],"result":"mekanism:steel_casing"}`},
		{"data/mekanism/recipe/steel_casing_alt.json", `{"type":"minecraft:crafting_shapeless","ingredients":[{"tag":"c:ingots/osmium"},{"item":"mekanism:ingot_osmium"}],"result":"mekanism:steel_casing"}`},
	})
	w, err := OpenLazy(Manifest{Inputs: []Input{{ModID: "beta", File: beta}, {ModID: "alpha", File: alpha}}}, filepath.Join(root, "main.midx"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	const id = "mekanism:ingot_osmium"
	result := waitRecipeRelations(t, ctx, w, id, "input")
	if !result.Complete || result.Total != 3 || result.Hits[0].Source != "alpha" || result.Hits[1].ID != "mekanism:steel_casing" {
		t.Fatalf("static cross-source tag contributions were not merged or deduplicated: %+v", result)
	}
	explicit := waitRecipeRelations(t, ctx, w, "#c:ingots/osmium", "input")
	if explicit.Total != 2 || explicit.Hits[0].Source != "beta" {
		t.Fatalf("explicit tag query was confused with material expansion: %+v", explicit)
	}
	first, err := w.SearchRecipeRelationsPage(ctx, id, "input", 1, "")
	if err != nil || first.NextCursor == "" || first.Total != 3 {
		t.Fatalf("missing cursor for settled result: %+v, %v", first, err)
	}
	second, err := w.SearchRecipeRelationsPage(ctx, id, "input", 1, first.NextCursor)
	if err != nil || second.NextCursor == "" || second.Total != 3 || len(second.Hits) != 1 || second.Hits[0].ID != "mekanism:steel_casing" {
		t.Fatalf("wrong continuation across sources: %+v, %v", second, err)
	}
	// Replacing only the tag source changes the result set even though the
	// linked recipe and the target cursor source were otherwise unchanged.
	writeRecipeRelationJar(t, alpha, [][2]string{{"data/c/tags/item/ingots/osmium.json", `{"values":["other:alternative_material"]}`}})
	if _, err := w.SearchRecipeRelationsPage(ctx, id, "input", 1, second.NextCursor); !errors.Is(err, ErrArchiveChanged) {
		t.Fatalf("old cursor accepted a different tag source: %v", err)
	}
	updated := waitRecipeRelations(t, ctx, w, id, "input")
	if !updated.Complete || updated.Total != 1 || updated.Hits[0].ID != "mekanism:steel_casing_alt" {
		t.Fatalf("old tag membership survived source replacement: %+v", updated)
	}
}

func TestRecipeRelationsMalformedPersistedPostingsFailOnlyTheirSource(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	root := t.TempDir()
	valid, damaged := filepath.Join(root, "good.jar"), filepath.Join(root, "bad.jar")
	indexPath := filepath.Join(root, "main.midx")
	const path = "data/demo/recipe/native.json"
	const recipe = `{"type":"minecraft:stonecutting","ingredient":"demo:base","result":"demo:product"}`
	writeRecipeRelationJar(t, valid, [][2]string{{path, recipe}})
	writeRecipeRelationJar(t, damaged, [][2]string{{path, recipe}, {"license", "not a recipe"}})
	damagedBytes, err := os.ReadFile(damaged)
	if err != nil {
		t.Fatal(err)
	}
	sha256Hex, sha1Hex := fmt.Sprintf("%x", sha256.Sum256(damagedBytes)), fmt.Sprintf("%x", sha1.Sum(damagedBytes))
	container, err := openContainer(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	segment := &Index{
		Version: recipeRelationsVersion, SHA256: sha256Hex, RecipeArchiveSHA1: sha1Hex,
		Documents:       []Document{{ID: "demo:native", Path: path}},
		RecipeRelations: map[string][]uint32{recipeRelationKey("output", "demo:product"): {1}},
	}
	if _, _, err = container.Append(recipeRelationsVersion+"/"+sha256Hex, segment); err != nil {
		t.Fatal(err)
	}
	if err = container.Close(); err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{Inputs: []Input{{ModID: "good", File: valid}, {ModID: "demo", File: damaged, SHA1: sha1Hex}}}
	w, err := OpenLazy(manifest, indexPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err = w.MountCachedRecipeRelationSource(ctx, "demo:product"); err != nil || w.Stats().RecipeRelationsReused != 0 {
		t.Fatalf("malformed postings mounted in the warm path: %+v %v", w.Stats(), err)
	}
	result := waitRecipeRelations(t, ctx, w, "demo:product", "output")
	if result.Complete || result.Total != 1 || result.Hits[0].Source != "good" || result.FailedSources["demo"] == "" {
		t.Fatalf("malformed postings blocked valid origins or presented as healthy: %+v", result)
	}
}

func TestRecipeRelationsRetryWhenMissingSelectedFileArrives(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	root := t.TempDir()
	valid, missing := filepath.Join(root, "good.jar"), filepath.Join(root, "missing.jar")
	entry := [2]string{"data/demo/recipe/native.json", `{"type":"minecraft:stonecutting","ingredient":"demo:base","result":"demo:product"}`}
	writeRecipeRelationJar(t, valid, [][2]string{entry})
	w, err := OpenLazy(Manifest{Inputs: []Input{{ModID: "good", File: valid}, {ModID: "missing", File: missing}}}, filepath.Join(root, "main.midx"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	got := waitRecipeRelations(t, ctx, w, "demo:product", "output")
	if got.Complete || got.Total != 1 || got.FailedSources["missing"] == "" {
		t.Fatalf("initial coverage was not partial: %+v", got)
	}
	writeRecipeRelationJar(t, missing, [][2]string{entry, {"license", "another source"}})
	got = waitRecipeRelations(t, ctx, w, "demo:product", "output")
	if !got.Complete || got.Total != 2 || len(got.FailedSources) != 0 || w.Stats().RecipeRelationsBuilt != 2 {
		t.Fatalf("arrival did not recover only the failed source: %+v stats=%+v", got, w.Stats())
	}
}
