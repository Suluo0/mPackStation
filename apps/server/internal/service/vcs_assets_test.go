package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/provider"

	"mpackstation/internal/store"
)

func vcsTestAsset(t *testing.T, a *API, packID, dir, path string, body []byte) store.PackAssetRecord {
	t.Helper()
	file := filepath.Join(dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, body, 0644); err != nil {
		t.Fatal(err)
	}
	asset, err := a.registerImportedAsset(context.Background(), packID, importFileSpec{Path: path, Required: true}, json.RawMessage(`{"test":true}`))
	if err != nil {
		t.Fatal(err)
	}
	return asset
}

func TestVCSAssetsHistoricalRestoreAtomicAndPersistent(t *testing.T) {
	a, db, packID := p6Fixture(t)
	a.dataDir = t.TempDir()
	ctx, dir := context.Background(), t.TempDir()
	if err := a.repo.SetPackInstanceDir(ctx, packID, dir); err != nil {
		t.Fatal(err)
	}
	old := vcsTestAsset(t, a, packID, dir, "resourcepacks/history.zip", []byte("original resource input"))
	empty := vcsTestAsset(t, a, packID, dir, "config/empty.cfg", []byte{})
	doc, rev, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "asset-recipe", Title: "Recipe", Payload: vcsRecipePayload(1)}, "doc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	historical := strings.TrimSpace(vcsGit(t, dir, "rev-parse", "HEAD"))
	var manifest PackLog
	if err := json.Unmarshal([]byte(vcsGit(t, dir, "show", historical+":"+packLogFile)), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Format != 3 || len(manifest.Assets) != 2 {
		t.Fatal(manifest)
	}
	if tracked := vcsGit(t, dir, "ls-files"); strings.Contains(tracked, "resourcepacks/") || strings.Contains(tracked, "vcs-asset-inputs") {
		t.Fatal(tracked)
	}
	latest := vcsTestAsset(t, a, packID, dir, old.LogicalPath, []byte("new resource input"))
	vcsTestAsset(t, a, packID, dir, "datapacks/extra.zip", []byte("later dependency"))
	rev, err = a.SaveContentDraft(ctx, packID, doc.ID, SaveContentDraftInput{IfMatch: rev.Revision, Payload: vcsRecipePayload(2)}, "latest")
	if err != nil {
		t.Fatal(err)
	}
	contentPath := "content/" + doc.ID + ".json"
	if _, err := a.VCSCommitAll(ctx, packID, "New resources", []string{packLogFile, contentPath}); err != nil {
		t.Fatal(err)
	}
	vcsWrite(t, dir, "retain.txt", "unrelated staged file")
	vcsGit(t, dir, "add", "--", "retain.txt")
	head, index := vcsGit(t, dir, "rev-parse", "HEAD"), vcsGit(t, dir, "diff", "--cached", "--name-only")
	assertLatest := func() {
		t.Helper()
		assets, err := a.repo.ListPackAssets(ctx, packID)
		if err != nil || len(assets) != 3 {
			t.Fatal(assets, err)
		}
		for _, asset := range assets {
			if asset.ID == old.ID && asset.File.SHA256 != latest.File.SHA256 {
				t.Fatal("partial resource restore", asset)
			}
		}
		_, current, err := a.GetContent(ctx, packID, doc.ID)
		if err != nil || current.Revision != 2 {
			t.Fatal(current, err)
		}
		if head != vcsGit(t, dir, "rev-parse", "HEAD") || index != vcsGit(t, dir, "diff", "--cached", "--name-only") {
			t.Fatal("Git mutated")
		}
	}
	// Preview does not write cache, DB, selected files, refs, or the index.
	cacheFile := filepath.Join(a.dataDir, "vcs-asset-inputs", old.File.SHA256)
	if err := os.Remove(cacheFile); err != nil {
		t.Fatal(err)
	}
	preview, err := a.PreviewVCSRestore(ctx, packID, historical)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range preview.Files {
		if f.Kind == "manifest" {
			var before, after PackLog
			json.Unmarshal(f.Before, &before)
			json.Unmarshal(f.After, &after)
			if !f.Supported || len(before.Assets) != 3 || len(after.Assets) != 2 {
				t.Fatal(f)
			}
		}
	}
	if _, err := os.Stat(cacheFile); !os.IsNotExist(err) {
		t.Fatal("preview created input", err)
	}
	assertLatest()
	in := manifestInput(t, a, packID, historical, contentPath, 2)
	var de *DomainError
	if _, err := a.RestoreVCS(ctx, packID, in, "unavailable"); !errors.As(err, &de) || de.Code != "vcs_asset_input_unavailable" {
		t.Fatal(err)
	}
	assertLatest()
	if err := a.cacheAssetBytes(ctx, old, []byte("original resource input")); err != nil {
		t.Fatal(err)
	}
	in.ExpectedRevisions[contentPath] = 0
	if _, err := a.RestoreVCS(ctx, packID, in, "stale-content"); !errors.As(err, &de) || de.Code != "vcs_restore_stale" {
		t.Fatal(err)
	}
	assertLatest()
	in.ExpectedRevisions[contentPath] = 2
	if _, err := db.Exec(`CREATE TRIGGER reject_asset_receipt BEFORE INSERT ON audit_events WHEN NEW.action='vcs.restore' BEGIN SELECT RAISE(ABORT,'reject'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RestoreVCS(ctx, packID, in, "audit-failure"); err == nil {
		t.Fatal("audit failure accepted")
	}
	assertLatest()
	if _, err := db.Exec(`DROP TRIGGER reject_asset_receipt`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RestoreVCS(ctx, packID, in, "success"); err != nil {
		t.Fatal(err)
	}
	assets, err := a.repo.ListPackAssets(ctx, packID)
	if err != nil || len(assets) != 2 {
		t.Fatal(assets, err)
	}
	for _, asset := range assets {
		if asset.ID == old.ID && asset.File.SHA256 != old.File.SHA256 {
			t.Fatal(asset)
		}
		if asset.ID == empty.ID && asset.File.SizeBytes != 0 {
			t.Fatal(asset)
		}
	}
	physical, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(old.LogicalPath)))
	if err != nil || !bytes.Equal(physical, []byte("new resource input")) {
		t.Fatal("instance overwritten", string(physical), err)
	}
	if head != vcsGit(t, dir, "rev-parse", "HEAD") || index != vcsGit(t, dir, "diff", "--cached", "--name-only") {
		t.Fatal("Git mutated")
	}
	// A new API recovers the saved selection and builds original bytes, even
	// though the instance is still on the newer version. No network is required.
	restarted := New(db)
	restarted.dataDir = a.dataDir
	pack, _ := restarted.repo.GetPack(ctx, packID)
	files, err := restarted.assembleFromPackAuthority(ctx, pack, store.PackVersionRecord{PackID: packID, Version: "history"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, file := range files {
		if file.Path == "overrides/"+old.LogicalPath {
			found = true
			if !bytes.Equal(file.Content, []byte("original resource input")) {
				t.Fatal(string(file.Content))
			}
		}
	}
	if !found {
		t.Fatal("restored dependency missing from build")
	}
	if _, err := restarted.VCSStatus(ctx, packID); err != nil {
		t.Fatal(err)
	}
	var fk string
	if err := db.QueryRow(`PRAGMA foreign_key_check`).Scan(&fk); err == nil {
		t.Fatal("foreign key violation", fk)
	}
}

func TestVCSLegacyManifestConversionKeepsUnrecordedAssets(t *testing.T) {
	for _, format := range []int{1, 2} {
		t.Run(string(rune('0'+format)), func(t *testing.T) {
			a, packID, dir := vcsFixture(t)
			a.dataDir = t.TempDir()
			ctx := context.Background()
			original := manifestLocal(t, a, packID, dir, "legacyassetmod", "1")
			asset := vcsTestAsset(t, a, packID, dir, "resourcepacks/current.zip", []byte("current resource"))
			if _, err := a.VCSInit(ctx, packID); err != nil {
				t.Fatal(err)
			}
			canonical, err := os.ReadFile(filepath.Join(dir, packLogFile))
			if err != nil {
				t.Fatal(err)
			}
			var legacy PackLog
			json.Unmarshal(canonical, &legacy)
			legacy.Format = format
			legacy.Assets = nil
			legacy.Folders = nil
			legacy.Mods[0].ID = ""
			legacy.Mods[0].SelectionID = ""
			legacy.Mods[0].Category = "legacy category"
			body, _ := json.Marshal(legacy)
			vcsWrite(t, dir, packLogFile, string(body))
			vcsGit(t, dir, "add", "--", packLogFile)
			vcsGit(t, dir, "commit", "-m", "legacy snapshot")
			historical := strings.TrimSpace(vcsGit(t, dir, "rev-parse", "HEAD"))
			vcsWrite(t, dir, packLogFile, string(canonical))
			vcsGit(t, dir, "add", "--", packLogFile)
			vcsGit(t, dir, "commit", "-m", "current snapshot")
			preview, err := a.PreviewVCSRestore(ctx, packID, historical)
			if err != nil {
				t.Fatal(err)
			}
			if len(preview.Files) != 1 || !preview.Files[0].Supported || !strings.Contains(preview.Files[0].Reason, "未记录的资源文件保持当前选择") {
				t.Fatal(preview)
			}
			if _, err := a.RestoreVCS(ctx, packID, manifestInput(t, a, packID, historical, "", 0), "legacy-convert"); err != nil {
				t.Fatal(err)
			}
			rows, err := a.repo.ListPackMods(ctx, packID)
			if err != nil || len(rows) != 1 || rows[0].ID != original.ID || rows[0].SHA1 != original.SHA1 || rows[0].Category != "legacy category" {
				t.Fatal(rows, err)
			}
			folders, err := a.repo.ListWorkbenchFolders(ctx, packID, "mods")
			if err != nil || len(folders) != 1 || folders[0].Name != "legacy category" || folders[0].CategoryKey != rows[0].Category {
				t.Fatal("legacy category has no persistent directory", folders, err)
			}
			assets, err := a.repo.ListPackAssets(ctx, packID)
			if err != nil || len(assets) != 1 || assets[0].File.SHA256 != asset.File.SHA256 {
				t.Fatal(assets, err)
			}
		})
	}
}

func TestVCSAssetManifestRejectsInvalidIdentityAndPaths(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	a.dataDir = t.TempDir()
	asset := vcsTestAsset(t, a, packID, dir, "resourcepacks/a.zip", []byte("resource"))
	valid := packLogAsset(asset)
	for _, path := range []string{"../escape.zip", "/escape.zip", ".git/config", ".GIT/config", ".MPACKSTATION/snapshots.json", "Content/doc.json", "QUESTS/book.json", "mods/a.jar", "resourcepacks/../a.zip", "C:/escape.zip"} {
		t.Run(path, func(t *testing.T) {
			v := valid
			v.Path = path
			v.Kind = importFileKind(path)
			v.ID = store.NewScopedID("asset", packID, path)
			if _, ok := vcsAssetRecords(packID, []PackLogAsset{v}); ok {
				t.Fatal("unsafe path accepted", path)
			}
		})
	}
	for _, change := range []func(*PackLogAsset){func(v *PackLogAsset) { v.ID = store.NewScopedID("asset", "other-pack", v.Path) }, func(v *PackLogAsset) { v.SHA256 = "invalid" }, func(v *PackLogAsset) { v.SizeBytes = -1 }, func(v *PackLogAsset) { v.SizeBytes = modContentMaxJarBytes + 1 }, func(v *PackLogAsset) { v.Name = "" }, func(v *PackLogAsset) { v.Kind = "datapack" }} {
		v := valid
		change(&v)
		if _, ok := vcsAssetRecords(packID, []PackLogAsset{v}); ok {
			t.Fatal("invalid asset accepted", v)
		}
	}
	dup := valid
	dup.Path = "resourcepacks/A.zip"
	dup.ID = store.NewScopedID("asset", packID, dup.Path)
	if _, ok := vcsAssetRecords(packID, []PackLogAsset{valid, dup}); ok {
		t.Fatal("case collision accepted")
	}
	if _, ok := vcsAssetRecords(packID, nil); ok {
		t.Fatal("absent assets accepted")
	}
	if rows, ok := vcsAssetRecords(packID, []PackLogAsset{}); !ok || len(rows) != 0 {
		t.Fatal(rows, ok)
	}
}

func TestVCSAssetCacheCorruptionAndOrdinaryEditsFail(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	a.dataDir = t.TempDir()
	ctx := context.Background()
	asset := vcsTestAsset(t, a, packID, dir, "resourcepacks/a.zip", []byte("exact version"))
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(asset.LogicalPath)), []byte("modified"), 0644); err != nil {
		t.Fatal(err)
	}
	pack, _ := a.repo.GetPack(ctx, packID)
	if _, err := a.readSelectedPackAsset(ctx, pack, asset); err == nil {
		t.Fatal("ordinary edit silently fell back")
	}
	cache := filepath.Join(a.dataDir, "vcs-asset-inputs", asset.File.SHA256)
	if err := os.WriteFile(cache, []byte("corrupt"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.readCachedAsset(ctx, asset); err == nil {
		t.Fatal("corrupt cache accepted")
	}
	if err := a.cacheAssetBytes(ctx, asset, []byte("exact version")); err == nil {
		t.Fatal("corrupt immutable cache overwritten")
	}
	if body, _ := os.ReadFile(cache); string(body) != "corrupt" {
		t.Fatal(string(body))
	}
	for _, change := range []func(*store.PackAssetRecord){func(v *store.PackAssetRecord) { v.File.SHA512 = strings.Repeat("a", 128) }, func(v *store.PackAssetRecord) { v.File.SizeBytes++ }} {
		v := asset
		change(&v)
		if validateAssetBytes(v, []byte("exact version")) == nil {
			t.Fatal("partial hash verification accepted")
		}
	}
}

func TestVCSAssetExactRemoteInputAndEmptySelection(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	a.dataDir = t.TempDir()
	ctx := context.Background()
	pack, _ := a.repo.GetPack(ctx, packID)
	body := []byte("exact remote history")
	sha1, sha256, sha512 := measuredArchive(body)
	served := []byte("wrong version")
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++; w.Write(served) }))
	defer server.Close()
	a.SetDirectDownloader(provider.NewDirectDownloadExecutor(provider.URLPolicy{AllowPrivateNetworks: true}, server.Client()))
	path := "resourcepacks/remote.zip"
	input := PackLogAsset{ID: store.NewScopedID("asset", packID, path), Kind: "resourcepack", Name: "remote.zip", Path: path, SHA1: sha1, SHA256: sha256, SHA512: sha512, SizeBytes: int64(len(body)), DownloadURL: server.URL + "/pinned-version.zip", Required: true}
	assets, ok := vcsAssetRecords(packID, []PackLogAsset{input})
	if !ok {
		t.Fatal(input)
	}
	plan := &vcsManifestPlan{snapshot: PackLog{PackID: packID}, assets: assets, restoreAssets: true}
	if err := a.prepareVCSAssetInputs(ctx, plan); err == nil {
		t.Fatal("wrong remote version accepted")
	}
	current, _ := a.repo.ListPackAssets(ctx, packID)
	if len(current) != 0 {
		t.Fatal("preparation changed selection", current)
	}
	served = body
	if err := a.prepareVCSAssetInputs(ctx, plan); err != nil {
		t.Fatal(err)
	}
	if requests != 2 {
		t.Fatal(requests)
	}
	server.Close()
	if err := a.prepareVCSAssetInputs(ctx, plan); err != nil {
		t.Fatal("verified cache requires network", err)
	}
	other, err := a.CreatePack(ctx, CreatePackInput{Name: "other", MCVersion: "1.20.1", Loader: "fabric", LoaderVersion: "0.15"}, "other")
	if err != nil {
		t.Fatal(err)
	}
	otherDir := t.TempDir()
	if err := a.repo.SetPackInstanceDir(ctx, other.ID, otherDir); err != nil {
		t.Fatal(err)
	}
	otherAsset := vcsTestAsset(t, a, other.ID, otherDir, "resourcepacks/other.zip", []byte("other pack"))
	if err := a.repo.WithTx(ctx, func(repo *store.Repository) error { return repo.ReplaceVCSAssetReferences(ctx, packID, assets) }); err != nil {
		t.Fatal(err)
	}
	if err := a.repo.WithTx(ctx, func(repo *store.Repository) error {
		return repo.ReplaceVCSAssetReferences(ctx, packID, []store.PackAssetRecord{otherAsset})
	}); err == nil {
		t.Fatal("cross-pack selection accepted")
	}
	current, _ = a.repo.ListPackAssets(ctx, packID)
	if len(current) != 1 {
		t.Fatal("failed replacement retired current asset", current)
	}
	if err := a.repo.ReplaceVCSAssetReferences(ctx, packID, nil); err == nil {
		t.Fatal("nontransactional replacement accepted")
	}
	if err := a.repo.WithTx(ctx, func(repo *store.Repository) error {
		return repo.ReplaceVCSAssetReferences(ctx, packID, []store.PackAssetRecord{})
	}); err != nil {
		t.Fatal(err)
	}
	current, _ = a.repo.ListPackAssets(ctx, packID)
	if len(current) != 0 {
		t.Fatal(current)
	}
	current, _ = a.repo.ListPackAssets(ctx, other.ID)
	if len(current) != 1 || current[0].ID != otherAsset.ID {
		t.Fatal("other pack affected", current)
	}
	// Removing references never deletes source inputs or dependency bytes.
	if _, err := a.readCachedAsset(ctx, assets[0]); err != nil {
		t.Fatal(err)
	}
	if pack.InstanceDir != dir {
		t.Fatal(pack)
	}
}
