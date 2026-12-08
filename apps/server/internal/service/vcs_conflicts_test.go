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

func vcsConflictDecision(f VCSConflict, choice string) VCSConflictDecision {
	return VCSConflictDecision{Path: f.Path, Choice: choice, DiskHash: f.DiskHash, WorkspaceHash: f.WorkspaceHash}
}
func vcsExternalRecipe(t *testing.T, dir, path string, count int) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	var file VCSContentFile
	if err := json.Unmarshal(body, &file); err != nil {
		t.Fatal(err)
	}
	file.Revision.Payload = vcsRecipePayload(count)
	body, err = json.MarshalIndent(file, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	vcsWrite(t, dir, path, string(body))
	return body
}

func TestVCSConflictsImportBackupAndRestart(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx, dir := context.Background(), t.TempDir()
	if err := a.repo.SetPackInstanceDir(ctx, packID, dir); err != nil {
		t.Fatal(err)
	}
	doc, rev, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "conflict", Title: "冲突配方", Payload: vcsRecipePayload(1)}, "create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyContent(ctx, packID, doc.ID, rev.ID, "apply"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	path := "content/" + doc.ID + ".json"
	original, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
	external := vcsExternalRecipe(t, dir, path, 3)
	vcsWrite(t, dir, "unrelated.txt", "staged")
	vcsGit(t, dir, "add", "--", "unrelated.txt")
	head := vcsGit(t, dir, "rev-parse", "HEAD")
	index := vcsGit(t, dir, "diff", "--cached", "--name-only")
	preview, err := a.PreviewVCSConflicts(ctx, packID)
	if err != nil || len(preview.Files) != 1 || !preview.Files[0].CanImport {
		t.Fatal(preview, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path))); string(b) != string(external) {
		t.Fatal("preview mutated file")
	}
	input := VCSConflictInput{Decisions: []VCSConflictDecision{vcsConflictDecision(preview.Files[0], "external")}}
	result, err := a.ResolveVCSConflicts(ctx, packID, input, "resolve")
	if err != nil || len(result.ImportedPaths) != 1 || !result.ExportPending {
		t.Fatal(result, err)
	}
	currentDoc, current, err := a.GetContent(ctx, packID, doc.ID)
	if err != nil || current.Revision != 2 || !strings.Contains(string(current.Payload), `"count":3`) || currentDoc.ActiveRevisionID == nil || *currentDoc.ActiveRevisionID != rev.ID {
		t.Fatal(currentDoc, current, err)
	}
	pending, err := a.repo.PendingVCSResolutions(ctx, packID, vcsSnapshotKey(packID, dir))
	if err != nil || len(pending) != 1 {
		t.Fatal(pending, err)
	}
	for label, want := range map[string][]byte{"workspace": original, "external": external} {
		hash := pending[0].Backups[path][label]
		b, err := os.ReadFile(filepath.Join(a.dataDir, "vcs-backups", hash+".bin"))
		if err != nil || string(b) != string(want) {
			t.Fatal("backup mismatch", label, err)
		}
	}
	// Repeating confirmation before export must not append a duplicate draft.
	if _, err := a.ResolveVCSConflicts(ctx, packID, input, "repeat"); err == nil {
		t.Fatal("repeated approval accepted")
	}
	restarted := New(db)
	if _, err := restarted.VCSStatus(ctx, packID); err != nil {
		t.Fatal("recovery failed", err)
	}
	if pending, err := restarted.repo.PendingVCSResolutions(ctx, packID, vcsSnapshotKey(packID, dir)); err != nil || len(pending) != 0 {
		t.Fatal("approval not finished", pending, err)
	}
	if _, err := restarted.VCSStatus(ctx, packID); err != nil {
		t.Fatal(err)
	}
	_, current, err = restarted.GetContent(ctx, packID, doc.ID)
	if err != nil || current.Revision != 2 {
		t.Fatal("recovery duplicated draft", current, err)
	}
	if vcsGit(t, dir, "rev-parse", "HEAD") != head || vcsGit(t, dir, "diff", "--cached", "--name-only") != index {
		t.Fatal("decision moved Git HEAD/index")
	}
}

