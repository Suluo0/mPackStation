package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"mpackstation/internal/service"
)

func TestContentDeleteHTTPContract(t *testing.T) {
	a, _, packID, h := p6HTTPFixture(t)
	ctx := context.Background()
	doc, rev, err := a.CreateContent(ctx, packID, service.CreateContentInput{Kind: "recipe", Slug: "delete", Title: "删除", Payload: json.RawMessage(`{"schema_version":1,"output":{"count":1}}`)}, "create")
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/packs/" + packID + "/content/" + doc.ID + "?revisionId=" + rev.ID
	for _, match := range []string{"", `"0"`, "invalid"} {
		res := p6HTTPDo(t, h, http.MethodDelete, path, "invalid-delete", "", true, match)
		p6RequireError(t, res, 400, "invalid_argument", "invalid-delete")
	}
	res := p6HTTPDo(t, h, http.MethodDelete, path, "stale-delete", "", true, `"2"`)
	p6RequireError(t, res, 409, "content_delete_stale", "stale-delete")
	res = p6HTTPDo(t, h, http.MethodDelete, "/api/packs/"+packID+"/content/"+doc.ID, "missing-revision", "", true, `"1"`)
	p6RequireError(t, res, 400, "invalid_argument", "missing-revision")
	req := httptest.NewRequest(http.MethodDelete, path, nil)
	req.Host = "localhost"
	req.Header.Set("Origin", "https://untrusted.example")
	req.Header.Set("If-Match", `"1"`)
	blocked := httptest.NewRecorder()
	h.ServeHTTP(blocked, req)
	if blocked.Code != 403 {
		t.Fatal("cross-origin deletion", blocked.Code, blocked.Body.String())
	}
	res = p6HTTPDo(t, h, http.MethodDelete, path, "delete", "", true, `"1"`)
	var result service.ContentDeleteResult
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || res.Code != 200 || result.DeletedID != doc.ID || !result.ExportPending {
		t.Fatal(res.Code, res.Body.String(), err)
	}
	res = p6HTTPDo(t, h, http.MethodGet, "/api/packs/"+packID+"/content/"+doc.ID, "missing", "", false, "")
	p6RequireError(t, res, 404, "content_not_found", "missing")
	quest, _, err := a.SaveQuestDraft(ctx, packID, service.QuestDraft{}, 0, "quest")
	if err != nil {
		t.Fatal(err)
	}
	path = "/api/packs/" + packID + "/quests/" + quest.QuestBookID + "?revisionId=" + quest.ID
	res = p6HTTPDo(t, h, http.MethodDelete, path, "delete-quest", "", true, `"1"`)
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || res.Code != 200 || result.DeletedID != quest.QuestBookID {
		t.Fatal(res.Code, res.Body.String(), err)
	}
	res = p6HTTPDo(t, h, http.MethodGet, "/api/packs/"+packID+"/quests", "missing-quest", "", false, "")
	p6RequireError(t, res, 404, "quest_book_not_found", "missing-quest")
}
