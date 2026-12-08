package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestVCSRecreateDeletedContentAndQuestAfterCommittedDeletion(t *testing.T) {
	recreateDeletedContentAndQuest(t, t.TempDir(), "unrelated.txt")
}

func TestVCSRecreateLongWorktree(t *testing.T) {
	// Real paths fit, but the older revision/path probe exceeded MAX_PATH.
	recreateDeletedContentAndQuest(t, vcsRecreateWorktree(t, 190), "unrelated.txt")
}

func TestVCSRecreateWithStagedFileBeyondWindowsPhysicalPathLimit(t *testing.T) {
	dir := vcsRecreateWorktree(t, 190)
	unrelated := strings.Repeat("long", 24) + ".txt"
	physical := filepath.Join(dir, filepath.FromSlash(unrelated))
	if len(physical) <= 260 {
		t.Fatalf("fixture must stage a physical path beyond MAX_PATH: %s", physical)
	}
	recreateDeletedContentAndQuest(t, dir, unrelated)
	config, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil || strings.Contains(strings.ToLower(string(config)), "longpaths") {
		t.Fatalf("long-path support must not write repository Git config: %v", err)
	}
}

func TestVCSInitReportsWindowsGitPhysicalPathRejection(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Git for Windows physical path handling")
	}
	dir := vcsRecreateWorktree(t, 210)
	a, _, packID := p6Fixture(t)
	if err := a.repo.SetPackInstanceDir(t.Context(), packID, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(t.Context(), packID); err != nil {
		var domain *DomainError
		if !errors.As(err, &domain) || domain.Code != "vcs_git_path_unavailable" ||
			!strings.Contains(domain.Message, "更短的路径") {
			t.Fatalf("Git path rejection must explain recovery: %v", err)
		}
		if _, err = os.Stat(filepath.Join(dir, packLogFile)); err != nil {
			t.Fatalf("Git failure must retain the materialized pack: %v", err)
		}
		t.Log(domain)
		return
	}
	// Newer Git backends may support this object directory.
	vcsGit(t, dir, "cat-file", "-t", "HEAD")
}

