package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The frontend runs its production client and compares its requests to this
// fixture. Replay the same fixture against real routing, service and SQL so a
// permissive fetch mock cannot hide an invalid resource kind or empty name lookup.
func TestCatalogUIRequestsReachPublishedItems(t *testing.T) {
	handler, db := catalogHelperFixture(t)
	defer db.Close()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "web3", "src", "api", "fixtures", "catalog-ui-requests.json"))
	if err != nil {
		t.Fatal(err)
	}
	var requests []struct {
		Path  string            `json:"path"`
		Query map[string]string `json:"query"`
	}
	if err := json.Unmarshal(data, &requests); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 3 {
		t.Fatal("search must use stats, one page and bounded names")
	}
	var generation string
	for index, row := range requests {
		query := url.Values{}
		for key, value := range row.Query {
			if key == "generation" {
				value = generation
			}
			query.Set(key, value)
		}
		request := httptest.NewRequest(http.MethodGet, row.Path+"?"+query.Encode(), nil)
		request.Host = "127.0.0.1"
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("frontend request %s: %d %s", request.URL, response.Code, response.Body.String())
		}
		var body struct {
			Generation string `json:"generation"`
			Resources  []struct {
				ID string `json:"id"`
			} `json:"resources"`
			Resolved []struct {
				ID string `json:"id"`
			} `json:"resolved"`
			Missing []string `json:"missing"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			generation = body.Generation
		}
		if generation == "" || body.Generation != generation {
			t.Fatal("generation drift", body.Generation, generation)
		}
		if index == 1 && (len(body.Resources) != 1 || body.Resources[0].ID != "minecraft:bamboo") {
			t.Fatalf("page must find the published item: %s", response.Body.String())
		}
		if index == 2 && (len(body.Resolved) != 1 || body.Resolved[0].ID != "minecraft:bamboo" || len(body.Missing) != 0) {
			t.Fatalf("names must resolve the selected item: %s", response.Body.String())
		}
	}
}

func TestCatalogUIMetadataRequestsReachFullIndexCounts(t *testing.T) {
	handler, db := catalogHelperFixture(t)
	defer db.Close()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "web3", "src", "api", "fixtures", "catalog-ui-metadata-requests.json"))
	if err != nil {
		t.Fatal(err)
	}
	var requests []struct {
		Path  string            `json:"path"`
		Query map[string]string `json:"query"`
	}
	if err := json.Unmarshal(data, &requests); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 5 {
		t.Fatal("expected five finite helper reads")
	}
	var generation string
	for _, row := range requests {
		query := url.Values{}
		for key, value := range row.Query {
			if key == "generation" {
				value = generation
			}
			query.Set(key, value)
		}
		request := httptest.NewRequest(http.MethodGet, row.Path+"?"+query.Encode(), nil)
		request.Host = "127.0.0.1"
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("frontend metadata %s: %d %s", request.URL, response.Code, response.Body.String())
		}
		var body struct {
			Generation string `json:"generation"`
			Total      *int64 `json:"total"`
			Combined   *int64 `json:"combined"`
			Namespaces []struct {
				NS    string `json:"ns"`
				Count int64  `json:"count"`
			} `json:"namespaces"`
			Tags []struct {
				Members int64 `json:"members"`
			} `json:"tags"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(row.Path, "/stats") {
			generation = body.Generation
		}
		if generation == "" || body.Generation != generation {
			t.Fatal("metadata generation drift")
		}
		switch {
		case strings.HasSuffix(row.Path, "/namespaces"):
			if len(body.Namespaces) != 2 || body.Namespaces[0].NS != "minecraft" || body.Namespaces[0].Count != 3 {
				t.Fatalf("namespace counts %s", response.Body.String())
			}
		case strings.HasSuffix(row.Path, "/tag-suggestions"):
			if len(body.Tags) != 2 || body.Tags[0].Members != 2 {
				t.Fatalf("tag counts %s", response.Body.String())
			}
		case strings.HasSuffix(row.Path, "/filter-counts"):
			if body.Combined == nil || *body.Combined != 3 {
				t.Fatalf("combined count %s", response.Body.String())
			}
		case strings.HasSuffix(row.Path, "/resources"):
			if body.Total == nil || *body.Total != 3 {
				t.Fatalf("one-page read must count all matches %s", response.Body.String())
			}
		}
	}
}
