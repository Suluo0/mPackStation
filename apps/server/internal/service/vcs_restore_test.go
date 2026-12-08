package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVCSRestoreDraftsAtomicAndRestartExport(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx, dir := context.Background(), t.TempDir()
	if err := a.repo.SetPackInstanceDir(ctx, packID, dir); err != nil {
		t.Fatal(err)
	}
	doc, revision, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "restore", Title: "历史配方", Payload: vcsRecipePayload(1)}, "restore-create")
	if err != nil {
		t.Fatal(err)
	}
	quest, _, err := a.SaveQuestDraft(ctx, packID, questBase(), 0, "restore-quest")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	commit := strings.TrimSpace(vcsGit(t, dir, "rev-parse", "HEAD"))
	path := "content/" + doc.ID + ".json"
	revision, err = a.SaveContentDraft(ctx, packID, doc.ID, SaveContentDraftInput{IfMatch: revision.Revision, Payload: vcsRecipePayload(2)}, "restore-latest")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyContent(ctx, packID, doc.ID, revision.ID, "restore-apply"); err != nil {
		t.Fatal(err)
	}
	changedQuest := questBase()
	changedQuest.Nodes[0].Title = "最新节点"
	quest, _, err = a.SaveQuestDraft(ctx, packID, changedQuest, quest.Revision, "restore-quest-latest")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyQuest(ctx, packID, "restore-quest-apply"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSStatus(ctx, packID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSCommitAll(ctx, packID, "最新配方与任务书", []string{path, "quests/book.json"}); err != nil {
		t.Fatal(err)
	}
	vcsWrite(t, dir, "unrelated.txt", "retain staging")
	vcsGit(t, dir, "add", "--", "unrelated.txt")
	head := vcsGit(t, dir, "rev-parse", "HEAD")
	index := vcsGit(t, dir, "diff", "--cached", "--name-only")
	beforeFile, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
	preview, err := a.PreviewVCSRestore(ctx, packID, commit)
	if err != nil || len(preview.Files) != 3 {
		t.Fatalf("preview %#v %v", preview, err)
	}
	for _, file := range preview.Files {
		if file.Path == path && (!file.Supported || !file.Changed || file.CurrentRevision != 2 || !strings.Contains(string(file.After), `"count":1`)) {
			t.Fatalf("content preview %#v", file)
		}
		if file.Path == "pack-log.json" && (!file.Supported || len(file.CurrentHash) != 64 || file.Before == nil || file.After == nil) {
			t.Fatal("dependency restore preview lacks support or witness")
		}
	}
	afterPreview, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
	if string(afterPreview) != string(beforeFile) || vcsGit(t, dir, "rev-parse", "HEAD") != head || vcsGit(t, dir, "diff", "--cached", "--name-only") != index {
		t.Fatal("preview changed Git/files")
	}
	input := VCSRestoreInput{Commit: commit, Paths: []string{path, "quests/book.json"}, ExpectedRevisions: map[string]int{path: 2, "quests/book.json": 0}}
	_, err = a.RestoreVCS(ctx, packID, input, "restore-stale")
	var de *DomainError
	if !errors.As(err, &de) || de.Code != "vcs_restore_stale" {
		t.Fatalf("second-file stale not rejected: %v", err)
	}
	_, current, err := a.GetContent(ctx, packID, doc.ID)
	if err != nil || current.Revision != 2 {
		t.Fatal("first file survived failed batch")
	}
	var evidence int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE request_id='restore-stale'`).Scan(&evidence); err != nil || evidence != 0 {
		t.Fatalf("failed batch evidence leaked: %d %v", evidence, err)
	}
	input.ExpectedRevisions["quests/book.json"] = 2
	result, err := a.RestoreVCS(ctx, packID, input, "restore-success")
	if err != nil || len(result.RestoredPaths) != 2 || !result.ExportPending {
		t.Fatalf("restore %#v %v", result, err)
	}
	restoredDoc, current, err := a.GetContent(ctx, packID, doc.ID)
	if err != nil || current.Revision != 3 || current.State != "draft" || !strings.Contains(string(current.Payload), `"count":1`) || restoredDoc.ActiveRevisionID == nil || *restoredDoc.ActiveRevisionID != revision.ID {
		t.Fatalf("restored content %#v %#v %v", restoredDoc, current, err)
	}
	restoredQuest, err := a.GetQuest(ctx, packID)
	if err != nil || restoredQuest.Revision.Revision != 3 || restoredQuest.Revision.Draft.Nodes[0].Title == "最新节点" || restoredQuest.ActiveRevisionID == nil || *restoredQuest.ActiveRevisionID != quest.ID {
		t.Fatalf("restored quest %#v %v", restoredQuest, err)
	}
	if vcsGit(t, dir, "rev-parse", "HEAD") != head || vcsGit(t, dir, "diff", "--cached", "--name-only") != index {
		t.Fatal("restore changed HEAD or unrelated index")
	}
	// Recreate the API before export: successful DB restore still materializes.
	restarted := New(db)
	status, err := restarted.VCSStatus(ctx, packID)
	if err != nil || len(status.Changes) != 3 {
		t.Fatalf("restart export %#v %v", status, err)
	}
	body, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
	var exported VCSContentFile
	if json.Unmarshal(body, &exported) != nil || exported.Revision.Revision != 3 || !strings.Contains(string(exported.Revision.Payload), `"count": 1`) {
		t.Fatalf("export lost restore: %s", body)
	}
	if vcsGit(t, dir, "diff", "--cached", "--name-only") != index {
		t.Fatal("export changed unrelated staging")
	}
}

func TestVCSRestoreRejectsUnsafeUnknownAndDirtyRequests(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	ctx := context.Background()
	doc, rev, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "reject", Title: "拒绝路径", Payload: vcsRecipePayload(1)}, "reject-create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	commit := strings.TrimSpace(vcsGit(t, dir, "rev-parse", "HEAD"))
	path := "content/" + doc.ID + ".json"
	for _, hash := range []string{"HEAD", "--help", "../outside", strings.Repeat("f", 40), strings.TrimSpace(vcsGit(t, dir, "rev-parse", "HEAD^{tree}"))} {
		if _, err := a.PreviewVCSRestore(ctx, packID, hash); err == nil {
			t.Fatalf("invalid/unavailable/noncommit accepted: %q", hash)
		}
	}
	for _, input := range []VCSRestoreInput{
		{Commit: commit},
		{Commit: commit, Paths: []string{"pack-log.json"}, ExpectedRevisions: map[string]int{"pack-log.json": 1}},
		{Commit: commit, Paths: []string{"../outside"}},
		{Commit: commit, Paths: []string{path}},
	} {
		if _, err := a.RestoreVCS(ctx, packID, input, "reject"); err == nil {
			t.Fatalf("invalid input accepted: %#v", input)
		}
	}
	if _, err := a.SaveContentDraft(ctx, packID, doc.ID, SaveContentDraftInput{IfMatch: rev.Revision, Payload: vcsRecipePayload(2)}, "reject-dirty"); err != nil {
		t.Fatal(err)
	}
	_, err = a.RestoreVCS(ctx, packID, VCSRestoreInput{Commit: commit, Paths: []string{path}, ExpectedRevisions: map[string]int{path: 2}}, "reject-dirty-restore")
	var de *DomainError
	if !errors.As(err, &de) || de.Code != "vcs_restore_dirty" {
		t.Fatalf("uncommitted draft restore accepted: %v", err)
	}
	_, current, err := a.GetContent(ctx, packID, doc.ID)
	if err != nil || current.Revision != 2 {
		t.Fatal("rejected restore changed DB")
	}
}
