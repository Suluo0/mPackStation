package httpapi

import (
	"encoding/json"
	"mpackstation/internal/service"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestPublishedRecipeDefinitionHTTPProvenanceAndIntegrity(t *testing.T) {
	handler, db := catalogHelperFixture(t)
	defer db.Close()
	var generation, key string
	if err := db.QueryRow(`SELECT current_generation_id FROM packs WHERE id='p'`).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT key_id FROM catalog_query_entries WHERE pack_id='p' AND generation_id=? AND kind='recipe' LIMIT 1`, generation).Scan(&key); err != nil {
		t.Fatal(err)
	}
	read := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/packs/p/catalog/definition?generation="+url.QueryEscape(generation)+"&keyId="+url.QueryEscape(key), nil)
		req.Host = "127.0.0.1"
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	res := read()
	if res.Code != 200 {
		t.Fatal(res.Code, res.Body.String())
	}
	var body service.CatalogDefinitionView
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Origin != "published_recipe" || body.SourceID != "" || body.Generation != generation || body.KeyID != key || body.RawText != "{}" || len(body.Revision) != 64 {
		t.Fatal(body)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM catalog_recipe_body_bindings WHERE pack_id='p' AND generation_id=? AND id=?`, generation, body.DefinitionID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if _, err := db.Exec(`DROP TRIGGER immutable_catalog_recipe_body`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE catalog_recipe_bodies SET raw_text='{"corrupt":true}'`); err != nil {
		t.Fatal(err)
	}
	res = read()
	if res.Code != 500 {
		t.Fatal(res.Code, res.Body.String())
	}
	var problem struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &problem); err != nil || problem.Error.Code != "catalog_definition_integrity_failed" {
		t.Fatal(problem, err)
	}
}
