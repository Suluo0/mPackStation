package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

// recordWeb3Fixture rewrites a committed web3 fixture from the live bodies observed by
// the caller, and only when MPACK_RECORD_WEB3_FIXTURES=1 asks for it. Every other run
// compares instead, so neither a test nor a hand edit can pass off an invented server
// response as a capture.
func recordWeb3Fixture(t *testing.T, path string, observed map[string]any) {
	t.Helper()
	if os.Getenv("MPACK_RECORD_WEB3_FIXTURES") != "1" {
		return
	}
	buffer := &bytes.Buffer{}
	encoder := json.NewEncoder(buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(observed); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buffer.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestCatalogResourceDetailAndNamesEndpoints locks the H02 read ports at the wire
// level: a detail response must equal the page row it came from, and batch names
// must resolve order, scope, missing IDs and icon status from one generation.
func TestCatalogResourceDetailAndNamesEndpoints(t *testing.T) {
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
	var page service.CatalogResourcePage
	decode("/api/packs/p/catalog/resources?kind=item_model&registry=item&limit=50", &page)
	if len(page.Resources) != 4 {
		t.Fatal("fixture must publish four item rows", page)
	}
	byID := map[string]service.CatalogResourceSummary{}
	for _, item := range page.Resources {
		byID[item.ID] = item
	}
	// Every page row must survive a detail round-trip unchanged, in both the
	// requested locale and the fallback locale.
	for _, locale := range []string{"zh_cn", "en_us"} {
		reread := service.CatalogResourcePage{}
		decode("/api/packs/p/catalog/resources?kind=item_model&registry=item&limit=50&locale="+locale, &reread)
		for _, row := range reread.Resources {
			var detail service.CatalogResourceDetailView
			decode("/api/packs/p/catalog/resources/"+url.PathEscape(row.KeyID)+"?generation="+reread.Generation+"&locale="+locale, &detail)
			if !reflect.DeepEqual(detail.CatalogResourceSummary, row) {
				t.Fatalf("detail drifted from its page row %s/%s\n got %#v\nwant %#v", locale, row.KeyID, detail.CatalogResourceSummary, row)
			}
			if detail.Generation != reread.Generation || detail.Stale != reread.Stale || detail.Completeness != reread.Completeness || detail.Locale != locale {
				t.Fatalf("detail envelope must repeat the page version %s %#v", locale, detail)
			}
		}
	}
	var recipe service.CatalogResourcePage
	decode("/api/packs/p/catalog/resources?kind=recipe&registry=recipe", &recipe)
	if len(recipe.Resources) != 1 {
		t.Fatal("fixture must publish one recipe", recipe)
	}
	var detail service.CatalogResourceDetailView
	decode("/api/packs/p/catalog/resources/"+url.PathEscape(recipe.Resources[0].KeyID), &detail)
	if !reflect.DeepEqual(detail.Relations, recipe.Resources[0].Relations) || len(detail.Relations) != 2 {
		t.Fatal("detail must keep the page's relation evidence", detail.Relations, recipe.Resources[0].Relations)
	}
	for _, rel := range detail.Relations {
		if rel.Role == "" || rel.Kind == "" || rel.ID == "" || rel.Certainty == "" {
			t.Fatalf("relation lost its evidence fields %#v", rel)
		}
	}
	if detail.Relations[1].Count != 1 || detail.Relations[1].ID != "minecraft:stick" {
		t.Fatalf("relation order or counts drifted %#v", detail.Relations)
	}
	// The name fallback is the page's chain, so an en_us-only request shows the ID.
	bamboo := byID["minecraft:bamboo"]
	if bamboo.DisplayName != "Bamboo" {
		t.Fatal("fixture names must be zh_cn", bamboo)
	}
	var fallback service.CatalogNamesResponse
	decode("/api/packs/p/catalog/names?ids=minecraft:bamboo&locale=en_us", &fallback)
	if len(fallback.Resolved) != 1 || fallback.Resolved[0].DisplayName != "minecraft:bamboo" || fallback.Resolved[0].ResolvedLocale != "" {
		t.Fatal("batch names must fall back to the resource id", fallback)
	}
	var names service.CatalogNamesResponse
	decode("/api/packs/p/catalog/names?ids=minecraft:stick,minecraft:bamboo,minecraft:bamboo,demo:never", &names)
	if names.Generation != page.Generation || names.Stale || names.Completeness == "" || names.Locale != "zh_cn" || names.Kind != "item_model" || names.Registry != "item" {
		t.Fatal("batch must bind the current generation and default scope", names)
	}
	if len(names.Resolved) != 2 || names.Resolved[0].ID != "minecraft:stick" || names.Resolved[1].ID != "minecraft:bamboo" {
		t.Fatalf("batch must deduplicate and keep request order %#v", names.Resolved)
	}
	if !reflect.DeepEqual(names.Missing, []string{"demo:never"}) {
		t.Fatalf("unpublished ids belong in missing %#v", names.Missing)
	}
	if names.Resolved[1].KeyID != bamboo.KeyID {
		t.Fatal("resolved key id must be the published key", names.Resolved[1], bamboo.KeyID)
	}
	sum := sha256.Sum256([]byte("helper-icon"))
	ready := names.Resolved[1].Icon
	if names.Resolved[1].ID != "minecraft:bamboo" || ready.Status != "ready" || ready.Mime != "image/png" || ready.Width != 16 || ready.Height != 16 || ready.RendererVersion != "item-icon-v3" || ready.InputSHA256 != hex.EncodeToString(sum[:]) || ready.Reason != "" {
		t.Fatalf("a published icon must report its row and no reason %#v", ready)
	}
	// A failed render is a fact this generation published: the status, the renderer's
	// reason and the version that tried, with no byte facts to go with them.
	failed := names.Resolved[0].Icon
	if names.Resolved[0].ID != "minecraft:stick" || failed.Status != "missing" || failed.Reason != "missing_texture" || failed.RendererVersion != "item-icon-v3" || failed.Mime != "" || failed.Width != 0 || failed.Height != 0 || failed.InputSHA256 != "" {
		t.Fatalf("a failed icon must report the attempt and its reason %#v", failed)
	}
	// Scope separates the same ID's content kinds: a tag ID resolves only as a tag.
	var tags service.CatalogNamesResponse
	decode("/api/packs/p/catalog/names?ids=demo:tools&kind=tag&registry=item", &tags)
	if len(tags.Resolved) != 1 || tags.Resolved[0].KeyID == "" || tags.Kind != "tag" || len(tags.Missing) != 0 {
		t.Fatal("tag scope drifted", tags)
	}
	if tags.Resolved[0].Icon != (service.CatalogIconStatus{Status: "none"}) {
		t.Fatalf("a key with no catalog_icons row must claim no icon facts %#v", tags.Resolved[0].Icon)
	}
	var asItem service.CatalogNamesResponse
	decode("/api/packs/p/catalog/names?ids=demo:tools", &asItem)
	if len(asItem.Resolved) != 0 || !reflect.DeepEqual(asItem.Missing, []string{"demo:tools"}) {
		t.Fatal("an item_model scope must not borrow the tag row", asItem)
	}
	read("/api/packs/q/catalog/names?ids=demo:tools&kind=tag&registry=item", 409, "catalog_not_built")
	read("/api/packs/p/catalog/names", 400, "invalid_argument")
	read("/api/packs/p/catalog/names?ids=", 400, "invalid_argument")
	read("/api/packs/p/catalog/names?ids=minecraft:stick,,minecraft:bamboo", 400, "invalid_argument")
	read("/api/packs/p/catalog/names?ids=not-an-id", 400, "invalid_argument")
	read("/api/packs/p/catalog/names?ids=minecraft:stick&kind="+url.QueryEscape("a/b"), 400, "invalid_argument")
	read("/api/packs/p/catalog/names?ids=minecraft:stick&locale="+url.QueryEscape("zh cn"), 400, "invalid_argument")
	read("/api/packs/p/catalog/names?ids="+url.QueryEscape(strings.Repeat("a:b,", 200)+"a:b"), 400, "invalid_argument")
	read("/api/packs/p/catalog/names?ids=minecraft:stick&generation=absent", 409, "catalog_cursor_conflict")
	read("/api/packs/p/catalog/names?ids=minecraft:stick&generation="+url.QueryEscape(page.Generation+"x"), 409, "catalog_cursor_conflict")
	read("/api/packs/absent/catalog/names?ids=minecraft:stick", 404, "pack_not_found")
	read("/api/packs/p/catalog/resources/key-does-not-exist", 404, "catalog_key_not_found")
	read("/api/packs/absent/catalog/resources/"+url.PathEscape(bamboo.KeyID), 404, "pack_not_found")
	read("/api/packs/p/catalog/resources/"+url.PathEscape(bamboo.KeyID)+"?generation=absent", 409, "catalog_cursor_conflict")
	read("/api/packs/p/catalog/resources/"+url.PathEscape(bamboo.KeyID)+"?locale=bad", 400, "invalid_argument")
	// The web3 boundary parses these exact live bodies through zod
	// (apps/web3/tests/catalog-detail-contract.test.mjs), so the recorded shape here
	// is the client contract. Only the per-database generation id is replaced.
	recording := map[string]string{
		"detail":       "/api/packs/p/catalog/resources/" + url.PathEscape(bamboo.KeyID) + "?locale=en_us",
		"names":        "/api/packs/p/catalog/names?ids=minecraft:stick,minecraft:bamboo,demo:never",
		"tagNames":     "/api/packs/p/catalog/names?ids=demo:tools&kind=tag&registry=item",
		"recipeDetail": "/api/packs/p/catalog/resources/" + url.PathEscape(recipe.Resources[0].KeyID),
	}
	observed := map[string]any{}
	for name, path := range recording {
		var body map[string]any
		decode(path, &body)
		generation, ok := body["generation"].(string)
		if !ok || generation == "" {
			t.Fatal(path, "every detail body must pin one generation", body)
		}
		body["generation"] = "<generation>"
		observed[name] = body
	}
	fixture := filepath.Join("..", "..", "..", "web3", "src", "api", "fixtures", "catalog-resource-detail.json")
	recordWeb3Fixture(t, fixture, observed)
	recorded, readErr := os.ReadFile(fixture)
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
	// A rebuild must not move a pinned detail read: the old generation keeps its
	// own name and the new key stays a 404 there instead of following the catalog.
	repo := store.NewRepository(db)
	ctx := context.Background()
	state, err := repo.ReadCatalogState(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	named := func(id, name string) store.CatalogItem {
		return store.CatalogItem{ID: id, Evidence: "reference", IconStatus: "missing", Names: []store.CatalogName{{Locale: "zh_cn", Name: name}}}
	}
	next := store.Catalog{BuiltAt: 3, Revision: state.SourceRevision, Items: []store.CatalogItem{named("minecraft:bamboo", "新竹"), named("demo:late", "后物")}}
	if err = repo.ReplaceCatalog(ctx, "p", next, "second"); err != nil {
		t.Fatal(err)
	}
	revision, err := repo.GetPackConfigRevision(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	if err = repo.PublishCatalogGeneration(ctx, "p", revision, next, "test", "second"); err != nil {
		t.Fatal(err)
	}
	var pinned service.CatalogResourceDetailView
	decode("/api/packs/p/catalog/resources/"+url.PathEscape(bamboo.KeyID)+"?generation="+url.QueryEscape(page.Generation), &pinned)
	if pinned.Generation != page.Generation || !pinned.Stale || pinned.DisplayName != "Bamboo" {
		t.Fatal("pinned detail must keep the old generation's facts", pinned)
	}
	var current service.CatalogResourceDetailView
	decode("/api/packs/p/catalog/resources/"+url.PathEscape(bamboo.KeyID), &current)
	if current.Generation == page.Generation || current.Stale || current.DisplayName != "新竹" {
		t.Fatal("unpinned detail must follow the current generation", current)
	}
	var late service.CatalogNamesResponse
	decode("/api/packs/p/catalog/names?ids=demo:late&generation="+url.QueryEscape(page.Generation), &late)
	if len(late.Resolved) != 0 || !reflect.DeepEqual(late.Missing, []string{"demo:late"}) {
		t.Fatal("a key published later must stay missing in the pinned generation", late)
	}
	decode("/api/packs/p/catalog/names?ids=demo:late", &late)
	if len(late.Resolved) != 1 || late.Resolved[0].DisplayName != "后物" || late.Resolved[0].Icon.Status != "none" {
		t.Fatal("the current generation must resolve the new key with no icon row", late)
	}
	lateKey := late.Resolved[0].KeyID
	read("/api/packs/p/catalog/resources/"+url.PathEscape(lateKey)+"?generation="+url.QueryEscape(page.Generation), 404, "catalog_key_not_found")
}
