package httpapi

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

func TestPackDirectoryHTTPContract(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "directory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := service.New(db)
	pack, err := app.CreatePack(context.Background(), service.CreatePackInput{Name: "Directory HTTP", MCVersion: "1.20.1", Loader: "fabric"}, "directory-http")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := store.NewRepository(db).SetPackInstanceDir(context.Background(), pack.ID, dir); err != nil {
		t.Fatal(err)
	}
	calls := 0
	app.SetDirectoryOpener(func(_ context.Context, got string) error {
		calls++
		if got != dir {
			t.Fatalf("body substituted pack directory: %q", got)
		}
		return nil
	})
	handler := newRouter(app, newTaskAPIForTest(db), nil, nil, "test")
	path := "/api/packs/" + pack.ID + "/directory/open"
	res := p3Do(t, handler, http.MethodPost, path, strings.NewReader(`{"path":"https://example.com"}`))
	if res.Code != http.StatusOK || calls != 1 {
		t.Fatalf("dispatch status=%d body=%s calls=%d", res.Code, res.Body.String(), calls)
	}
	var body map[string]any
	p3DecodeJSON(t, res, &body)
	fixture, err := os.ReadFile("../../../web3/src/api/fixtures/pack-directory-open.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]any
	p3DecodeJSON(t, &httptest.ResponseRecorder{Body: bytes.NewBuffer(fixture)}, &expected)
	if len(body) != len(expected) || body["packId"] != pack.ID || body["status"] != expected["status"] {
		t.Fatalf("contract: %v", body)
	}

	for _, header := range []string{"origin", "host"} {
		req := p3Request(t, http.MethodPost, path, nil)
		if header == "origin" {
			req.Header.Set("Origin", "https://external.example")
		} else {
			req.Host = "external.example"
		}
		res = httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != 403 && res.Code != 400 {
			t.Fatalf("unsafe %s accepted: %d", header, res.Code)
		}
		if calls != 1 {
			t.Fatalf("unsafe %s dispatched", header)
		}
	}
	res = p3Do(t, handler, http.MethodGet, path, nil)
	if res.Code != http.StatusMethodNotAllowed || calls != 1 {
		t.Fatalf("GET dispatched: %d", res.Code)
	}
	res = p3Do(t, handler, http.MethodPost, "/api/packs/missing/directory/open", nil)
	if res.Code != http.StatusNotFound {
		t.Fatalf("missing pack: %d", res.Code)
	}
	p3RequireError(t, res, "pack_not_found")
	app.SetDirectoryOpener(func(context.Context, string) error { return errors.New("private absolute path: " + dir) })
	res = p3Do(t, handler, http.MethodPost, path, nil)
	if res.Code != http.StatusInternalServerError || strings.Contains(res.Body.String(), dir) {
		t.Fatalf("unsafe error: %s", res.Body.String())
	}
	p3RequireError(t, res, "directory_open_failed")
	if err := store.NewRepository(db).SetPackInstanceDir(context.Background(), pack.ID, filepath.Join(dir, "missing")); err != nil {
		t.Fatal(err)
	}
	res = p3Do(t, handler, http.MethodPost, path, nil)
	if res.Code != http.StatusNotFound {
		t.Fatalf("missing directory: %d", res.Code)
	}
	p3RequireError(t, res, "pack_directory_missing")
}
