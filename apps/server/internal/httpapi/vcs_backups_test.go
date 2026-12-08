package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mpackstation/internal/service"
)

func TestVCSBackupsHTTPContract(t *testing.T) {
	a, _, packID, h := p6HTTPFixture(t)
	ctx := context.Background()
	doc, rev, err := a.CreateContent(ctx, packID, service.CreateContentInput{Kind: "recipe", Slug: "backup", Title: "HTTP备份", Payload: json.RawMessage(`{"schema_version":1,"output":{"count":1}}`)}, "create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.DeleteContent(ctx, packID, doc.ID, 1, rev.ID, "delete"); err != nil {
		t.Fatal(err)
	}
	base := "/api/packs/" + packID + "/vcs/backups"
	res := p6HTTPDo(t, h, http.MethodGet, base, "list", "", false, "")
	var page service.VCSBackupPage
	if err := json.Unmarshal(res.Body.Bytes(), &page); err != nil || res.Code != 200 || len(page.Items) != 1 {
		t.Fatal(res.Code, res.Body.String(), err)
	}
	id := page.Items[0].ID
	res = p6HTTPDo(t, h, http.MethodGet, base+"/"+id, "preview", "", false, "")
	var preview service.VCSBackupPreview
	if err := json.Unmarshal(res.Body.Bytes(), &preview); err != nil || res.Code != 200 || !preview.File.Recreate {
		t.Fatal(res.Code, res.Body.String(), err)
	}
	res = p6HTTPDo(t, h, http.MethodGet, base+"/"+id+"/download", "download", "", false, "")
	if res.Code != 200 || res.Header().Get("Content-Disposition") == "" || res.Body.String() != preview.Raw {
		t.Fatal(res.Code, res.Body.String())
	}
	res = p6HTTPDo(t, h, http.MethodGet, base+"?limit=invalid", "bad-limit", "", false, "")
	p6RequireError(t, res, 400, "invalid_argument", "bad-limit")
	res = p6HTTPDo(t, h, http.MethodGet, base+"?cursor=invalid", "bad-cursor", "", false, "")
	p6RequireError(t, res, 400, "invalid_argument", "bad-cursor")
	body, _ := json.Marshal(service.VCSBackupRestoreInput{Revision: "latest", CurrentHash: preview.CurrentHash})
	req := httptest.NewRequest(http.MethodPost, base+"/"+id+"/restore", strings.NewReader(string(body)))
	req.Host = "localhost"
	req.Header.Set("Origin", "https://untrusted.example")
	blocked := httptest.NewRecorder()
	h.ServeHTTP(blocked, req)
	if blocked.Code != 403 {
		t.Fatal(blocked.Code, blocked.Body.String())
	}
	res = p6HTTPDo(t, h, http.MethodPost, base+"/"+id+"/restore", "restore", string(body), true, "")
	var result service.VCSBackupRestoreResult
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || res.Code != 200 || result.RestoredPath != "content/"+doc.ID+".json" || !result.ExportPending {
		t.Fatal(res.Code, res.Body.String(), err)
	}
	res = p6HTTPDo(t, h, http.MethodPost, base+"/"+id+"/restore", "stale", string(body), true, "")
	p6RequireError(t, res, 409, "vcs_backup_stale", "stale")
}