func TestVCSConflictsRejectStaleAndProtectSecondExternalEdit(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx, dir := context.Background(), t.TempDir()
	a.repo.SetPackInstanceDir(ctx, packID, dir)
	doc, _, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "stale", Title: "过期预览", Payload: vcsRecipePayload(1)}, "create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	path := "content/" + doc.ID + ".json"
	vcsExternalRecipe(t, dir, path, 2)
	preview, err := a.PreviewVCSConflicts(ctx, packID)
	if err != nil {
		t.Fatal(err)
	}
	input := VCSConflictInput{Decisions: []VCSConflictDecision{vcsConflictDecision(preview.Files[0], "external")}}
	vcsExternalRecipe(t, dir, path, 3)
	var de *DomainError
	if _, err := a.ResolveVCSConflicts(ctx, packID, input, "stale"); !errors.As(err, &de) || de.Code != "vcs_resolution_stale" {
		t.Fatal(err)
	}
	preview, err = a.PreviewVCSConflicts(ctx, packID)
	if err != nil {
		t.Fatal(err)
	}
	input.Decisions[0] = vcsConflictDecision(preview.Files[0], "external")
	if _, err := a.ResolveVCSConflicts(ctx, packID, input, "approved"); err != nil {
		t.Fatal(err)
	}
	newer := vcsExternalRecipe(t, dir, path, 4)
	restarted := New(db)
	if _, err := restarted.VCSStatus(ctx, packID); !errors.As(err, &de) || de.Code != "vcs_external_changes" {
		t.Fatal("newer edit not protected", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path))); string(b) != string(newer) {
		t.Fatal("newer edit overwritten")
	}
	_, current, err := restarted.GetContent(ctx, packID, doc.ID)
	if err != nil || current.Revision != 2 || !strings.Contains(string(current.Payload), `"count":3`) {
		t.Fatal("approved external draft lost", current, err)
	}
	preview, err = restarted.PreviewVCSConflicts(ctx, packID)
	if err != nil || len(preview.Files) != 1 {
		t.Fatal(preview, err)
	}
	if _, err := restarted.ResolveVCSConflicts(ctx, packID, VCSConflictInput{Decisions: []VCSConflictDecision{vcsConflictDecision(preview.Files[0], "workspace")}}, "latest-choice"); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.VCSStatus(ctx, packID); err != nil {
		t.Fatal(err)
	}
}

func TestVCSConflictsLegacyDeletionAndWorkspaceStale(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	ctx := context.Background()
	vcsWrite(t, dir, packLogFile, `{"format":1,"name":"legacy"}`)
	preview, err := a.PreviewVCSConflicts(ctx, packID)
	if err != nil || len(preview.Files) != 1 || preview.Files[0].CanImport {
		t.Fatal(preview, err)
	}
	if _, err := a.ResolveVCSConflicts(ctx, packID, VCSConflictInput{Decisions: []VCSConflictDecision{vcsConflictDecision(preview.Files[0], "external")}}, "unsupported"); err == nil {
		t.Fatal("legacy manifest imported")
	}
	if _, err := a.ResolveVCSConflicts(ctx, packID, VCSConflictInput{Decisions: []VCSConflictDecision{vcsConflictDecision(preview.Files[0], "workspace")}}, "legacy"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSStatus(ctx, packID); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, packLogFile)); err != nil {
		t.Fatal(err)
	}
	preview, err = a.PreviewVCSConflicts(ctx, packID)
	if err != nil || len(preview.Files) != 1 || preview.Files[0].DiskExists {
		t.Fatal(preview, err)
	}
	if _, err := a.ResolveVCSConflicts(ctx, packID, VCSConflictInput{Decisions: []VCSConflictDecision{vcsConflictDecision(preview.Files[0], "workspace")}}, "recreate"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSStatus(ctx, packID); err != nil {
		t.Fatal(err)
	}
	doc, rev, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "workspace-stale", Title: "工作台变化", Payload: vcsRecipePayload(1)}, "create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSStatus(ctx, packID); err != nil {
		t.Fatal(err)
	}
	path := "content/" + doc.ID + ".json"
	vcsExternalRecipe(t, dir, path, 2)
	preview, err = a.PreviewVCSConflicts(ctx, packID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveContentDraft(ctx, packID, doc.ID, SaveContentDraftInput{IfMatch: rev.Revision, Payload: vcsRecipePayload(3)}, "save"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ResolveVCSConflicts(ctx, packID, VCSConflictInput{Decisions: []VCSConflictDecision{vcsConflictDecision(preview.Files[0], "workspace")}}, "stale-workspace"); err == nil {
		t.Fatal("workspace stale accepted")
	}
}

func TestVCSConflictsBatchRollbackOnSQLFailure(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx, dir := context.Background(), t.TempDir()
	a.repo.SetPackInstanceDir(ctx, packID, dir)
	doc1, _, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "first", Title: "第一份", Payload: vcsRecipePayload(1)}, "create1")
	if err != nil {
		t.Fatal(err)
	}
	doc2, _, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "second", Title: "第二份", Payload: vcsRecipePayload(1)}, "create2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	p1, p2 := "content/"+doc1.ID+".json", "content/"+doc2.ID+".json"
	vcsExternalRecipe(t, dir, p1, 2)
	vcsExternalRecipe(t, dir, p2, 2)
	preview, err := a.PreviewVCSConflicts(ctx, packID)
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]VCSConflict{}
	for _, f := range preview.Files {
		byPath[f.Path] = f
	}
	// The ID is internal fixture data. Force a failure after the first insertion.
	if _, err := db.Exec(`CREATE TRIGGER reject_second_restore BEFORE INSERT ON content_revisions WHEN NEW.document_id='` + doc2.ID + `' BEGIN SELECT RAISE(ABORT,'test restore failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ResolveVCSConflicts(ctx, packID, VCSConflictInput{Decisions: []VCSConflictDecision{vcsConflictDecision(byPath[p1], "external"), vcsConflictDecision(byPath[p2], "external")}}, "rollback"); err == nil {
		t.Fatal("SQL failure accepted")
	}
	_, current, err := a.GetContent(ctx, packID, doc1.ID)
	if err != nil || current.Revision != 1 {
		t.Fatal("first draft escaped rollback", current, err)
	}
	var evidence int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE request_id='rollback'`).Scan(&evidence); err != nil || evidence != 0 {
		t.Fatal("approval escaped rollback", evidence, err)
	}
	if _, err := a.VCSStatus(ctx, packID); err == nil {
		t.Fatal("failed batch authorized overwrite")
	}
}

