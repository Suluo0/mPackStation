package service

import (
	"bytes"
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"mpackstation/internal/catalogresolver"
	"mpackstation/internal/store"
)

func TestCatalogReusesExactLegacyModParseUntilAuxiliaryModelsAreIndexed(t *testing.T) {
	ctx := t.Context()
	db, app, packID, _ := newP7Fixture(t)
	defer db.Close()
	mustExec(t, db, `UPDATE packs SET mc_version='1.21.1' WHERE id=?`, packID)
	writeCatalogFixture(t, app.dataDir)

	instance := t.TempDir()
	if err := os.Mkdir(filepath.Join(instance, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := app.repo.SetPackInstanceDir(ctx, packID, instance); err != nil {
		t.Fatal(err)
	}
	const modPath = "mods/demo.jar"
	jar := libraryTestJar(t, map[string][]byte{
		"fabric.mod.json":                      []byte(`{"id":"demo","name":"Fixture","version":"1"}`),
		"assets/demo/models/item/anchor.json":  []byte(`{"parent":"demo:part/anchor"}`),
		"assets/demo/models/part/anchor.json":  []byte(`{"parent":"minecraft:block/cube_all","textures":{"all":"demo:part/anchor"}}`),
		"assets/demo/textures/part/anchor.png": pngBytes(t, color.NRGBA{255, 128, 0, 255}),
		"assets/demo/lang/en_us.json":          []byte(`{"item.demo.anchor":"Anchor"}`),
	})
	fullName := filepath.Join(instance, filepath.FromSlash(modPath))
	if err := os.WriteFile(fullName, jar, 0o600); err != nil {
		t.Fatal(err)
	}
	sha1, sha256, sha512 := measuredArchive(jar)
	if err := app.repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: sha1, SHA256: sha256, SizeBytes: int64(len(jar)), FilePath: fullName}); err != nil {
		t.Fatal(err)
	}
	mod := store.PackModRecord{ID: "pack-demo", PackID: packID, DisplayName: "Demo", Source: "local", ModID: "demo", SHA1: sha1, Status: "installed", FileName: "demo.jar"}
	if err := app.repo.AddPackMod(ctx, &mod); err != nil {
		t.Fatal(err)
	}
	selection := verifiedPackSelection(mod, "1", sha256, sha512, modPath, int64(len(jar)), app.nowMillis())
	if err := app.repo.EnsurePackSelection(ctx, selection); err != nil {
		t.Fatal(err)
	}
	pack, err := app.repo.GetPack(ctx, packID)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := app.repo.GetPackConfigRevision(ctx, packID)
	if err != nil {
		t.Fatal(err)
	}
	models, err := ExtractModContent(bytes.NewReader(jar))
	if err != nil {
		t.Fatal(err)
	}
	legacyDefs := scopedDefinitions(packID, "legacy-demo", app.toModContentRecords(models, mod))
	kept := legacyDefs[:0]
	for _, def := range legacyDefs {
		if def.Registry != "model" && def.Kind != "item_icon" {
			kept = append(kept, def)
		}
	}
	legacyEnv, legacyDigest := catalogresolver.PriorModContentEnvironment(pack.MCVersion, pack.Loader, pack.LoaderVersion)
	if err := app.repo.PersistScopedParse(ctx, store.ScopedParse{
		PackID: packID, RunID: "legacy-demo", SourceID: selection.SourceID,
		ParserVersion: catalogresolver.PriorModContentParserVersion, Environment: json.RawMessage(legacyEnv), EnvironmentSHA256: legacyDigest,
		ConfigRevision: revision, InputSHA256: selection.ManifestSHA256, File: *selection.File, FileRole: selection.FileRole,
		LogicalPath: selection.LogicalPath, Definitions: kept, CreatedAt: app.nowMillis(),
	}); err != nil {
		t.Fatal(err)
	}
	find := func(catalog ItemCatalog) CatalogItemView {
		t.Helper()
		for _, item := range catalog.Items {
			if item.ID == "demo:anchor" {
				return item
			}
		}
		t.Fatal("registered inventory item disappeared")
		return CatalogItemView{}
	}
	legacy, err := app.RebuildItemCatalog(ctx, packID, "en_us", "fallback")
	if err != nil {
		t.Fatal(err)
	}
	var completeness string
	if err := db.QueryRow("SELECT g.completeness FROM packs p JOIN catalog_generations g ON g.id=p.current_generation_id WHERE p.id=?", packID).Scan(&completeness); err != nil {
		t.Fatal(err)
	}
	if item := find(legacy); item.IconStatus != "none" || completeness != "partial" {
		t.Fatalf("legacy contribution was lost or overstated: item=%+v completeness=%s", item, completeness)
	}
	if _, err := app.ParseModContentSync(ctx, packID, mod.ID); err != nil {
		t.Fatal(err)
	}
	current, err := app.RebuildItemCatalog(ctx, packID, "en_us", "upgraded")
	if err != nil {
		t.Fatal(err)
	}
	// The list remains lazy. Request the icon and verify the actual bytes.
	if item, err := app.GetCatalogItem(ctx, packID, find(current).ID, "en_us"); err != nil || item.IconStatus != "ready" {
		t.Fatalf("reparse did not restore the static icon: %+v", item)
	}
	for _, item := range current.Items {
		if item.ID == "demo:part/anchor" {
			t.Fatal("auxiliary model was published as an inventory item")
		}
	}
}