func vcsRecreateWorktree(t *testing.T, minLength int) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, strings.Repeat("x", max(1, minLength-len(root)-1)))
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func recreateDeletedContentAndQuest(t *testing.T, dir, unrelated string) {
	t.Helper()
	a, db, packID := p6Fixture(t)
	ctx := context.Background()
	if err := a.repo.SetPackInstanceDir(ctx, packID, dir); err != nil {
		t.Fatal(err)
	}
	doc, rev, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "deleted", Title: "已删除配方", Payload: vcsRecipePayload(2)}, "create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyContent(ctx, packID, doc.ID, rev.ID, "apply"); err != nil {
		t.Fatal(err)
	}
	quest, _, err := a.SaveQuestDraft(ctx, packID, questBase(), 0, "quest")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyQuest(ctx, packID, "quest-apply"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	source := strings.TrimSpace(vcsGit(t, dir, "rev-parse", "HEAD"))
	path := "content/" + doc.ID + ".json"
	// Exercise actual product deletion and synchronization, never a shared instance.
	if _, err := a.DeleteContent(ctx, packID, doc.ID, rev.Revision, rev.ID, "delete-content"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DeleteQuest(ctx, packID, quest.QuestBookID, quest.Revision, quest.ID, "delete-quest"); err != nil {
		t.Fatal(err)
	}
	deleted, err := a.VCSStatus(ctx, packID)
	if err != nil || len(deleted.Changes) != 2 {
		t.Fatal("deletion not exported", deleted, err)
	}
	if _, err := a.VCSCommitAll(ctx, packID, "删除内容", []string{path, "quests/book.json"}); err != nil {
		t.Fatal(err)
	}
	vcsWrite(t, dir, unrelated, "preserve staging")
	vcsGit(t, dir, "add", "--", unrelated)
	head := vcsGit(t, dir, "rev-parse", "HEAD")
	index := vcsGit(t, dir, "diff", "--cached", "--name-only")
	staged := vcsGit(t, dir, "ls-files", "--stage", "--", unrelated)
	preview, err := a.PreviewVCSRestore(ctx, packID, source)
	if err != nil {
		t.Fatal(err)
	}
	matched := 0
	for _, f := range preview.Files {
		if f.Path == path || f.Path == "quests/book.json" {
			matched++
			if !f.Recreate || !f.Supported || f.CurrentRevision != 0 || string(f.Before) != "null" {
				t.Fatal("missing preview", f)
			}
		}
	}
	if matched != 2 {
		t.Fatal("missing recreation candidates", preview)
	}
	in := VCSRestoreInput{Commit: source, Paths: []string{path, "quests/book.json"}, ExpectedRevisions: map[string]int{path: 0, "quests/book.json": 1}}
	var de *DomainError
	if _, err := a.RestoreVCS(ctx, packID, in, "recreate-failed"); !errors.As(err, &de) || de.Code != "vcs_restore_stale" {
		t.Fatal(err)
	}
	if _, _, err := a.GetContent(ctx, packID, doc.ID); !IsNotFound(err) {
		t.Fatal("first recreated document survived rollback", err)
	}
	var receipts int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE request_id='recreate-failed'`).Scan(&receipts); err != nil || receipts != 0 {
		t.Fatal("failed batch approval leaked", receipts, err)
	}
	in.ExpectedRevisions["quests/book.json"] = 0
	if _, err := a.RestoreVCS(ctx, packID, in, "recreate"); err != nil {
		t.Fatal(err)
	}
	recreated, current, err := a.GetContent(ctx, packID, doc.ID)
	if err != nil || current.Revision != 1 || current.ID == rev.ID || current.State != "draft" || recreated.ActiveRevisionID != nil || recreated.Slug != doc.Slug || !strings.Contains(string(current.Payload), `"count":2`) {
		t.Fatal(recreated, current, err)
	}
	if _, err := a.DeleteContent(ctx, packID, doc.ID, rev.Revision, rev.ID, "old-delete"); !errors.As(err, &de) || de.Code != "content_delete_stale" {
		t.Fatal("old dialog deleted recreated document", err)
	}
	recreatedQuest, err := a.GetQuest(ctx, packID)
	if err != nil || recreatedQuest.ID != quest.QuestBookID || recreatedQuest.Revision.ID == quest.ID || recreatedQuest.ActiveRevisionID != nil || recreatedQuest.Revision.Revision != 1 || len(recreatedQuest.Revision.Draft.Nodes) != len(questBase().Nodes) {
		t.Fatal(recreatedQuest, err)
	}
	if _, err := a.DeleteQuest(ctx, packID, quest.QuestBookID, quest.Revision, quest.ID, "old-quest-delete"); !errors.As(err, &de) || de.Code != "content_delete_stale" {
		t.Fatal("old dialog deleted recreated quest", err)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(path))); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("restore wrote files before status")
	}
	restarted := New(db)
	status, err := restarted.VCSStatus(ctx, packID)
	if err != nil {
		t.Fatal("recreation export not recovered", err)
	}
	if len(status.Changes) != 3 || vcsGit(t, dir, "rev-parse", "HEAD") != head || vcsGit(t, dir, "diff", "--cached", "--name-only") != index {
		t.Fatal("recreation changed Git staging/HEAD", status)
	}
	if vcsGit(t, dir, "ls-files", "--stage", "--", unrelated) != staged {
		t.Fatal("recreation changed the unrelated staged blob")
	}
	if body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(unrelated))); err != nil || string(body) != "preserve staging" {
		t.Fatalf("recreation changed the unrelated file: %q, %v", body, err)
	}
	if body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path))); err != nil || !strings.Contains(string(body), current.ID) {
		t.Fatal("missing recreated snapshot", err)
	}
	if _, err := restarted.RestoreVCS(ctx, packID, in, "repeat"); err == nil {
		t.Fatal("repeated stale recreation accepted")
	}
}

func TestVCSRecreateDoesNotClaimOccupiedSlugOrQuestID(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx, dir := context.Background(), t.TempDir()
	if err := a.repo.SetPackInstanceDir(ctx, packID, dir); err != nil {
		t.Fatal(err)
	}
	doc, _, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "occupied", Title: "旧配方", Payload: vcsRecipePayload(1)}, "create")
	if err != nil {
		t.Fatal(err)
	}
	quest, _, err := a.SaveQuestDraft(ctx, packID, questBase(), 0, "quest")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	source := strings.TrimSpace(vcsGit(t, dir, "rev-parse", "HEAD"))
	path := "content/" + doc.ID + ".json"
	if _, err := db.Exec(`DELETE FROM content_documents WHERE id=?`, doc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM quest_books WHERE pack_id=?`, packID); err != nil {
		t.Fatal(err)
	}
	other, err := a.CreatePack(ctx, CreatePackInput{Name: "其他包", MCVersion: "1.20.1", Loader: "fabric"}, "other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO quest_books(id,pack_id,created_at,updated_at) VALUES(?,?,1,1)`, quest.QuestBookID, other.ID); err != nil {
		t.Fatal(err)
	}
	newDoc, _, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: doc.Slug, Title: "新配方", Payload: vcsRecipePayload(3)}, "new")
	if err != nil {
		t.Fatal(err)
	}
	preview, err := a.PreviewVCSRestore(ctx, packID, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range preview.Files {
		if f.Path == path || f.Path == "quests/book.json" {
			if f.Supported || f.Recreate || f.Reason == "" {
				t.Fatal("occupied identity supported", f)
			}
		}
	}
	if _, err := a.RestoreVCS(ctx, packID, VCSRestoreInput{Commit: source, Paths: []string{path}, ExpectedRevisions: map[string]int{path: 0}}, "reject"); err == nil {
		t.Fatal("claimed existing slug")
	}
	_, current, err := a.GetContent(ctx, packID, newDoc.ID)
	if err != nil || !strings.Contains(string(current.Payload), `"count":3`) {
		t.Fatal("new document changed", current, err)
	}
}
