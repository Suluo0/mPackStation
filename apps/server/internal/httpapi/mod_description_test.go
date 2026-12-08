package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

func TestModDescriptionHTTPContractAndScope(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "description.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := service.New(db)
	ctx := context.Background()
	pack, err := app.CreatePack(ctx, service.CreatePackInput{Name: "Description", MCVersion: "1.21.1", Loader: "neoforge"}, "description")
	if err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	zw := zip.NewWriter(&data)
	f, err := zw.Create("META-INF/neoforge.mods.toml")
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("[[mods]]\nmodId=\"tools\"\nversion=\"1\"\ndescription='''中文工具简介。'''"))
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	h := sha1.Sum(data.Bytes())
	hash := hex.EncodeToString(h[:])
	m, err := app.AddLocalPackMod(ctx, pack.ID, service.LocalModInput{DisplayName: "Tools", FileName: "tools.jar", SHA1: hash, Size: int64(data.Len())}, "description-local")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "mods"), 0755)
	if err = os.WriteFile(filepath.Join(dir, "mods", "tools.jar"), data.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	if err = store.NewRepository(db).SetPackInstanceDir(ctx, pack.ID, dir); err != nil {
		t.Fatal(err)
	}
	router := newRouter(app, newTaskAPIForTest(db), nil, nil, "test")
	path := "/api/packs/" + pack.ID + "/mods/" + m.ID + "/description"
	res := p3Do(t, router, http.MethodGet, path, nil)
	if res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	fixture, err := os.ReadFile("../../../web3/src/api/fixtures/mod-description.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected, actual map[string]any
	if err = json.Unmarshal(fixture, &expected); err != nil {
		t.Fatal(err)
	}
	p3DecodeJSON(t, res, &actual)
	if len(actual) != len(expected) || actual["packId"] != pack.ID || actual["modId"] != m.ID || actual["sha1"] != hash || actual["description"] != expected["description"] || actual["source"] != expected["source"] {
		t.Fatalf("contract %v", actual)
	}
	res = p3Do(t, router, http.MethodGet, "/api/packs/other/mods/"+m.ID+"/description", nil)
	if res.Code != 404 {
		t.Fatalf("cross-pack %d", res.Code)
	}
	if err = os.WriteFile(filepath.Join(dir, "mods", "tools.jar"), []byte("changed"), 0644); err != nil {
		t.Fatal(err)
	}
	res = p3Do(t, router, http.MethodGet, path, nil)
	if res.Code != 422 {
		t.Fatalf("changed archive %d %s", res.Code, res.Body.String())
	}
	p3RequireError(t, res, "mod_description_unavailable")
}
