package httpapi

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

func TestVCSHTTPSelectionAndHistoryContract(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "vcs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := service.New(db)
	ctx := context.Background()
	pack, err := app.CreatePack(ctx, service.CreatePackInput{Name: "VCS HTTP", MCVersion: "1.20.1", Loader: "fabric"}, "vcs-http")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := store.NewRepository(db).SetPackInstanceDir(ctx, pack.ID, dir); err != nil {
		t.Fatal(err)
	}
	handler := newRouter(app, newTaskAPIForTest(db), nil, nil, "test")
	base := "/api/packs/" + pack.ID + "/vcs"
	res := p3Do(t, handler, http.MethodPost, base+"/init", strings.NewReader(`{}`))
	if res.Code != 200 {
		t.Fatalf("init %d %s", res.Code, res.Body.String())
	}
	var st service.VCSStatus
	p3DecodeJSON(t, res, &st)
	if !st.Available || !st.Initialized || st.Changes == nil {
		t.Fatalf("status contract %#v", st)
	}
	if err := os.WriteFile(filepath.Join(dir, "中文.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = p3Do(t, handler, http.MethodPost, base+"/commit", strings.NewReader(`{"message":"empty","paths":[]}`))
	if res.Code != 400 || !strings.Contains(res.Body.String(), "vcs_paths_required") {
		t.Fatalf("empty selection %d %s", res.Code, res.Body.String())
	}
	res = p3Do(t, handler, http.MethodPost, base+"/commit", strings.NewReader(`{"message":"中文文件","paths":["中文.json"]}`))
	if res.Code != 200 {
		t.Fatalf("commit %d %s", res.Code, res.Body.String())
	}
	p3DecodeJSON(t, res, &st)
	if len(st.Changes) != 0 {
		t.Fatalf("dirty after selected commit %#v", st)
	}
	res = p3Do(t, handler, http.MethodGet, base+"/history", nil)
	var logs struct {
		Commits []service.VCSCommit `json:"commits"`
	}
	p3DecodeJSON(t, res, &logs)
	if res.Code != 200 || len(logs.Commits) != 2 || logs.Commits[0].ChangedFiles != 1 || logs.Commits[0].Message != "中文文件" {
		t.Fatalf("history %#v %d", logs, res.Code)
	}
	if err := os.WriteFile(filepath.Join(dir, "pack-log.json"), []byte("external draft"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, request := range []struct{ method, suffix, body string }{
		{http.MethodGet, "/status", ""},
		{http.MethodPost, "/init", `{}`},
		{http.MethodPost, "/commit", `{"message":"conflict","paths":["pack-log.json"]}`},
	} {
		res = p3Do(t, handler, request.method, base+request.suffix, strings.NewReader(request.body))
		if res.Code != 409 || !strings.Contains(res.Body.String(), "vcs_external_changes") || !strings.Contains(res.Body.String(), "pack-log.json") || strings.Contains(res.Body.String(), dir) {
			t.Fatalf("conflict envelope %s %d %s", request.suffix, res.Code, res.Body.String())
		}
		body, err := os.ReadFile(filepath.Join(dir, "pack-log.json"))
		if err != nil || string(body) != "external draft" {
			t.Fatalf("HTTP conflict overwrote draft: %s %v", body, err)
		}
	}
}
