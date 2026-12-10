package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"mpackstation/internal/service"
)

func TestCatalogSearchPreparationHTTP(t *testing.T) {
	_, _, packID, _, router := modContentHTTPFixture(t)
	root := "/api/packs/" + packID + "/catalog"
	for i := 0; i < 2; i++ {
		w := mcDo(t, router, http.MethodPost, root+"/prepare-search", false)
		var result service.CatalogSearchAdmission
		if w.Code != http.StatusAccepted || w.Header().Get("Cache-Control") != "no-store" ||
			json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.Accepted || result.State != "pending" {
			t.Fatalf("admission %d: %d %s", i, w.Code, w.Body.String())
		}
		if target := os.Getenv("MPACK_CATALOG_SEARCH_ADMISSION_HTTP_FIXTURE"); i == 0 && target != "" {
			body, err := json.MarshalIndent(result, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, append(body, '\n'), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	w := mcDo(t, router, http.MethodPost, "/api/packs/not-this-pack/catalog/prepare-search", false)
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "pack_not_found") {
		t.Fatalf("missing pack: %d %s", w.Code, w.Body.String())
	}
	w = mcDo(t, router, http.MethodGet, root+"/prepare-search", false)
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET cannot submit work: %d %s", w.Code, w.Body.String())
	}
}

func TestCatalogSearchCoverageHTTP(t *testing.T) {
	_, _, packID, _, router := modContentHTTPFixture(t)
	root := "/api/packs/" + packID + "/catalog/search-coverage"
	w := mcDo(t, router, http.MethodGet, root, false)
	var coverage service.CatalogSearchCoverageView
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" ||
		json.Unmarshal(w.Body.Bytes(), &coverage) != nil || coverage.Current || !coverage.MissingModSources {
		t.Fatalf("cold installed mod coverage: %d %s", w.Code, w.Body.String())
	}
	if target := os.Getenv("MPACK_CATALOG_SEARCH_COVERAGE_HTTP_FIXTURE"); target != "" {
		body, err := json.MarshalIndent(coverage, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, append(body, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	w = mcDo(t, router, http.MethodGet, "/api/packs/not-this-pack/catalog/search-coverage", false)
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "pack_not_found") {
		t.Fatalf("missing pack: %d %s", w.Code, w.Body.String())
	}
	w = mcDo(t, router, http.MethodPost, root, false)
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("coverage is read-only: %d %s", w.Code, w.Body.String())
	}
}
