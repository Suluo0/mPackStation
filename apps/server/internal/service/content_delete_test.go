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
)

func TestContentDeletionBackupStaleAndAtomicEvidence(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx := context.Background()
	doc, rev, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "delete", Title: "待删除", Payload: vcsRecipePayload(2)}, "create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyContent(ctx, packID, doc.ID, rev.ID, "apply"); err != nil {
		t.Fatal(err)
	}
	latest, err := a.SaveContentDraft(ctx, packID, doc.ID, SaveContentDraftInput{IfMatch: 1, Payload: vcsRecipePayload(3)}, "save")
	if err != nil {
		t.Fatal(err)
	}
	var de *DomainError
	if _, err := a.DeleteContent(ctx, packID, doc.ID, 1, rev.ID, "stale"); !errors.As(err, &de) || de.Code != "content_delete_stale" {
		t.Fatal(err)
	}
	other, err := a.CreatePack(ctx, CreatePackInput{Name: "other", MCVersion: "1.20.1", Loader: "fabric"}, "other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.DeleteContent(ctx, other.ID, doc.ID, 2, latest.ID, "cross"); !IsNotFound(err) {
		t.Fatal("cross-pack deletion", err)
	}
	if _, err := db.Exec(`CREATE TRIGGER refuse_delete_outbox BEFORE INSERT ON outbox_events WHEN NEW.event_type='content.deleted' BEGIN SELECT RAISE(ABORT,'test rollback'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DeleteContent(ctx, packID, doc.ID, 2, latest.ID, "rolled-back"); err == nil {
		t.Fatal("evidence failure ignored")
	}
	if _, current, err := a.GetContent(ctx, packID, doc.ID); err != nil || current.ID != latest.ID {
		t.Fatal("deletion survived rollback", current, err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE request_id='rolled-back'`).Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err := db.Exec(`DROP TRIGGER refuse_delete_outbox`); err != nil {
		t.Fatal(err)
	}
	if result, err := a.DeleteContent(ctx, packID, doc.ID, 2, latest.ID, "delete"); err != nil || result.DeletedID != doc.ID || !result.ExportPending {
		t.Fatal(result, err)
	}
	if _, _, err := a.GetContent(ctx, packID, doc.ID); !IsNotFound(err) {
		t.Fatal("not deleted", err)
	}
	var raw string
	if err := db.QueryRow(`SELECT detail FROM audit_events WHERE request_id='delete' AND action='content.delete'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		Backup string `json:"backup"`
	}
	if err := json.Unmarshal([]byte(raw), &receipt); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(a.dataDir, "vcs-backups", receipt.Backup+".bin"))
	var saved VCSContentFile
	if err != nil || json.Unmarshal(body, &saved) != nil || saved.Revision.ID != latest.ID || saved.ActiveRevision == nil || saved.ActiveRevision.ID != rev.ID {
		t.Fatal("latest/active backup", string(body), err)
	}
	if _, err := a.DeleteContent(ctx, packID, doc.ID, 2, latest.ID, "repeat"); !IsNotFound(err) {
		t.Fatal("repeated deletion", err)
	}
}

func TestContentDeletionRefusesBackupFailure(t *testing.T) {
	a, _, packID := p6Fixture(t)
	ctx := context.Background()
	doc, rev, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "backup", Title: "备份失败", Payload: vcsRecipePayload(1)}, "create")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.dataDir, "vcs-backups"), []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	var de *DomainError
	if _, err := a.DeleteContent(ctx, packID, doc.ID, 1, rev.ID, "delete"); !errors.As(err, &de) || de.Code != "content_backup_failed" {
		t.Fatal(err)
	}
	if _, _, err := a.GetContent(ctx, packID, doc.ID); err != nil {
		t.Fatal("backup failure removed content", err)
	}
}

func TestContentDeletionExternalFileConflictCanBeExplicitlyDeleted(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx, dir := context.Background(), t.TempDir()
	if err := a.repo.SetPackInstanceDir(ctx, packID, dir); err != nil {
		t.Fatal(err)
	}
	doc, rev, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "external", Title: "外部修改", Payload: vcsRecipePayload(1)}, "create")
	if err != nil {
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
	if _, err := a.DeleteContent(ctx, packID, doc.ID, 1, rev.ID, "delete"); err != nil {
		t.Fatal(err)
	}
	var de *DomainError
	if _, err := a.VCSStatus(ctx, packID); !errors.As(err, &de) || de.Code != "vcs_external_changes" {
		t.Fatal(err)
	}
	preview, err := a.PreviewVCSConflicts(ctx, packID)
	if err != nil || len(preview.Files) != 1 || preview.Files[0].WorkspaceHash != "" || preview.Files[0].CanImport || preview.Files[0].External != external {
		t.Fatal(preview, err)
	}
	f := preview.Files[0]
	if _, err := a.ResolveVCSConflicts(ctx, packID, VCSConflictInput{Decisions: []VCSConflictDecision{{Path: path, Choice: "workspace", DiskHash: f.DiskHash, WorkspaceHash: ""}}}, "approve-delete"); err != nil {
		t.Fatal(err)
	}
	// Exit between durable approval and export: a new API resumes the removal.
	if status, err := New(db).VCSStatus(ctx, packID); err != nil || len(status.Changes) != 1 || !strings.Contains(status.Changes[0].Status, "D") {
		t.Fatal(status, err)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(path))); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	hash := vcsBodyHash([]byte(external))
	if body, exists, err := blobstore.ReadSnapshot(ctx, filepath.Join(a.dataDir, "vcs-backups"), hash+".bin"); err != nil || !exists || string(body) != external {
		t.Fatal("external backup", exists, err)
	}
	if head != vcsGit(t, dir, "rev-parse", "HEAD") {
		t.Fatal("deletion moved HEAD")
	}
}
