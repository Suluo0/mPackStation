package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

func TestWorkbenchFoldersHTTPContract(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "folders.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := service.New(db)
	pack, err := app.CreatePack(context.Background(), service.CreatePackInput{Name: "Folders HTTP", MCVersion: "1.20.1", Loader: "fabric"}, "folder-http")
	if err != nil {
		t.Fatal(err)
	}
	handler := newRouter(app, newTaskAPIForTest(db), nil, nil, "test")
	base := "/api/packs/" + pack.ID + "/folders"
	res := p3Do(t, handler, http.MethodPost, base, strings.NewReader(`{"area":"mods","parentId":null,"name":"科技"}`))
	if res.Code != 201 {
		t.Fatalf("create: %d %s", res.Code, res.Body.String())
	}
	var folder service.WorkbenchFolder
	body := append([]byte(nil), res.Body.Bytes()...)
	p3DecodeJSON(t, res, &folder)
	fixture, err := os.ReadFile("../../../web3/src/api/fixtures/workbench-folder.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected, actual map[string]any
	if err := json.Unmarshal(fixture, &expected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &actual); err != nil {
		t.Fatal(err)
	}
	actual["id"], actual["categoryKey"] = "wdir-fixture", "wdir-fixture"
	actualJSON, _ := json.Marshal(actual)
	expectedJSON, _ := json.Marshal(expected)
	if string(actualJSON) != string(expectedJSON) {
		t.Fatalf("fixture mismatch: %s != %s", actualJSON, expectedJSON)
	}
	res = p3Do(t, handler, http.MethodPost, base, strings.NewReader(`{"area":"mods","name":"科技"}`))
	if res.Code != 409 {
		t.Fatalf("duplicate: %d", res.Code)
	}
	res = p3Do(t, handler, http.MethodPost, base, strings.NewReader(`{"area":"mods","name":"../escape"}`))
	if res.Code != 400 {
		t.Fatalf("name: %d", res.Code)
	}
	res = p3Do(t, handler, http.MethodPost, base, strings.NewReader(`{"area":"items","parentId":"`+folder.ID+`","name":"wrong-area"}`))
	if res.Code != 404 {
		t.Fatalf("area: %d", res.Code)
	}
	res = p3Do(t, handler, http.MethodPatch, base+"/"+folder.ID, strings.NewReader(`{"name":"工业"}`))
	if res.Code != 200 {
		t.Fatalf("rename: %d %s", res.Code, res.Body.String())
	}
	var renamed service.WorkbenchFolder
	p3DecodeJSON(t, res, &renamed)
	if renamed.ID != folder.ID || renamed.CategoryKey != folder.CategoryKey || renamed.Name != "工业" {
		t.Fatalf("rename identity: %#v", renamed)
	}
	res = p3Do(t, handler, http.MethodGet, base+"?area=mods", nil)
	if res.Code != 200 {
		t.Fatal(res.Code)
	}
	var list struct {
		Items []service.WorkbenchFolder `json:"items"`
		Total int                       `json:"total"`
	}
	p3DecodeJSON(t, res, &list)
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].ID != folder.ID {
		t.Fatalf("list: %#v", list)
	}
	res = p3Do(t, handler, http.MethodGet, base+"?area=bad", nil)
	if res.Code != 400 {
		t.Fatal(res.Code)
	}
	res = p3Do(t, handler, http.MethodDelete, base+"/"+folder.ID, nil)
	if res.Code != 204 {
		t.Fatalf("delete: %d %s", res.Code, res.Body.String())
	}
	res = p3Do(t, handler, http.MethodGet, "/api/packs/absent/folders", nil)
	if res.Code != 404 {
		t.Fatal(res.Code)
	}
}
