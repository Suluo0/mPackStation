package httpapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

func TestCatalogQueryHTTPBoundedSummaryPinnedDefinitionAndErrors(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "query.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('p','Pack',1,1,1)`)
	exec(`INSERT INTO pack_mods(id,pack_id,source,display_name,status,added_at,updated_at) VALUES('mod','p','local','Demo','installed',1,1)`)
	repo := store.NewRepository(db)
	ctx := context.Background()
	file := store.PackScopedFile{ID: "file", SHA256: strings.Repeat("a", 64), SizeBytes: 99, Verified: true}
	if err = repo.EnsurePackSelection(ctx, store.PackScopedSelection{PackID: "p", PackModID: "mod", ModID: "demo", SelectionID: "selection", VersionID: "version", SourceID: "source", ManifestSHA256: file.SHA256, Acquisition: "local", VersionStatus: "ready", LogicalPath: "mods/demo.jar", File: &file, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	key := store.NewScopedID("key", "p", "recipe\x00recipe\x00demo:sticks")
	raw := json.RawMessage(`{"type":"minecraft:crafting_shapeless","ingredients":[{"item":"minecraft:bamboo"}],"result":{"item":"minecraft:stick"},"custom":{"future_field":"保持"}}`)
	environment := json.RawMessage(`{"minecraftVersion":"1.20.1","loader":"fabric","loaderVersion":"0.15","side":"client"}`)
	environmentDigest := sha256.Sum256(environment)
	if err = repo.PersistScopedParse(ctx, store.ScopedParse{PackID: "p", SourceID: "source", RunID: "run", File: file, LogicalPath: "mods/demo.jar", InputSHA256: file.SHA256, ParserVersion: "test", Environment: environment, EnvironmentSHA256: hex.EncodeToString(environmentDigest[:]), ConfigRevision: 1, CreatedAt: 1, Definitions: []store.ScopedDefinition{{ID: "definition", KeyID: key, Kind: "recipe", Registry: "recipe", ResourceKey: "demo:sticks", ArchivePath: "data/demo/recipes/sticks.json", Payload: raw}}}); err != nil {
		t.Fatal(err)
	}
	state, err := repo.ReadCatalogState(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	c := store.Catalog{Revision: state.SourceRevision, BuiltAt: 2,
		Items:   []store.CatalogItem{{ID: "minecraft:bamboo", Evidence: "reference", IconStatus: "missing", Names: []store.CatalogName{{Locale: "zh_cn", Name: "竹子"}}}, {ID: "minecraft:stick", Evidence: "reference", IconStatus: "missing", Names: []store.CatalogName{{Locale: "zh_cn", Name: "木棍"}}}},
		Recipes: []store.CatalogRecipe{{ID: "demo:sticks", Type: "minecraft:crafting_shapeless", Path: "data/demo/recipes/sticks.json", Source: "Demo", Status: "parsed", Payload: raw, Refs: []store.CatalogRecipeRef{{Role: "input", Kind: "item", ID: "minecraft:bamboo", Count: 1}, {Role: "output", Kind: "item", ID: "minecraft:stick", Count: 1}}}}}
	c.Items = append(c.Items, store.CatalogItem{ID: "minecraft:wooden_pickaxe", Evidence: "reference", IconStatus: "missing", Names: []store.CatalogName{{Locale: "zh_cn", Name: "木镐"}}})
	c.Tags = []store.CatalogTag{{ID: "minecraft:pickaxes", Registry: "item", Status: "resolved", Members: []string{"minecraft:wooden_pickaxe"}}}
	if err = repo.ReplaceCatalog(ctx, "p", c, "test"); err != nil {
		t.Fatal(err)
	}
	if err = repo.PublishCatalogGeneration(ctx, "p", 1, c, "test", "test"); err != nil {
		t.Fatal(err)
	}
	handler := NewRouterWithService(service.New(db), "test")
	read := func(path string, want int, code string) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Host = "127.0.0.1"
		handler.ServeHTTP(response, request)
		if response.Code != want {
			t.Fatalf("%s status=%d body=%s", path, response.Code, response.Body.String())
		}
		if code != "" {
			var body struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Error.Code != code {
				t.Fatalf("%s code=%s err=%v", path, body.Error.Code, err)
			}
		}
		return response
	}
	response := read("/api/packs/p/catalog/resources?kind=item_model&registry=item&limit=1", 200, "")
	var page service.CatalogResourcePage
	if err = json.Unmarshal(response.Body.Bytes(), &page); err != nil || len(page.Resources) != 1 || page.NextCursor == "" {
		t.Fatal(page, err)
	}
	if strings.Contains(response.Body.String(), "future_field") || strings.Contains(response.Body.String(), "rawText") || strings.Contains(response.Body.String(), "payload") {
		t.Fatal("summary returned definitions")
	}
	if response.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal(response.Header())
	}
	for _, query := range []string{"zhuzi", "zz", "zzi"} {
		phonetic := read("/api/packs/p/catalog/resources?kind=item_model&registry=item&q="+query, 200, "")
		var found service.CatalogResourcePage
		if err = json.Unmarshal(phonetic.Body.Bytes(), &found); err != nil || len(found.Resources) != 1 || found.Resources[0].ID != "minecraft:bamboo" || found.Resources[0].DisplayName != "竹子" {
			t.Fatal(query, found, err)
		}
	}
	for _, params := range []string{"q=%23tools", "q=%23tool", "f=%23tools%3A1%2C%40minecraft%3A1&fmode=and", "q=%23%E9%95%90&ns=minecraft"} {
		filtered := read("/api/packs/p/catalog/resources?kind=item_model&registry=item&"+params, 200, "")
		var found service.CatalogResourcePage
		if err = json.Unmarshal(filtered.Body.Bytes(), &found); err != nil || len(found.Resources) != 1 || found.Resources[0].ID != "minecraft:wooden_pickaxe" {
			t.Fatal(params, found, err)
		}
	}
	for _, params := range []string{"q=%40mine", "ns=minecraft", "f=%23tools%3A0%2C%40minecraft%3A1", "f=%23tools%3A1%2C%40minecraft%3A1&fmode=or"} {
		filtered := read("/api/packs/p/catalog/resources?kind=item_model&registry=item&"+params, 200, "")
		var found service.CatalogResourcePage
		if err = json.Unmarshal(filtered.Body.Bytes(), &found); err != nil || len(found.Resources) != 3 {
			t.Fatal(params, found, err)
		}
	}
	second := read("/api/packs/p/catalog/resources?kind=item_model&registry=item&limit=1&cursor="+url.QueryEscape(page.NextCursor), 200, "")
	var next service.CatalogResourcePage
	if err = json.Unmarshal(second.Body.Bytes(), &next); err != nil || len(next.Resources) != 1 || next.Resources[0].ID == page.Resources[0].ID {
		t.Fatal(next, err)
	}
	back := read("/api/packs/p/catalog/resources?kind=item_model&registry=item&limit=1&total=1&cursor="+url.QueryEscape(next.PreviousCursor), 200, "")
	var previous service.CatalogResourcePage
	if err = json.Unmarshal(back.Body.Bytes(), &previous); err != nil || previous.Total == nil || *previous.Total != 3 || previous.Resources[0].ID != page.Resources[0].ID {
		t.Fatal(previous, err)
	}
	last := read("/api/packs/p/catalog/resources?kind=item_model&registry=item&sort=name&dir=desc&seek=last&limit=1&total=1", 200, "")
	var ending service.CatalogResourcePage
	if err = json.Unmarshal(last.Body.Bytes(), &ending); err != nil || ending.NextCursor != "" || ending.PreviousCursor == "" || ending.Total == nil || *ending.Total != 3 || ending.Resources[0].ID != "minecraft:wooden_pickaxe" {
		t.Fatal(ending, err)
	}
	relation := read("/api/packs/p/catalog/resources?relatedTo=minecraft:bamboo&role=input&total=1", 200, "")
	var recipes service.CatalogResourcePage
	if err = json.Unmarshal(relation.Body.Bytes(), &recipes); err != nil || len(recipes.Resources) != 1 || recipes.Resources[0].KeyID != key || len(recipes.Resources[0].Relations) != 2 {
		t.Fatal(recipes, err)
	}
	definition := read("/api/packs/p/catalog/definition?generation="+page.Generation+"&keyId="+key, 200, "")
	t.Logf("page_fixture=%s", relation.Body.String())
	t.Logf("definition_fixture=%s", definition.Body.String())
	for name, response := range map[string]*httptest.ResponseRecorder{"page": relation, "definition": definition} {
		var observed map[string]any
		if err = json.Unmarshal(response.Body.Bytes(), &observed); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join("..", "..", "..", "web3", "src", "api", "fixtures", "catalog-query-"+name+".json")
		recordWeb3Fixture(t, path, observed)
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		var expected map[string]any
		if err = json.Unmarshal(data, &expected); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(observed, expected) {
			t.Fatalf("%s HTTP fixture differs from the actual route", name)
		}
	}
	var body service.CatalogDefinitionView
	if err = json.Unmarshal(definition.Body.Bytes(), &body); err != nil || body.RawText != string(raw) || body.Revision != file.SHA256 || body.DefinitionID != "definition" {
		t.Fatal(body, err)
	}
	for _, request := range []string{"limit=0", "limit=201", "limit=abc", "locale=broken", "relatedTo=invalid&role=input", "role=input", "cursor=bad", "sort=bad", "dir=bad", "seek=bad", "total=bad", "total=2", "seek=last&cursor=bad"} {
		read("/api/packs/p/catalog/resources?"+request, 400, "invalid_argument")
	}
	read("/api/packs/p/catalog/resources?limit=2&cursor="+url.QueryEscape(page.NextCursor), 409, "catalog_cursor_conflict")
	read("/api/packs/missing/catalog/resources", 404, "pack_not_found")
	read("/api/packs/p/catalog/definition?generation="+page.Generation+"&keyId=missing", 404, "catalog_definition_not_found")
	read("/api/packs/p/catalog/definition?keyId="+key, 400, "invalid_argument")
	read("/api/packs/p/catalog/resources?fmode=broken", 400, "invalid_argument")
	for _, params := range []string{"q=%2F%5Bm%5Dinecraft%3A", "f=%2F%5Bm%5Dinecraft%3A%3A1"} {
		response := read("/api/packs/p/catalog/resources?kind=item_model&registry=item&"+params, 200, "")
		var found service.CatalogResourcePage
		if err = json.Unmarshal(response.Body.Bytes(), &found); err != nil || len(found.Resources) != 3 {
			t.Fatal(params, found, err)
		}
	}
	invalidRegex := read("/api/packs/p/catalog/resources?q=%2F%5B", 200, "")
	var empty service.CatalogResourcePage
	if err = json.Unmarshal(invalidRegex.Body.Bytes(), &empty); err != nil || len(empty.Resources) != 0 {
		t.Fatal(empty, err)
	}
	exec(`UPDATE catalog_generations SET query_version='' WHERE pack_id='p'`)
	read("/api/packs/p/catalog/resources", 409, "catalog_query_not_built")
}

// catalogHelperFixture publishes a generation covering two namespaces, two item
// tags and one recipe so the metadata helpers page over real projection rows.
func catalogHelperFixture(t *testing.T) (http.Handler, *sql.DB) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "helper.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('p','Pack',1,1,1),('q','Unbuilt',1,1,1)`,
		`INSERT INTO pack_mods(id,pack_id,source,display_name,status,added_at,updated_at) VALUES('mod','p','local','Demo','installed',1,1)`,
	} {
		if _, err = db.Exec(statement); err != nil {
			t.Fatal(statement, err)
		}
	}
	item := func(id, name, iconStatus, iconReason string) store.CatalogItem {
		return store.CatalogItem{ID: id, Evidence: "reference", IconStatus: iconStatus, IconReason: iconReason, Names: []store.CatalogName{{Locale: "zh_cn", Name: name}}}
	}
	c := store.Catalog{BuiltAt: 2,
		// The three icon states one generation can report from its own rows: bamboo
		// rendered and owns a ready row, stick and hinge failed with the renderer's own
		// reason, and chest was never attempted so it owns no row and reads as 'none'.
		Items: []store.CatalogItem{item("minecraft:bamboo", "Bamboo", "ready", ""), item("minecraft:stick", "Stick", "missing", "missing_texture"), item("minecraft:chest", "Chest", "pending", ""), item("demo:hinge", "Hinge", "missing", "unsupported_model")},
		Icons: []store.CatalogIcon{{ItemID: "minecraft:bamboo", Mime: "image/png", Source: "Demo", Data: []byte("helper-icon"), Width: 16, Height: 16}},
		Tags: []store.CatalogTag{
			{ID: "demo:tools", Registry: "item", Status: "resolved", Members: []string{"minecraft:bamboo", "demo:hinge"}},
			{ID: "minecraft:pickaxes", Registry: "item", Status: "resolved", Members: []string{"minecraft:chest"}},
		},
		Recipes: []store.CatalogRecipe{{ID: "demo:sticks", Type: "minecraft:crafting_shapeless", Path: "data/demo/recipes/sticks.json", Source: "Demo", Status: "parsed", Payload: json.RawMessage(`{}`), Refs: []store.CatalogRecipeRef{{Role: "input", Kind: "item", ID: "minecraft:bamboo", Count: 1}, {Role: "output", Kind: "item", ID: "minecraft:stick", Count: 1}}}}}
	repo := store.NewRepository(db)
	ctx := context.Background()
	state, err := repo.ReadCatalogState(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	c.Revision = state.SourceRevision
	if err = repo.ReplaceCatalog(ctx, "p", c, "test"); err != nil {
		t.Fatal(err)
	}
	revision, err := repo.GetPackConfigRevision(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	if err = repo.PublishCatalogGeneration(ctx, "p", revision, c, "test", "test"); err != nil {
		t.Fatal(err)
	}
	return NewRouterWithService(service.New(db), "test"), db
}

func TestCatalogMetadataHelperEndpoints(t *testing.T) {
	handler, db := catalogHelperFixture(t)
	defer db.Close()
	read := func(path string, want int, code string) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Host = "127.0.0.1"
		handler.ServeHTTP(response, request)
		if response.Code != want {
			t.Fatalf("%s status=%d body=%s", path, response.Code, response.Body.String())
		}
		if want == http.StatusOK && response.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s cache=%q", path, response.Header().Get("Cache-Control"))
		}
		if code != "" {
			var failure struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil || failure.Error.Code != code {
				t.Fatalf("%s body=%s", path, response.Body.String())
			}
		}
		return response
	}
	decode := func(path string, into any) {
		t.Helper()
		if err := json.Unmarshal(read(path, http.StatusOK, "").Body.Bytes(), into); err != nil {
			t.Fatal(path, err)
		}
	}
	var stats service.CatalogStats
	decode("/api/packs/p/catalog/stats", &stats)
	if stats.Items != 4 || stats.Recipes != 1 || stats.CraftableItems != 1 || stats.Stale || stats.Generation == "" || stats.Completeness == "" {
		t.Fatal("stats must count the whole generation", stats)
	}
	var page service.CatalogResourcePage
	decode("/api/packs/p/catalog/resources?kind=item_model&registry=item&limit=1", &page)
	if page.Generation != stats.Generation {
		t.Fatal("helpers must agree with the resource page on one generation", page.Generation, stats.Generation)
	}
	decode("/api/packs/p/catalog/stats?generation="+page.Generation, &stats)
	var listing service.CatalogNamespaceListing
	decode("/api/packs/p/catalog/namespaces", &listing)
	want := []service.CatalogNamespaceItem{{NS: "minecraft", Count: 3}, {NS: "demo", Count: 1}}
	if listing.Generation != page.Generation || listing.Kind != "item_model" || listing.Registry != "item" || listing.NextCursor != "" {
		t.Fatal("namespace defaults must bind the current generation", listing)
	}
	if !reflect.DeepEqual(listing.Namespaces, want) {
		t.Fatal("namespaces must order by count then name", listing.Namespaces)
	}
	decode("/api/packs/p/catalog/namespaces?limit=1", &listing)
	if len(listing.Namespaces) != 1 || listing.Namespaces[0].NS != "minecraft" || listing.NextCursor == "" {
		t.Fatal("a bounded namespace page must offer a cursor", listing)
	}
	firstCursor := listing.NextCursor
	var second service.CatalogNamespaceListing
	decode("/api/packs/p/catalog/namespaces?limit=1&cursor="+url.QueryEscape(firstCursor), &second)
	if len(second.Namespaces) != 1 || second.Namespaces[0].NS != "demo" || second.NextCursor != "" {
		t.Fatal("namespace pagination must finish without repeats", second)
	}
	decode("/api/packs/p/catalog/namespaces?prefix=MINE", &listing)
	if len(listing.Namespaces) != 1 || listing.Namespaces[0].NS != "minecraft" || listing.Namespaces[0].Count != 3 {
		t.Fatal("namespace prefix matching stays case-insensitive", listing)
	}
	if body := read("/api/packs/p/catalog/namespaces?prefix=nothing", http.StatusOK, "").Body.String(); !strings.Contains(body, `"namespaces":[]`) {
		t.Fatal("an empty namespace page must serialize as an empty array", body)
	}
	var suggestions service.CatalogTagSuggestions
	decode("/api/packs/p/catalog/tag-suggestions", &suggestions)
	if suggestions.Registry != "item" || len(suggestions.Tags) != 2 || suggestions.Tags[0].ID != "demo:tools" || suggestions.Tags[0].Members != 2 || suggestions.Tags[1].ID != "minecraft:pickaxes" || suggestions.Tags[1].Members != 1 {
		t.Fatal("tag suggestions must rank by confirmed membership", suggestions)
	}
	decode("/api/packs/p/catalog/tag-suggestions?needle=pickaxe", &suggestions)
	if len(suggestions.Tags) != 1 || suggestions.Tags[0].ID != "minecraft:pickaxes" {
		t.Fatal("needle must narrow tag suggestions", suggestions)
	}
	const filters = "f=%23tools%3A1%2C%40mine%3A1"
	var counts service.CatalogFilterCountResult
	decode("/api/packs/p/catalog/filter-counts?"+filters+"&fmode=and", &counts)
	if counts.Generation != page.Generation || counts.Kind != "item_model" || counts.Registry != "item" {
		t.Fatal("condition counts must bind the generation and scope", counts)
	}
	if len(counts.Conditions) != 2 || counts.Conditions[0].Value != "tools" || counts.Conditions[1].Value != "mine" {
		t.Fatal("every enabled condition must come back in request order", counts.Conditions)
	}
	// The helper and the resource page must never disagree about one condition,
	// or the filter badge and the grid would show two numbers for one filter.
	wire := []string{"%23tools%3A1", "%40mine%3A1"}
	for i, condition := range counts.Conditions {
		if condition.Count < 1 {
			t.Fatal("condition counts must stay positive", counts.Conditions)
		}
		var measured service.CatalogResourcePage
		decode("/api/packs/p/catalog/resources?kind=item_model&registry=item&f="+wire[i]+"&total=1", &measured)
		if measured.Total == nil || *measured.Total != condition.Count {
			t.Fatal("condition count diverged from the resource page total", wire[i], measured.Total, condition)
		}
	}
	for _, mode := range []string{"and", "or"} {
		var combined service.CatalogFilterCountResult
		decode("/api/packs/p/catalog/filter-counts?"+filters+"&fmode="+mode, &combined)
		var measured service.CatalogResourcePage
		decode("/api/packs/p/catalog/resources?kind=item_model&registry=item&"+filters+"&fmode="+mode+"&total=1", &measured)
		if measured.Total == nil || *measured.Total != combined.Combined {
			t.Fatal("combined count must equal the paged query", mode, combined.Combined, measured.Total)
		}
	}
	// The helper has no free-text parameter, so q must not silently change numbers.
	var withText service.CatalogFilterCountResult
	decode("/api/packs/p/catalog/filter-counts?"+filters+"&fmode=and&q=bamboo", &withText)
	if withText.Combined != counts.Combined || len(withText.Conditions) != len(counts.Conditions) {
		t.Fatal("filter-counts must ignore q instead of mixing it in", withText, counts)
	}
	// The workbench validates these exact live bodies through zod
	// (apps/web3/tests/catalog-metadata-parity.test.mjs), so the recorded shape
	// here is the client contract. Only the generation ID is replaced: it is
	// per-database, and the client checks it is a non-empty string.
	recording := map[string]string{
		"stats":          "/api/packs/p/catalog/stats",
		"namespaces":     "/api/packs/p/catalog/namespaces",
		"tagSuggestions": "/api/packs/p/catalog/tag-suggestions?needle=pickaxe",
		"filterCounts":   "/api/packs/p/catalog/filter-counts?" + filters + "&fmode=and",
	}
	observed := map[string]any{}
	for name, path := range recording {
		var body map[string]any
		decode(path, &body)
		generation, ok := body["generation"].(string)
		if !ok || generation == "" {
			t.Fatal(path, "every helper body must pin one generation", body)
		}
		body["generation"] = "<generation>"
		observed[name] = body
	}
	recorded, readErr := os.ReadFile(filepath.Join("..", "..", "..", "web3", "src", "api", "fixtures", "catalog-metadata-helpers.json"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	var expected map[string]any
	if err := json.Unmarshal(recorded, &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(observed, expected) {
		dumped, _ := json.Marshal(observed)
		t.Fatalf("the committed web3 HTTP fixture is stale, live bodies are:\n%s", dumped)
	}
	mixed := "f="
	for i := 0; i < 17; i++ {
		if i > 0 {
			mixed += "%2C"
		}
		mixed += fmt.Sprintf("term_%02d:1", i)
	}
	for _, path := range []string{
		"/api/packs/p/catalog/stats?generation=" + strings.Repeat("g", 257),
		"/api/packs/p/catalog/namespaces?limit=0",
		"/api/packs/p/catalog/namespaces?limit=abc",
		"/api/packs/p/catalog/namespaces?limit=201",
		"/api/packs/p/catalog/namespaces?registry=Bad",
		"/api/packs/p/catalog/namespaces?kind=a%2Fb",
		"/api/packs/p/catalog/namespaces?cursor=bad",
		"/api/packs/p/catalog/namespaces?limit=2&cursor=" + url.QueryEscape(firstCursor),
		"/api/packs/p/catalog/namespaces?prefix=" + strings.Repeat("x", 161),
		"/api/packs/p/catalog/tag-suggestions?limit=0",
		"/api/packs/p/catalog/tag-suggestions?limit=101",
		"/api/packs/p/catalog/tag-suggestions?registry=%2F",
		"/api/packs/p/catalog/tag-suggestions?needle=%00",
		"/api/packs/p/catalog/filter-counts",
		"/api/packs/p/catalog/filter-counts?f=%23tools%3A0",
		"/api/packs/p/catalog/filter-counts?" + filters + "&fmode=broken",
		"/api/packs/p/catalog/filter-counts?" + mixed,
	} {
		read(path, http.StatusBadRequest, "invalid_argument")
	}
	read("/api/packs/p/catalog/stats?generation=missing", http.StatusConflict, "catalog_cursor_conflict")
	read("/api/packs/q/catalog/stats", http.StatusConflict, "catalog_not_built")
	read("/api/packs/missing/catalog/namespaces", http.StatusNotFound, "pack_not_found")
	if _, err := db.Exec(`UPDATE catalog_generations SET query_version='' WHERE pack_id='p'`); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/packs/p/catalog/stats", "/api/packs/p/catalog/namespaces", "/api/packs/p/catalog/tag-suggestions", "/api/packs/p/catalog/filter-counts?" + filters} {
		read(path, http.StatusConflict, "catalog_query_not_built")
	}
}
