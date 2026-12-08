package httpapi

import (
	"encoding/json"
	"mpackstation/internal/store"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

func TestCatalogAnnotationsHTTPFixtureAndErrors(t *testing.T) {
	handler, db := catalogHelperFixture(t)
	defer db.Close()
	var generation, key string
	if err := db.QueryRow(`SELECT current_generation_id FROM packs WHERE id='p'`).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT key_id FROM catalog_query_entries WHERE pack_id='p' AND generation_id=? AND resource_id='minecraft:bamboo' AND kind='item_model' AND registry='item'`, generation).Scan(&key); err != nil {
		t.Fatal(err)
	}
	read := func(k, view, g, cursor string, limit int) *httptest.ResponseRecorder {
		q := url.Values{"view": {view}, "generation": {g}, "cursor": {cursor}, "limit": {strconv.Itoa(limit)}}
		req := httptest.NewRequest(http.MethodGet, "/api/packs/p/catalog/resources/"+url.PathEscape(k)+"/annotations?"+q.Encode(), nil)
		req.Host = "127.0.0.1"
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	observed := map[string]any{}
	for _, view := range []string{"names", "tags"} {
		res := read(key, view, generation, "", 1)
		if res.Code != 200 {
			t.Fatal(view, res.Code, res.Body.String())
		}
		var page store.CatalogAnnotationPage
		if err := json.Unmarshal(res.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		if page.Total < 1 || page.KeyID != key || page.Generation != generation || page.Limit != 1 {
			t.Fatal(page)
		}
		var body map[string]any
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		body["generation"] = "<generation>"
		body["keyId"] = "<key>"
		if page.NextCursor != "" {
			body["nextCursor"] = "<cursor>"
		}
		observed[view] = body
	}
	path := filepath.Join("..", "..", "..", "web3", "src", "api", "fixtures", "catalog-annotations.json")
	recordWeb3Fixture(t, path, observed)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]any
	if err = json.Unmarshal(data, &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(observed, expected) {
		t.Fatal("annotation fixture differs from real HTTP responses")
	}
	if res := read(key, "names", "", "", 1); res.Code != 400 {
		t.Fatal("unpinned read accepted", res.Code)
	}
	if res := read("missing", "names", generation, "", 1); res.Code != 404 {
		t.Fatal("missing key looked like empty names", res.Code)
	}
	if res := read(key, "names", generation, "", 201); res.Code != 400 {
		t.Fatal("unbounded annotation page", res.Code)
	}
}
