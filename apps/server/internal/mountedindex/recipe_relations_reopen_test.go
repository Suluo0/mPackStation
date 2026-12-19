package mountedindex

import (
	"context"
	"crypto/sha1"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mpackstation/internal/workgate"
)

func TestReopenRelationsRetainsOnlyUnchangedSelections(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	dir := t.TempDir()
	index := filepath.Join(dir, "main.midx")
	const item = "demo:old"
	manifest := Manifest{SourceSelections: map[string]string{"selection": "before"}, SourceNamespaces: map[string]string{"namespace": "before"}}
	for _, id := range []string{"keep", "changed", "selection", "namespace", "moved", "removed", "hash"} {
		name := filepath.Join(dir, id+".jar")
		writeRecipeRelationJar(t, name, [][2]string{{"data/demo/recipe/" + id + ".json", `{"type":"minecraft:crafting_shapeless","ingredients":[{"item":"demo:base"}],"result":{"id":"demo:old"}}`}})
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		manifest.Inputs = append(manifest.Inputs, Input{ModID: id, File: name, SHA1: fmt.Sprintf("%x", sha1.Sum(b))})
	}
	old, err := OpenLazy(manifest, index, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	initial := waitRecipeRelations(t, ctx, old, item, "output")
	if !initial.Complete || initial.Total != 7 {
		t.Fatal("expected all recipes", initial)
	}
	// Release the test reader handles before the simulated external rename on Windows.
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	// A new file at the same path must be reverified, even with identical bytes.
	replace := manifest.Inputs[1].File
	oldInfo, err := os.Stat(replace)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(replace)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(replace, replace+".prior"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(replace, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(replace, oldInfo.ModTime(), oldInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	manifest.SourceSelections = map[string]string{"selection": "after"}
	manifest.SourceNamespaces = map[string]string{"namespace": "after"}
	manifest.Inputs[4].File = replace + ".prior"
	manifest.Inputs = append(manifest.Inputs[:5], manifest.Inputs[6])
	manifest.Inputs[5].SHA1 = manifest.Inputs[0].SHA1
	newer, err := ReopenLazy(old, manifest, index, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer newer.Close()
	gate := workgate.New(0)
	newer.SetBackgroundContext(gate.Bind)
	release := gate.Begin()
	defer release()
	now, err := newer.SearchRecipeRelations(ctx, item, "output", 100)
	if err != nil || now.Complete || len(now.PendingSources) != 5 || len(now.ReadySources) != 1 || now.ReadySources[0] != "keep" || now.Total != 1 || len(now.Hits) != 1 || now.Hits[0].Source != "keep" || newer.Stats().RecipeRelationsReused != 1 {
		t.Fatalf("unexpected inherited results: %+v %v", now, err)
	}
	if old.ctx.Err() == nil || old.store.file != nil {
		t.Fatal("old readers or writer survived")
	}
}
