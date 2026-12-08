package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

func TestVCSRestoreHTTPContract(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "restore.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := service.New(db)
	ctx := context.Background()
	pack, err := a.CreatePack(ctx, service.CreatePackInput{Name: "Git恢复", MCVersion: "1.20.1", Loader: "fabric"}, "restore-http")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.NewRepository(db).SetPackInstanceDir(ctx, pack.ID, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	doc, rev, err := a.CreateContent(ctx, pack.ID, service.CreateContentInput{Kind: "recipe", Slug: "http", Title: "HTTP配方", Payload: json.RawMessage(`{"schema_version":1,"output":{"count":1}}`)}, "restore-http-create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, pack.ID); err != nil {
		t.Fatal(err)
	}
	history, err := a.VCSHistory(ctx, pack.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	commit := history[0].Hash
	if _, err := a.SaveContentDraft(ctx, pack.ID, doc.ID, service.SaveContentDraftInput{IfMatch: rev.Revision, Payload: json.RawMessage(`{"schema_version":1,"output":{"count":2}}`)}, "restore-http-save"); err != nil {
		t.Fatal(err)
	}
	path := "content/" + doc.ID + ".json"
	if _, err := a.VCSCommitAll(ctx, pack.ID, "最新草稿", []string{path}); err != nil {
		t.Fatal(err)
	}
	h := newRouter(a, newTaskAPIForTest(db), nil, nil, "test")
	base := "/api/packs/" + pack.ID + "/vcs/restore"
	body, _ := json.Marshal(map[string]any{"commit": commit})
	res := p3Do(t, h, http.MethodPost, base+"/preview", strings.NewReader(string(body)))
	var preview service.VCSRestorePreview
	p3DecodeJSON(t, res, &preview)
	if res.Code != 200 || len(preview.Files) != 2 || preview.Commit != commit {
		t.Fatalf("preview contract %d %s", res.Code, res.Body.String())
	}
	res = p3Do(t, h, http.MethodPost, base, strings.NewReader(string(body)))
	if res.Code != 400 || !strings.Contains(res.Body.String(), "vcs_paths_required") {
		t.Fatalf("empty selection %d %s", res.Code, res.Body.String())
	}
	body, _ = json.Marshal(service.VCSRestoreInput{Commit: commit, Paths: []string{path}, ExpectedRevisions: map[string]int{path: 2}})
	res = p3Do(t, h, http.MethodPost, base, strings.NewReader(string(body)))
	var restored service.VCSRestoreResult
	p3DecodeJSON(t, res, &restored)
	if res.Code != 200 || !restored.ExportPending || len(restored.RestoredPaths) != 1 || restored.RestoredPaths[0] != path {
		t.Fatalf("restore contract %d %s", res.Code, res.Body.String())
	}
	_, current, err := a.GetContent(ctx, pack.ID, doc.ID)
	if err != nil || current.Revision != 3 || !strings.Contains(string(current.Payload), `"count":1`) {
		t.Fatalf("restored draft %#v %v", current, err)
	}
	res = p3Do(t, h, http.MethodPost, base+"/preview", strings.NewReader(`{"commit":"HEAD"}`))
	if res.Code != 400 || !strings.Contains(res.Body.String(), "vcs_invalid_commit") {
		t.Fatalf("invalid commit %d %s", res.Code, res.Body.String())
	}
	// Missing-object recreation uses expectedRevision=0, and remains a new draft.
	if _, err := a.VCSCommitAll(ctx, pack.ID, "保存恢复结果", []string{path}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DeleteContent(ctx, pack.ID, doc.ID, current.Revision, current.ID, "delete-http"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSCommitAll(ctx, pack.ID, "保存文档删除", []string{path}); err != nil {
		t.Fatal(err)
	}
	body, _ = json.Marshal(map[string]any{"commit": commit})
	res = p3Do(t, h, http.MethodPost, base+"/preview", strings.NewReader(string(body)))
	p3DecodeJSON(t, res, &preview)
	recreateFound := false
	for _, file := range preview.Files {
		if file.Path == path {
			recreateFound = file.Recreate && file.Supported && file.CurrentRevision == 0 && string(file.Before) == "null"
		}
	}
	if res.Code != 200 || !recreateFound {
		t.Fatal(res.Code, res.Body.String())
	}
	body, _ = json.Marshal(service.VCSRestoreInput{Commit: commit, Paths: []string{path}, ExpectedRevisions: map[string]int{path: 3}})
	res = p3Do(t, h, http.MethodPost, base, strings.NewReader(string(body)))
	if res.Code != 409 || !strings.Contains(res.Body.String(), "vcs_restore_stale") {
		t.Fatal(res.Code, res.Body.String())
	}
	body, _ = json.Marshal(service.VCSRestoreInput{Commit: commit, Paths: []string{path}, ExpectedRevisions: map[string]int{path: 0}})
	res = p3Do(t, h, http.MethodPost, base, strings.NewReader(string(body)))
	p3DecodeJSON(t, res, &restored)
	if res.Code != 200 || !restored.ExportPending || len(restored.RestoredPaths) != 1 {
		t.Fatal(res.Code, res.Body.String())
	}
	d, current, err := a.GetContent(ctx, pack.ID, doc.ID)
	if err != nil || current.Revision != 1 || current.State != "draft" || d.ActiveRevisionID != nil {
		t.Fatal(d, current, err)
	}
	if _, err := a.VCSStatus(ctx, pack.ID); err != nil {
		t.Fatal(err)
	}
}
