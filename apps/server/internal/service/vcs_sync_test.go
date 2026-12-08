package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func vcsRecipePayload(count int) []byte {
	return []byte(fmt.Sprintf(`{"schema_version":1,"type":"shapeless","input":[{"item":"minecraft:iron_ingot"}],"output":{"item":"minecraft:iron_nugget","count":%d}}`, count))
}

func TestVCSSyncProtectsExternalEditDeletionAndUnrelatedStaging(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	ctx := context.Background()
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	before := vcsGit(t, dir, "rev-parse", "HEAD")
	original, err := os.ReadFile(filepath.Join(dir, packLogFile))
	if err != nil {
		t.Fatal(err)
	}
	vcsWrite(t, dir, packLogFile, "external editor content")
	vcsWrite(t, dir, "unrelated.txt", "keep staging")
	vcsGit(t, dir, "add", "--", "unrelated.txt")
	vcsWrite(t, dir, "selected.txt", "new")
	assertConflict := func(err error) {
		t.Helper()
		var de *DomainError
		if !errors.As(err, &de) || de.Code != "vcs_external_changes" || de.Status != 409 || !strings.Contains(de.Message, packLogFile) {
			t.Fatalf("wrong conflict: %v", err)
		}
	}
	_, err = a.VCSStatus(ctx, packID)
	assertConflict(err)
	_, err = a.VCSCommitAll(ctx, packID, "must not commit", []string{"selected.txt"})
	assertConflict(err)
	if got, _ := os.ReadFile(filepath.Join(dir, packLogFile)); string(got) != "external editor content" {
		t.Fatal("status/commit overwrote external file")
	}
	if vcsGit(t, dir, "rev-parse", "HEAD") != before || strings.TrimSpace(vcsGit(t, dir, "diff", "--cached", "--name-only")) != "unrelated.txt" {
		t.Fatal("conflict changed HEAD or index")
	}
	if err := os.Remove(filepath.Join(dir, packLogFile)); err != nil {
		t.Fatal(err)
	}
	_, err = a.VCSStatus(ctx, packID)
	assertConflict(err)
	if _, err := os.Stat(filepath.Join(dir, packLogFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("refresh resurrected external deletion")
	}
	// Returning the file to its last synchronized bytes resolves the conflict.
	vcsWrite(t, dir, packLogFile, string(original))
	if _, err := a.VCSStatus(ctx, packID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(vcsGit(t, dir, "status", "--porcelain=v1", "--untracked-files=all"), "vcs-export") {
		t.Fatal("private synchronization metadata leaked into instance Git")
	}
}

func TestVCSCommitExportsLatestSaveAndProtectsHistoryCheckoutAfterRestart(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx, dir := context.Background(), t.TempDir()
	if err := a.repo.SetPackInstanceDir(ctx, packID, dir); err != nil {
		t.Fatal(err)
	}
	doc, rev, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "latest", Title: "最新正文", Payload: vcsRecipePayload(1)}, "vcs-latest")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	path := "content/" + doc.ID + ".json"
	rev, err = a.SaveContentDraft(ctx, packID, doc.ID, SaveContentDraftInput{IfMatch: rev.Revision, Payload: vcsRecipePayload(2)}, "vcs-second")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSStatus(ctx, packID); err != nil {
		t.Fatal(err)
	}
	rev, err = a.SaveContentDraft(ctx, packID, doc.ID, SaveContentDraftInput{IfMatch: rev.Revision, Payload: vcsRecipePayload(3)}, "vcs-third")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSCommitAll(ctx, packID, "提交最后一次保存", []string{path}); err != nil {
		t.Fatal(err)
	}
	committed := vcsGit(t, dir, "show", "HEAD:"+path)
	if !strings.Contains(committed, `"count": 3`) || !strings.Contains(committed, rev.ID) {
		t.Fatalf("commit contains stale snapshot: %s", committed)
	}
	before := vcsGit(t, dir, "rev-parse", "HEAD")
	vcsGit(t, dir, "checkout", "HEAD~1", "--", path)
	checkedOut, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	// A fresh API must load the persisted baseline, not rely on in-memory hashes.
	restarted := New(db)
	_, err = restarted.VCSStatus(ctx, packID)
	var de *DomainError
	if !errors.As(err, &de) || de.Code != "vcs_external_changes" {
		t.Fatalf("history checkout overwritten after restart: %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
	if string(after) != string(checkedOut) || vcsGit(t, dir, "rev-parse", "HEAD") != before {
		t.Fatal("status overwrote checkout or moved HEAD")
	}
	_, current, err := restarted.GetContent(ctx, packID, doc.ID)
	if err != nil || current.ID != rev.ID {
		t.Fatal("status imported external history without an explicit restore")
	}
}

func TestVCSSyncFirstAdoptionProtectsExistingSnapshot(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	vcsWrite(t, dir, packLogFile, `{"format":1,"name":"legacy user file"}`)
	_, err := a.VCSStatus(context.Background(), packID)
	var de *DomainError
	if !errors.As(err, &de) || de.Code != "vcs_external_changes" {
		t.Fatalf("existing legacy file silently replaced: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, packLogFile)); !strings.Contains(string(got), "legacy user file") {
		t.Fatal("legacy bytes lost")
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitignore")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("preflight failure still wrote ignore file")
	}
}
