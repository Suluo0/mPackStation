package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/store"
)

func TestVCSBackupDeletedContentLatestAppliedAndWitness(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx := context.Background()
	doc, active, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "backup", Title: "备份配方", Payload: vcsRecipePayload(2)}, "create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyContent(ctx, packID, doc.ID, active.ID, "apply"); err != nil {
		t.Fatal(err)
	}
	latest, err := a.SaveContentDraft(ctx, packID, doc.ID, SaveContentDraftInput{IfMatch: 1, Payload: vcsRecipePayload(3)}, "save")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.DeleteContent(ctx, packID, doc.ID, 2, latest.ID, "delete"); err != nil {
		t.Fatal(err)
	}
	page, err := a.ListVCSBackups(ctx, packID, "备份配方", "", 1)
	if err != nil || len(page.Items) != 1 || page.Items[0].Label != "备份配方" || page.NextCursor != nil {
		t.Fatal(page, err)
	}
	id := page.Items[0].ID
	before := 0
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_events`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	preview, err := a.PreviewVCSBackup(ctx, packID, id, "latest")
	if err != nil || !preview.File.Supported || !preview.File.Recreate || !preview.ActiveAvailable || !strings.Contains(string(preview.File.After), `"count":3`) {
		t.Fatal(preview, err)
	}
	oldApplied, err := a.PreviewVCSBackup(ctx, packID, id, "applied")
	if err != nil || !strings.Contains(string(oldApplied.File.After), `"count":2`) {
		t.Fatal(oldApplied, err)
	}
	after := 0
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_events`).Scan(&after); err != nil || after != before {
		t.Fatal("preview wrote evidence", before, after, err)
	}
	other, err := a.CreatePack(ctx, CreatePackInput{Name: "other", MCVersion: "1.20.1", Loader: "fabric"}, "other")
	if err != nil {
		t.Fatal(err)
	}
	var de *DomainError
	if _, err := a.GetVCSBackupBody(ctx, other.ID, id); !errors.As(err, &de) || de.Code != "vcs_backup_not_found" {
		t.Fatal("cross-pack backup read", err)
	}
	if result, err := a.RestoreVCSBackup(ctx, packID, id, VCSBackupRestoreInput{Revision: "latest", CurrentHash: preview.CurrentHash}, "restore-latest"); err != nil || result.RestoredPath != "content/"+doc.ID+".json" || !result.ExportPending {
		t.Fatal(result, err)
	}
	recreated, current, err := a.GetContent(ctx, packID, doc.ID)
	if err != nil || current.Revision != 1 || current.ID == latest.ID || recreated.ActiveRevisionID != nil || !strings.Contains(string(current.Payload), `"count":3`) {
		t.Fatal(recreated, current, err)
	}
	if _, err := a.RestoreVCSBackup(ctx, packID, id, VCSBackupRestoreInput{Revision: "latest", CurrentHash: preview.CurrentHash}, "repeat"); !errors.As(err, &de) || de.Code != "vcs_backup_stale" {
		t.Fatal("old witness reused", err)
	}
	applied, err := a.PreviewVCSBackup(ctx, packID, id, "applied")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.RestoreVCSBackup(ctx, packID, id, VCSBackupRestoreInput{Revision: "applied", CurrentHash: applied.CurrentHash}, "restore-applied"); err != nil {
		t.Fatal(err)
	}
	_, current, err = a.GetContent(ctx, packID, doc.ID)
	if err != nil || current.Revision != 2 || current.State != "draft" || !strings.Contains(string(current.Payload), `"count":2`) {
		t.Fatal(current, err)
	}
	page, err = a.ListVCSBackups(ctx, packID, "", "", 30)
	if err != nil || len(page.Items) != 2 {
		t.Fatal("previous workspace not indexed", page, err)
	}
	if _, err := a.SaveContentDraft(ctx, packID, doc.ID, SaveContentDraftInput{IfMatch: 2, Payload: vcsRecipePayload(6)}, "new-edit"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RestoreVCSBackup(ctx, packID, id, VCSBackupRestoreInput{Revision: "latest", CurrentHash: applied.CurrentHash}, "stale-edit"); !errors.As(err, &de) || de.Code != "vcs_backup_stale" {
		t.Fatal(err)
	}
	body, err := a.GetVCSBackupBody(ctx, packID, id)
	if err != nil {
		t.Fatal(err)
	}
	var saved VCSContentFile
	if json.Unmarshal(body, &saved) != nil || saved.Revision.ID != latest.ID || saved.ActiveRevision == nil || saved.ActiveRevision.ID != active.ID {
		t.Fatal("download lost original bytes", string(body))
	}
	if err := os.WriteFile(filepath.Join(a.dataDir, "vcs-backups", vcsBodyHash(body)+".bin"), []byte("corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.PreviewVCSBackup(ctx, packID, id, "latest"); !errors.As(err, &de) || de.Code != "vcs_backup_unavailable" {
		t.Fatal("corrupt backup read", err)
	}
}

func TestVCSBackupConflictUndoPreservesActiveGitAndReplaysExport(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx, dir := context.Background(), t.TempDir()
	if err := a.repo.SetPackInstanceDir(ctx, packID, dir); err != nil {
		t.Fatal(err)
	}
	doc, active, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "conflict", Title: "冲突配方", Payload: vcsRecipePayload(1)}, "create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyContent(ctx, packID, doc.ID, active.ID, "apply"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	head := vcsGit(t, dir, "rev-parse", "HEAD")
	path := "content/" + doc.ID + ".json"
	body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	external := strings.Replace(string(body), `"count": 1`, `"count": 9`, 1)
	vcsWrite(t, dir, path, external)
	conflicts, err := a.PreviewVCSConflicts(ctx, packID)
	if err != nil || len(conflicts.Files) != 1 {
		t.Fatal(conflicts, err)
	}
	f := conflicts.Files[0]
	if _, err := a.ResolveVCSConflicts(ctx, packID, VCSConflictInput{Decisions: []VCSConflictDecision{{Path: path, Choice: "external", DiskHash: f.DiskHash, WorkspaceHash: f.WorkspaceHash}}}, "resolve"); err != nil {
		t.Fatal(err)
	}
	page, err := a.ListVCSBackups(ctx, packID, "冲突配方", "", 30)
	if err != nil || len(page.Items) != 2 {
		t.Fatal(page, err)
	}
	workspaceID := ""
	for _, v := range page.Items {
		if v.Side == "workspace" {
			workspaceID = v.ID
		}
	}
	preview, err := a.PreviewVCSBackup(ctx, packID, workspaceID, "latest")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(preview.File.Before), `"count":9`) || !strings.Contains(string(preview.File.After), `"count":1`) {
		t.Fatal(preview)
	}
	// No checkout/commit is necessary: new DB drafts preserve every old revision.
	if _, err := a.RestoreVCSBackup(ctx, packID, workspaceID, VCSBackupRestoreInput{Revision: "latest", CurrentHash: preview.CurrentHash}, "undo-conflict"); err != nil {
		t.Fatal(err)
	}
	d, current, err := a.GetContent(ctx, packID, doc.ID)
	if err != nil || current.Revision != 3 || d.ActiveRevisionID == nil || *d.ActiveRevisionID != active.ID {
		t.Fatal(d, current, err)
	}
	if _, err := New(db).VCSStatus(ctx, packID); err != nil {
		t.Fatal("API restart export", err)
	}
	if head != vcsGit(t, dir, "rev-parse", "HEAD") {
		t.Fatal("backup restore moved HEAD")
	}
	if bytes, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path))); err != nil || !strings.Contains(string(bytes), `"count": 1`) {
		t.Fatal(string(bytes), err)
	}
	page, err = a.ListVCSBackups(ctx, packID, "", "", 30)
	if err != nil || len(page.Items) != 3 {
		t.Fatal("undo snapshot missing", page, err)
	}
}

