package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/provider"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func resourcepackFixture(t *testing.T, a *API, packID string, data []byte) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "resourcepacks"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := a.repo.SetPackInstanceDir(context.Background(), packID, dir); err != nil {
		t.Fatal(err)
	}
	name := "中文 GUI 包.zip"
	file := filepath.Join(dir, "resourcepacks", name)
	if err := os.WriteFile(file, data, 0644); err != nil {
		t.Fatal(err)
	}
	sha1, sha256, _ := measuredArchive(data)
	mod, err := a.AddLocalPackMod(context.Background(), packID, LocalModInput{DisplayName: "中文 GUI 包", FileName: name, SHA1: sha1, SHA256: sha256, Size: int64(len(data)), Required: true}, "old-import")
	if err != nil {
		t.Fatal(err)
	}
	return mod.ID, file
}

func TestResourcepackReclassificationPreservesBytesHistoryAndAssembly(t *testing.T) {
	db, a, packID, versionID := newP7Fixture(t)
	defer db.Close()
	ctx := context.Background()
	raw := libraryTestJar(t, map[string][]byte{"pack.mcmeta": []byte(`{"pack":{"pack_format":34,"description":"测试资源包"}}`), "assets/minecraft/textures/example.txt": []byte("original texture")})
	modID, file := resourcepackFixture(t, a, packID, raw)
	asset, err := a.ReclassifyResourcepack(ctx, packID, modID, "reclassify")
	if err != nil {
		t.Fatal(err)
	}
	if asset.Kind != "resourcepack" || asset.LogicalPath != "resourcepacks/中文 GUI 包.zip" {
		t.Fatalf("asset: %+v", asset)
	}
	got, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("changed bytes: %v", err)
	}
	mods, err := a.repo.ListPackMods(ctx, packID)
	if err != nil || len(mods) != 0 {
		t.Fatalf("still a mod: %v %v", mods, err)
	}
	history, err := a.repo.GetPackModInPack(ctx, packID, modID)
	if err != nil || history.Status != "removed" {
		t.Fatalf("lost history: %+v %v", history, err)
	}
	assets, err := a.repo.ListPackAssets(ctx, packID)
	if err != nil || len(assets) != 1 || !bytes.Contains(assets[0].Descriptor, []byte(modID)) {
		t.Fatalf("lost provenance: %+v %v", assets, err)
	}
	revision, _ := a.repo.GetPackConfigRevision(ctx, packID)
	if _, err := a.ReclassifyResourcepack(ctx, packID, modID, "repeat"); err != nil {
		t.Fatal(err)
	}
	if after, _ := a.repo.GetPackConfigRevision(ctx, packID); after != revision {
		t.Fatal("repeat invalidated config")
	}
	pack, _ := a.repo.GetPack(ctx, packID)
	version, _ := a.repo.GetPackVersion(ctx, packID, versionID)
	files, err := a.assembleFromPackAuthority(ctx, pack, version)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[1].Path != "overrides/resourcepacks/中文 GUI 包.zip" || !bytes.Equal(files[1].Content, raw) {
		t.Fatalf("resourcepack missing/wrong directory: %+v", files)
	}
	var manifest mrpackManifest
	if err := json.Unmarshal(files[0].Content, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Files) != 0 {
		t.Fatal("resourcepack became downloadable mod")
	}
	export := t.TempDir()
	if err := a.RegisterExportDirectory(ctx, "assets", export); err != nil {
		t.Fatal(err)
	}
	built, err := a.BuildPack(ctx, BuildInput{PackID: packID, PackVersionID: versionID, ExportDirName: "assets", LockSnapshot: []byte(`{"mods":[]}`)})
	if err != nil {
		t.Fatalf("asset-only build: %v", err)
	}
	z, err := zip.OpenReader(built.Artifact.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	found := false
	for _, entry := range z.File {
		if entry.Name == "overrides/resourcepacks/中文 GUI 包.zip" {
			f, e := entry.Open()
			if e != nil {
				t.Fatal(e)
			}
			bytesInZip, e := io.ReadAll(f)
			f.Close()
			if e != nil || !bytes.Equal(bytesInZip, raw) {
				t.Fatal("archive changed resourcepack")
			}
			found = true
		}
	}
	if !found {
		t.Fatal("built artifact omitted resourcepack")
	}
	if err := os.WriteFile(file, []byte("edited without reindex"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.assembleFromPackAuthority(ctx, pack, version); err == nil {
		t.Fatal("silently shipped changed resourcepack")
	}
}

func TestResourcepackReclassificationRejectsUnsafeOrUnrelatedFiles(t *testing.T) {
	for _, scenario := range []string{"mod descriptor", "invalid descriptor", "hash mismatch", "wrong pack", "selected mod"} {
		t.Run(scenario, func(t *testing.T) {
			db, a, packID, _ := newP7Fixture(t)
			defer db.Close()
			entries := map[string][]byte{"pack.mcmeta": []byte(`{"pack":{"pack_format":34,"description":"test"}}`)}
			if scenario == "mod descriptor" {
				entries["fabric.mod.json"] = []byte(`{"id":"real_mod","version":"1"}`)
			}
			if scenario == "invalid descriptor" {
				entries["pack.mcmeta"] = []byte(`{"pack":{"description":null}}`)
			}
			raw := libraryTestJar(t, entries)
			modID, file := resourcepackFixture(t, a, packID, raw)
			if scenario == "hash mismatch" {
				if err := os.WriteFile(file, []byte("user bytes"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			requestedPack := packID
			if scenario == "wrong pack" {
				requestedPack = "other-pack"
			}
			if scenario == "selected mod" {
				m, _ := a.repo.GetPackModInPack(context.Background(), packID, modID)
				m.ModID = "declared_mod"
				_, sha256, sha512 := measuredArchive(raw)
				if err := a.repo.EnsurePackSelection(context.Background(), verifiedPackSelection(m, "1", sha256, sha512, "", int64(len(raw)), a.now().UnixMilli())); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := a.ReclassifyResourcepack(context.Background(), requestedPack, modID, "reject"); err == nil {
				t.Fatal("unrelated input converted")
			}
			assets, _ := a.repo.ListPackAssets(context.Background(), packID)
			m, _ := a.repo.GetPackModInPack(context.Background(), packID, modID)
			if len(assets) != 0 || m.Status == "removed" {
				t.Fatal("rejected conversion partially mutated DB")
			}
		})
	}
}

func TestImportClassifiesFilesAndBuildsOriginalPaths(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "import.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := NewImportService(db)
	stager, err := blobstore.NewStager(t.TempDir(), blobstore.DefaultImportBudget())
	if err != nil {
		t.Fatal(err)
	}
	s.SetStager(stager)
	queue, err := task.NewQueue(store.NewTaskStore(db))
	if err != nil {
		t.Fatal(err)
	}
	s.SetTaskQueue(queue)
	root := t.TempDir()
	s.projectRoot = func() (string, error) { return root, nil }
	adapter, err := provider.NewModrinthFixture([]byte(`{"projects":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	s.SetProviderRegistry(provider.NewRegistry(adapter))
	modBytes := buildMinimalJar(t)
	resourceBytes := libraryTestJar(t, map[string][]byte{"pack.mcmeta": []byte(`{"pack":{"pack_format":34,"description":"test"}}`)})
	inputs := map[string][]byte{"mods/real.jar": modBytes, "resourcepacks/gui.zip": resourceBytes, "config/example.json": []byte(`{"setting":true}`), "config/empty.txt": {}}
	fileSpecs := make([]map[string]any, 0)
	entries := map[string]string{}
	for p, b := range inputs {
		sha1, _, _ := measuredArchive(b)
		fileSpecs = append(fileSpecs, map[string]any{"path": p, "hashes": map[string]string{"sha1": sha1}, "fileSize": len(b), "downloads": []string{}})
		entries["overrides/"+p] = string(b)
	}
	// Model the previously omitted set: 372 configs and five other files
	// were present in overrides but not mentioned by the platform manifest.
	for i := 0; i < 372; i++ {
		path := fmt.Sprintf("config/category/setting-%03d.toml", i)
		inputs[path] = []byte(fmt.Sprintf("value = %d", i))
		entries["overrides/"+path] = string(inputs[path])
	}
	for _, path := range []string{"defaultconfigs/server.toml", "kubejs/server_scripts/project.js", "options.txt", "PCL/Setup.ini", "PCL/empty.txt"} {
		inputs[path] = []byte(path)
		if path == "PCL/empty.txt" {
			inputs[path] = nil
		}
		entries["overrides/"+path] = string(inputs[path])
	}
	entries["client-overrides/options.txt"] = "client option"
	entries["server-overrides/mods/serverside.jar"] = string(modBytes)
	inputs["options.txt"] = []byte("client option")
	index, _ := json.Marshal(map[string]any{"formatVersion": 1, "game": "minecraft", "name": "classified-import", "versionId": "1", "dependencies": map[string]string{"minecraft": "1.21.1", "neoforge": "21.1.247"}, "files": fileSpecs})
	entries["modrinth.index.json"] = string(index)
	archive := filepath.Join(t.TempDir(), "pack.mrpack")
	writeZipEntry(t, archive, entries)
	raw, _ := os.ReadFile(archive)
	ctx := context.Background()
	preview, err := s.Inspect(ctx, ImportPreviewInput{Source: ImportSourceLocalZip, Content: raw})
	if err != nil {
		t.Fatal(err)
	}
	job, _, err := s.Confirm(ctx, ImportConfirmInput{PreviewID: preview.ID, Token: preview.Token, InputHash: preview.InputHash, IdempotencyKey: "classified-import"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RegisterTaskHandlerOnQueue(s.queue); err != nil {
		t.Fatal(err)
	}
	if _, err := s.queue.RunOnce(ctx, "import-worker"); err != nil {
		t.Fatal(err)
	}
	finished, err := s.queue.Get(ctx, job.ID)
	if err != nil || finished.Status != task.StatusSucceeded {
		t.Fatalf("import: %+v %v", finished, err)
	}
	var packID, versionID string
	if err := db.QueryRow("SELECT id FROM packs WHERE name='classified-import'").Scan(&packID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT pack_version_id FROM pack_current_version WHERE pack_id=?", packID).Scan(&versionID); err != nil {
		t.Fatal(err)
	}
	a := New(db)
	mods, _ := a.repo.ListPackMods(ctx, packID)
	assets, _ := a.repo.ListPackAssets(ctx, packID)
	if len(mods) != 1 || mods[0].FileName != "real.jar" || len(assets) != 380 {
		t.Fatalf("classification: mods=%+v assets=%+v", mods, assets)
	}
	pack, _ := a.repo.GetPack(ctx, packID)
	if pack.InstanceDir == "" || !stringsHasRoot(pack.InstanceDir, root) {
		t.Fatalf("missing explicit imported binding: %+v", pack)
	}
	metadataRaw, err := os.ReadFile(filepath.Join(pack.InstanceDir, "metadata.json"))
	if err != nil {
		t.Fatal(err)
	}
	var metadata struct {
		Mods  []any `json:"mods"`
		Files []any `json:"files"`
	}
	if err := json.Unmarshal(metadataRaw, &metadata); err != nil {
		t.Fatal(err)
	}
	if len(metadata.Mods) != 1 || len(metadata.Files) != 380 {
		t.Fatal("project metadata still labels all files mods")
	}
	if err := a.RegisterExportDirectory(ctx, "roundtrip", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	result, err := a.BuildPack(ctx, BuildInput{PackID: packID, PackVersionID: versionID, ExportDirName: "roundtrip"})
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(result.Artifact.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	actual := map[string][]byte{}
	for _, file := range z.File {
		body, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(body)
		_ = body.Close()
		if err != nil {
			t.Fatal(err)
		}
		actual[file.Name] = data
	}
	if len(actual) != len(inputs)+3 {
		t.Fatalf("build returned %d entries for %d inputs", len(actual), len(inputs))
	}
	if string(actual["overrides/options.txt"]) != "options.txt" ||
		!bytes.Equal(actual["server-overrides/mods/serverside.jar"], modBytes) {
		t.Fatal("did not preserve the shared and server-only inputs")
	}
	if _, err := os.Stat(filepath.Join(pack.InstanceDir, "mods", "serverside.jar")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("server-only file was applied to client instance: %v", err)
	}
	options, err := os.ReadFile(filepath.Join(pack.InstanceDir, "options.txt"))
	if err != nil || string(options) != "client option" {
		t.Fatalf("client override did not replace common bytes: %q, %v", options, err)
	}
	for p, b := range inputs {
		prefix := "overrides/"
		if p == "options.txt" {
			prefix = "client-overrides/"
		}
		got, ok := actual[prefix+p]
		if !ok || !bytes.Equal(got, b) {
			t.Fatalf("lost imported file %s", p)
		}
	}
}

func stringsHasRoot(p, root string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && len(rel) > 0 && rel[0] != '.'
}

func TestBoundPackAssetReadRejectsTraversalAndCancellation(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"../other", "/absolute", `..\other`, "x:stream", "a/../other"} {
		if _, err := readBoundPackAsset(context.Background(), root, p); err == nil {
			t.Fatalf("accepted %q", p)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readBoundPackAsset(ctx, root, "x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}

func TestImportedResourcepackKeepsDownloadHashesAndResourcePath(t *testing.T) {
	db, a, packID, versionID := newP7Fixture(t)
	defer db.Close()
	ctx := context.Background()
	raw := libraryTestJar(t, map[string][]byte{"pack.mcmeta": []byte(`{"pack":{"pack_format":34,"description":"test"}}`)})
	_, file := resourcepackFixture(t, a, packID, raw)
	sha1, sha256, sha512 := measuredArchive(raw)
	spec := importFileSpec{Path: "resourcepacks/中文 GUI 包.zip", Sha1: sha1, SHA256: sha256, Size: int64(len(raw)), URL: "https://cdn.modrinth.com/data/project/versions/release/gui.zip", Required: false}
	if _, err := a.registerImportedAsset(ctx, packID, spec, json.RawMessage(`{"import_kind":"modrinth_index"}`)); err != nil {
		t.Fatal(err)
	}
	assets, err := a.repo.ListPackAssets(ctx, packID)
	if err != nil || len(assets) != 1 || assets[0].File.SHA512 != sha512 || assets[0].DownloadURL != spec.URL {
		t.Fatalf("lost file source: %+v %v", assets, err)
	}
	// Retire the deliberately misclassified fixture member so only the asset is assembled.
	mods, _ := a.repo.ListPackMods(ctx, packID)
	if err := a.repo.RemovePackMod(ctx, packID, mods[0].ID, a.now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	} // The registered download remains reproducible without local bytes.
	pack, _ := a.repo.GetPack(ctx, packID)
	version, _ := a.repo.GetPackVersion(ctx, packID, versionID)
	files, err := a.assembleFromPackAuthority(ctx, pack, version)
	if err != nil {
		t.Fatal(err)
	}
	var manifest mrpackManifest
	if err := json.Unmarshal(files[0].Content, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Files) != 1 || manifest.Files[0].Path != spec.Path || manifest.Files[0].Hashes.SHA512 != sha512 || manifest.Files[0].Env.Client != "optional" || manifest.Files[0].Env.Server != "unsupported" {
		t.Fatalf("wrong manifest role: %+v", manifest.Files)
	}
}
