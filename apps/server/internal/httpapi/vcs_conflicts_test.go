package httpapi

import (
	"context"
	"encoding/json"
	"mpackstation/internal/service"
	"mpackstation/internal/store"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVCSConflictsHTTPContract(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "conflicts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := service.New(db)
	ctx := context.Background()
	pack, err := a.CreatePack(ctx, service.CreatePackInput{Name: "冲突", MCVersion: "1.20.1", Loader: "fabric"}, "create")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := store.NewRepository(db).SetPackInstanceDir(ctx, pack.ID, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSInit(ctx, pack.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pack-log.json"), []byte("external"), 0644); err != nil {
		t.Fatal(err)
	}
	h := newRouter(a, newTaskAPIForTest(db), nil, nil, "test")
	base := "/api/packs/" + pack.ID + "/vcs/conflicts"
	res := p3Do(t, h, http.MethodGet, base, nil)
	var preview service.VCSConflictPreview
	p3DecodeJSON(t, res, &preview)
	if res.Code != 200 || len(preview.Files) != 1 || preview.Files[0].External != "external" || strings.Contains(res.Body.String(), dir) {
		t.Fatal(res.Code, res.Body.String())
	}
	res = p3Do(t, h, http.MethodPost, base+"/resolve", strings.NewReader(`{"decisions":[]}`))
	if res.Code != 400 || !strings.Contains(res.Body.String(), "vcs_decisions_required") {
		t.Fatal(res.Code, res.Body.String())
	}
	f := preview.Files[0]
	d := service.VCSConflictDecision{Path: f.Path, Choice: "workspace", DiskHash: "bad", WorkspaceHash: f.WorkspaceHash}
	body, _ := json.Marshal(service.VCSConflictInput{Decisions: []service.VCSConflictDecision{d}})
	res = p3Do(t, h, http.MethodPost, base+"/resolve", strings.NewReader(string(body)))
	if res.Code != 409 || !strings.Contains(res.Body.String(), "vcs_resolution_stale") {
		t.Fatal(res.Code, res.Body.String())
	}
	d.DiskHash = f.DiskHash
	body, _ = json.Marshal(service.VCSConflictInput{Decisions: []service.VCSConflictDecision{d}})
	res = p3Do(t, h, http.MethodPost, base+"/resolve", strings.NewReader(string(body)))
	var result service.VCSConflictResult
	p3DecodeJSON(t, res, &result)
	if res.Code != 200 || len(result.ResolvedPaths) != 1 || len(result.ImportedPaths) != 0 || !result.ExportPending {
		t.Fatal(res.Code, res.Body.String())
	}
	res = p3Do(t, h, http.MethodGet, "/api/packs/"+pack.ID+"/vcs/status", nil)
	if res.Code != 200 {
		t.Fatal(res.Code, res.Body.String())
	}
	res = p3Do(t, h, http.MethodGet, base, nil)
	p3DecodeJSON(t, res, &preview)
	if res.Code != 200 || len(preview.Files) != 0 {
		t.Fatal(res.Code, res.Body.String())
	}
}