func TestVCSBackupQuestRecreateAndUnsupportedRaw(t *testing.T) {
	a, _, packID := p6Fixture(t)
	ctx := context.Background()
	book, _, err := a.SaveQuestDraft(ctx, packID, questBase(), 0, "quest")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.DeleteQuest(ctx, packID, book.QuestBookID, book.Revision, book.ID, "delete-quest"); err != nil {
		t.Fatal(err)
	}
	page, err := a.ListVCSBackups(ctx, packID, "", "", 30)
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	preview, err := a.PreviewVCSBackup(ctx, packID, page.Items[0].ID, "latest")
	if err != nil || !preview.File.Recreate {
		t.Fatal(preview, err)
	}
	if _, err := a.RestoreVCSBackup(ctx, packID, page.Items[0].ID, VCSBackupRestoreInput{Revision: "latest", CurrentHash: preview.CurrentHash}, "restore-quest"); err != nil {
		t.Fatal(err)
	}
	recreated, err := a.GetQuest(ctx, packID)
	if err != nil || recreated.ID != book.QuestBookID || recreated.Revision.ID == book.ID || len(recreated.Revision.Draft.Nodes) != len(questBase().Nodes) {
		t.Fatal(recreated, err)
	}
	raw := []byte("legacy metadata without any body")
	hash, err := blobstore.BackupSnapshot(ctx, filepath.Join(a.dataDir, "vcs-backups"), raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.repo.WithTx(ctx, func(repo *store.Repository) error {
		return repo.RecordVCSResolution(ctx, packID, store.VCSResolution{Format: 1, Token: "unsupported", InstanceKey: "key", Targets: map[string]string{"content/old.json": hash}, Backups: map[string]map[string]string{"content/old.json": {"external": hash, "label": "旧元数据"}}}, "old", a.now().UnixMilli())
	}); err != nil {
		t.Fatal(err)
	}
	page, err = a.ListVCSBackups(ctx, packID, "旧元数据", "", 30)
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	preview, err = a.PreviewVCSBackup(ctx, packID, page.Items[0].ID, "latest")
	if err != nil || preview.File.Supported || preview.Raw != string(raw) {
		t.Fatal(preview, err)
	}
	if body, err := a.GetVCSBackupBody(ctx, packID, page.Items[0].ID); err != nil || string(body) != string(raw) {
		t.Fatal("unsupported raw unavailable", err)
	}
	var de *DomainError
	if _, err := a.RestoreVCSBackup(ctx, packID, page.Items[0].ID, VCSBackupRestoreInput{Revision: "latest", CurrentHash: preview.CurrentHash}, "unsupported"); !errors.As(err, &de) || de.Code != "vcs_backup_unsupported" {
		t.Fatal(err)
	}
}
