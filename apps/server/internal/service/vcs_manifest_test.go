package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/provider"
	"mpackstation/internal/store"
)

func manifestJar(t *testing.T, id, version string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	addZipFile(t, z, "fabric.mod.json", `{"id":"`+id+`","version":"`+version+`"}`)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func manifestLocal(t *testing.T, a *API, packID, dir, id, version string) store.PackModRecord {
	t.Helper()
	body := manifestJar(t, id, version)
	sha1, sha256, sha512 := measuredArchive(body)
	name := id + "-" + version + ".jar"
	if err := os.MkdirAll(filepath.Join(dir, "mods"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mods", name), body, 0644); err != nil {
		t.Fatal(err)
	}
	v, err := a.AddLocalPackMod(context.Background(), packID, LocalModInput{DisplayName: id, FileName: name, SHA1: sha1, SHA256: sha256, Size: int64(len(body)), Required: true}, "add-local")
	if err != nil {
		t.Fatal(err)
	}
	m, err := a.repo.GetPackMod(context.Background(), v.ID)
	if err != nil {
		t.Fatal(err)
	}
	m.ModID = id
	s := verifiedPackSelection(m, version, sha256, sha512, "", int64(len(body)), a.now().UnixMilli())
	if err := a.repo.EnsurePackSelection(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	m, err = a.repo.GetPackMod(context.Background(), v.ID)
	if err != nil {
		t.Fatal(err)
	}
	return m
}
func manifestInput(t *testing.T, a *API, packID, commit string, contentPath string, revision int) VCSRestoreInput {
	t.Helper()
	p, err := a.PreviewVCSRestore(context.Background(), packID, commit)
	if err != nil {
		t.Fatal(err)
	}
	in := VCSRestoreInput{Commit: commit, Paths: []string{packLogFile}, ExpectedRevisions: map[string]int{packLogFile: 0}, CurrentHashes: map[string]string{}}
	for _, f := range p.Files {
		if f.Path == packLogFile {
			if !f.Supported || f.CurrentHash == "" {
				t.Fatal(f)
			}
			in.CurrentHashes[packLogFile] = f.CurrentHash
		}
	}
	if contentPath != "" {
		in.Paths = append(in.Paths, contentPath)
		in.ExpectedRevisions[contentPath] = revision
	}
	return in
}

func TestVCSManifestRestoreExactMembersAndAtomicBatch(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx := context.Background()
	dir := t.TempDir()
	if err := a.repo.SetPackInstanceDir(ctx, packID, dir); err != nil {
		t.Fatal(err)
	}
	original := manifestLocal(t, a, packID, dir, "historymod", "1")
	original.Category = "科技"
	original.Description = "原始描述"
	original.Origin = "import"
	if err := a.repo.UpdatePackMod(ctx, original); err != nil {
		t.Fatal(err)
	}
	// Import assigns provenance during creation, rather than through a display edit.
	if _, err := db.Exec(`UPDATE pack_mods SET origin='import' WHERE id=?`, original.ID); err != nil {
		t.Fatal(err)
	}
	doc, rev, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "with-mods", Title: "配方", Payload: vcsRecipePayload(1)}, "doc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	historical := strings.TrimSpace(vcsGit(t, dir, "rev-parse", "HEAD"))
	// Change every restored field and add a new dependency. Keep the old bytes.
	body := manifestJar(t, "historymod", "2")
	sha1, sha256, sha512 := measuredArchive(body)
	if err := os.WriteFile(filepath.Join(dir, "mods", "historymod-2.jar"), body, 0644); err != nil {
		t.Fatal(err)
	}
	latest := original
	latest.FileName, latest.SHA1, latest.Status, latest.Required, latest.Category, latest.Description = "historymod-2.jar", sha1, "disabled", false, "战斗", "最新描述"
	if err := a.repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: sha1, SHA256: sha256, FilePath: "jar://" + sha1, SizeBytes: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if err := a.repo.UpdatePackMod(ctx, latest); err != nil {
		t.Fatal(err)
	}
	if err := a.repo.EnsurePackSelection(ctx, verifiedPackSelection(latest, "2", sha256, sha512, "", int64(len(body)), a.now().UnixMilli())); err != nil {
		t.Fatal(err)
	}
	latest.Status = "disabled"
	if err := a.repo.UpdatePackMod(ctx, latest); err != nil {
		t.Fatal(err)
	}
	extra := manifestLocal(t, a, packID, dir, "extramod", "1")
	rev, err = a.SaveContentDraft(ctx, packID, doc.ID, SaveContentDraftInput{IfMatch: rev.Revision, Payload: vcsRecipePayload(2)}, "latest")
	if err != nil {
		t.Fatal(err)
	}
	newName := "最新包名"
	if _, err := a.UpdatePack(ctx, packID, UpdatePackInput{Name: &newName}, "rename"); err != nil {
		t.Fatal(err)
	}
	path := "content/" + doc.ID + ".json"
	if _, err := a.VCSCommitAll(ctx, packID, "最新依赖", []string{packLogFile, path}); err != nil {
		t.Fatal(err)
	}
	vcsWrite(t, dir, "retain.txt", "retain staging")
	vcsGit(t, dir, "add", "--", "retain.txt")
	head, index := vcsGit(t, dir, "rev-parse", "HEAD"), vcsGit(t, dir, "diff", "--cached", "--name-only")
	in := manifestInput(t, a, packID, historical, path, 0)
	var de *DomainError
	if _, err := a.RestoreVCS(ctx, packID, in, "stale-second"); !errors.As(err, &de) || de.Code != "vcs_restore_stale" {
		t.Fatal(err)
	}
	rows, _ := a.repo.ListPackMods(ctx, packID)
	if len(rows) != 2 {
		t.Fatal("partial membership leaked", rows)
	}
	old, _ := a.repo.GetPackMod(ctx, original.ID)
	if old.SHA1 != sha1 || old.Status != "disabled" {
		t.Fatal(old)
	}
	// Evidence failure must also roll back the membership and content changes.
	in.ExpectedRevisions[path] = 2
	if _, err := db.Exec(`CREATE TRIGGER reject_manifest_receipt BEFORE INSERT ON audit_events WHEN NEW.action='vcs.restore' BEGIN SELECT RAISE(ABORT,'receipt rejected'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RestoreVCS(ctx, packID, in, "receipt-failure"); err == nil {
		t.Fatal("receipt failure accepted")
	}
	rows, _ = a.repo.ListPackMods(ctx, packID)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	_, current, _ := a.GetContent(ctx, packID, doc.ID)
	if current.Revision != 2 {
		t.Fatal(current)
	}
	if _, err := db.Exec(`DROP TRIGGER reject_manifest_receipt`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RestoreVCS(ctx, packID, in, "success"); err != nil {
		t.Fatal(err)
	}
	rows, _ = a.repo.ListPackMods(ctx, packID)
	if len(rows) != 1 || rows[0].ID != original.ID || rows[0].SHA1 != original.SHA1 || rows[0].CurrentSelectionID != original.CurrentSelectionID || rows[0].Status != "installed" || !rows[0].Required || rows[0].Category != "科技" || rows[0].Description != "原始描述" || rows[0].Origin != "import" {
		t.Fatal(rows)
	}
	removed, _ := a.repo.GetPackMod(ctx, extra.ID)
	if removed.Status != "removed" {
		t.Fatal(removed)
	}
	p, _ := a.repo.GetPack(ctx, packID)
	if p.Name == newName || p.InstanceDir != dir {
		t.Fatal(p)
	}
	members, _ := a.repo.ListPackMembers(ctx, packID)
	if len(members) != 2 || members[0].ModID != "minecraft" || !members[0].Required {
		t.Fatal(members)
	}
	if head != vcsGit(t, dir, "rev-parse", "HEAD") || index != vcsGit(t, dir, "diff", "--cached", "--name-only") {
		t.Fatal("Git changed")
	}
	if _, err := New(db).VCSStatus(ctx, packID); err != nil {
		t.Fatal(err)
	}
	disk, err := os.ReadFile(filepath.Join(dir, packLogFile))
	if err != nil || !strings.Contains(string(disk), original.CurrentSelectionID) || strings.Contains(string(disk), extra.ID) {
		t.Fatal(string(disk), err)
	}
	if _, err := a.RestoreVCS(ctx, packID, in, "repeat"); !errors.As(err, &de) || de.Code != "vcs_restore_stale" {
		t.Fatal(err)
	}
}

type manifestProvider struct {
	provider.Adapter
	jar   []byte
	hook  func()
	fail  bool
	calls int
}

func (p *manifestProvider) Name() provider.Name { return "modrinth" }
func (p *manifestProvider) Download(_ context.Context, in provider.DownloadRequest) (provider.DownloadResult, error) {
	p.calls++
	if p.hook != nil {
		p.hook()
	}
	if p.fail {
		return provider.DownloadResult{}, errors.New("download failed")
	}
	return provider.DownloadResult{Content: p.jar, DownloadURL: "https://cdn.modrinth.com/data/project/versions/old/remote.jar", FileName: "remote.jar"}, nil
}

func TestVCSManifestBackupAcquiresExactPlatformVersionAndWitness(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx := context.Background()
	dir := t.TempDir()
	if err := a.repo.SetPackInstanceDir(ctx, packID, dir); err != nil {
		t.Fatal(err)
	}
	jar := manifestJar(t, "remotemod", "1")
	sha1, _, _ := measuredArchive(jar)
	p, _ := a.repo.GetPack(ctx, packID)
	source := PackLog{Format: 2, PackID: packID, Name: p.Name, MCVersion: p.MCVersion, Loader: p.Loader, LoaderVersion: p.LoaderVersion, Mods: []PackLogMod{{ID: "remote-member", ModID: "remotemod", FileName: "remote.jar", Source: "modrinth", ProjectID: "project", VersionID: "old", SHA1: sha1, DisplayName: "远程模组", Status: "installed", Required: true}}}
	body, _ := json.Marshal(source)
	hash, err := blobstore.BackupSnapshot(ctx, filepath.Join(a.dataDir, "vcs-backups"), body)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.repo.WithTx(ctx, func(r *store.Repository) error {
		return r.RecordVCSResolution(ctx, packID, store.VCSResolution{Format: 1, Token: "manifest-source", InstanceKey: "key", Targets: map[string]string{packLogFile: hash}, Backups: map[string]map[string]string{packLogFile: {"workspace": hash}}}, "backup", a.now().UnixMilli())
	}); err != nil {
		t.Fatal(err)
	}
	page, _ := a.ListVCSBackups(ctx, packID, "", "", 30)
	preview, err := a.PreviewVCSBackup(ctx, packID, page.Items[0].ID, "latest")
	if err != nil || !preview.File.Supported || preview.File.Kind != "manifest" {
		t.Fatal(preview, err)
	}
	adapter := &manifestProvider{jar: jar, fail: true}
	a.SetProviderRegistry(provider.NewRegistry(adapter))
	in := VCSBackupRestoreInput{Revision: "latest", CurrentHash: preview.CurrentHash}
	var de *DomainError
	if _, err := a.RestoreVCSBackup(ctx, packID, page.Items[0].ID, in, "download-fail"); !errors.As(err, &de) || de.Code != "vcs_manifest_input_unavailable" {
		t.Fatal(err)
	}
	adapter.fail = false
	adapter.jar = manifestJar(t, "remotemod", "wrong")
	if _, err := a.RestoreVCSBackup(ctx, packID, page.Items[0].ID, in, "hash-fail"); !errors.As(err, &de) || de.Code != "vcs_manifest_input_invalid" {
		t.Fatal(err)
	}
	adapter.jar = jar
	adapter.hook = func() {
		if _, err := db.Exec(`UPDATE packs SET name='changed during acquisition' WHERE id=?`, packID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.RestoreVCSBackup(ctx, packID, page.Items[0].ID, in, "changed-download"); !errors.As(err, &de) || de.Code != "vcs_backup_stale" {
		t.Fatal(err)
	}
	rows, _ := a.repo.ListPackMods(ctx, packID)
	if len(rows) != 0 {
		t.Fatal("failed acquisition changed members", rows)
	}
	adapter.hook = nil
	preview, err = a.PreviewVCSBackup(ctx, packID, page.Items[0].ID, "latest")
	if err != nil {
		t.Fatal(err)
	}
	in.CurrentHash = preview.CurrentHash
	if _, err := a.RestoreVCSBackup(ctx, packID, page.Items[0].ID, in, "restore-platform"); err != nil {
		t.Fatal(err)
	}
	rows, _ = a.repo.ListPackMods(ctx, packID)
	if len(rows) != 1 || rows[0].VersionID != "old" || rows[0].CurrentSelectionID == "" || rows[0].ModID != "remotemod" {
		t.Fatal(rows)
	}
	assembly, err := a.repo.ListPackAssemblySources(ctx, packID)
	if err != nil || len(assembly) != 1 || assembly[0].DownloadURL == "" || assembly[0].SHA1 != sha1 || len(assembly[0].SHA512) != 128 {
		t.Fatal(assembly, err)
	}
	preview, err = a.PreviewVCSBackup(ctx, packID, page.Items[0].ID, "applied")
	if err != nil || preview.File.Supported {
		t.Fatal("manifest has no applied revision", preview, err)
	}
}

func TestVCSManifestMissingLocalAndMalformedPreserveWorkspace(t *testing.T) {
	a, _, packID := p6Fixture(t)
	ctx := context.Background()
	p, _ := a.repo.GetPack(ctx, packID)
	s := PackLog{Format: 2, PackID: packID, Name: p.Name, MCVersion: p.MCVersion, Loader: p.Loader, LoaderVersion: p.LoaderVersion, Mods: []PackLogMod{{FileName: "missing.jar", Source: "local", SHA1: strings.Repeat("a", 40), Status: "installed"}}}
	body, _ := json.Marshal(s)
	file, obj, err := a.previewVCSManifest(ctx, packID, body)
	if err != nil || !file.Supported {
		t.Fatal(file, err)
	}
	if err := a.prepareVCSManifest(ctx, obj.manifest); err == nil {
		t.Fatal("missing bytes accepted")
	}
	s.Mods = append(s.Mods, s.Mods[0])
	body, _ = json.Marshal(s)
	file, _, err = a.previewVCSManifest(ctx, packID, body)
	if err != nil || file.Supported {
		t.Fatal(file, err)
	}
	s.Mods = s.Mods[:1]
	s.Mods[0].FileName = "../escape.jar"
	body, _ = json.Marshal(s)
	file, _, err = a.previewVCSManifest(ctx, packID, body)
	if err != nil || file.Supported {
		t.Fatal(file, err)
	}
	rows, _ := a.repo.ListPackMods(ctx, packID)
	if len(rows) != 0 {
		t.Fatal(rows)
	}
}