func TestVCSConflictsQuestDraftImportAndInvalidIdentity(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	ctx := context.Background()
	if _, _, err := a.SaveQuestDraft(ctx, packID, questBase(), 0, "quest"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "quests/book.json"))
	if err != nil {
		t.Fatal(err)
	}
	var snapshot VCSQuestFile
	if err := json.Unmarshal(body, &snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot.Book.Revision.Draft.Nodes[0].Title = "外部剧情节点"
	body, _ = json.Marshal(snapshot)
	vcsWrite(t, dir, "quests/book.json", string(body))
	preview, err := a.PreviewVCSConflicts(ctx, packID)
	if err != nil || len(preview.Files) != 1 || !preview.Files[0].CanImport {
		t.Fatal(preview, err)
	}
	if _, err := a.ResolveVCSConflicts(ctx, packID, VCSConflictInput{Decisions: []VCSConflictDecision{vcsConflictDecision(preview.Files[0], "external")}}, "quest-import"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSStatus(ctx, packID); err != nil {
		t.Fatal(err)
	}
	current, err := a.GetQuest(ctx, packID)
	if err != nil || current.Revision.Revision != 2 || current.Revision.Draft.Nodes[0].Title != "外部剧情节点" {
		t.Fatal(current, err)
	}
	snapshot.Book.PackID = "other-pack"
	body, _ = json.Marshal(snapshot)
	vcsWrite(t, dir, "quests/book.json", string(body))
	preview, err = a.PreviewVCSConflicts(ctx, packID)
	if err != nil || len(preview.Files) != 1 || preview.Files[0].CanImport {
		t.Fatal("cross-pack import allowed", preview, err)
	}
}

func TestVCSConflictsSubsetAndInstanceIsolation(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	ctx := context.Background()
	doc, _, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "subset", Title: "分批处理", Payload: vcsRecipePayload(1)}, "create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	path := "content/" + doc.ID + ".json"
	vcsExternalRecipe(t, dir, path, 2)
	vcsWrite(t, dir, packLogFile, "external manifest")
	preview, err := a.PreviewVCSConflicts(ctx, packID)
	if err != nil || len(preview.Files) != 2 {
		t.Fatal(preview, err)
	}
	var manifest VCSConflict
	for _, f := range preview.Files {
		if f.Path == packLogFile {
			manifest = f
		}
	}
	if _, err := a.ResolveVCSConflicts(ctx, packID, VCSConflictInput{Decisions: []VCSConflictDecision{vcsConflictDecision(manifest, "workspace")}}, "subset"); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := a.repo.SetPackInstanceDir(ctx, packID, other); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSStatus(ctx, packID); err != nil {
		t.Fatal("approval leaked to other instance", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, packLogFile)); string(b) != "external manifest" {
		t.Fatal("rebinding exported old instance")
	}
	if err := a.repo.SetPackInstanceDir(ctx, packID, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSStatus(ctx, packID); err == nil {
		t.Fatal("unselected conflict overwritten")
	}
	preview, err = a.PreviewVCSConflicts(ctx, packID)
	if err != nil || len(preview.Files) != 1 || preview.Files[0].Path != path {
		t.Fatal("approved subset not excluded", preview, err)
	}
	if _, err := a.ResolveVCSConflicts(ctx, packID, VCSConflictInput{Decisions: []VCSConflictDecision{vcsConflictDecision(preview.Files[0], "external")}}, "remaining"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSStatus(ctx, packID); err != nil {
		t.Fatal(err)
	}
}
