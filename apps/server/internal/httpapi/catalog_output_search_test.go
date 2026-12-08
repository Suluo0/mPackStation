package httpapi

import (
	"encoding/json"
	"mpackstation/internal/service"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestCatalogRecipeOutputSearchReachesRealRoute(t *testing.T) {
	handler, db := catalogHelperFixture(t)
	defer db.Close()
	for _, row := range []struct {
		word  string
		total int64
	}{{"minecraft:stick", 1}, {"minecraft:bamboo", 0}} {
		req := httptest.NewRequest(http.MethodGet, "/api/packs/p/catalog/resources?kind=recipe&registry=recipe&limit=1&total=1&outputText="+url.QueryEscape(row.word), nil)
		req.Host = "127.0.0.1"
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != 200 {
			t.Fatal(response.Code, response.Body.String())
		}
		var page service.CatalogResourcePage
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		if page.Total == nil || *page.Total != row.total || int64(len(page.Resources)) != row.total {
			t.Fatal("output filter ignored/matched input instead", page)
		}
		if row.total == 1 && (page.Resources[0].Kind != "recipe" || page.Resources[0].ID != "demo:sticks") {
			t.Fatal(page)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/packs/p/catalog/resources?kind=item_model&registry=item&outputText=stick", nil)
	req.Host = "127.0.0.1"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != 400 {
		t.Fatal("outputText was silently discarded", response.Code, response.Body.String())
	}
}
