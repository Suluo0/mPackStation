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
	"strings"
	"testing"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

// TestCatalogIconBytesEndpoint locks the icon byte transport. The four ways a generation
// can hold no bytes must answer with four distinct codes, only the state that recorded an
// address may put bytes on the wire, and the cache headers must tell a pinned generation
// apart from a read that follows the current catalog.
func TestCatalogIconBytesEndpoint(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "icon-bytes-http.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	for _, statement := range []string{
		`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('p','Pack',1,1,1),('q','Unbuilt',1,1,1)`,
		`INSERT INTO pack_mods(id,pack_id,source,display_name,status,added_at,updated_at) VALUES('mod','p','local','Demo','installed',1,1)`,
	} {
		if _, err = db.Exec(statement); err != nil {
			t.Fatal(statement, err)
		}
	}
	// Only one icon's bytes are durable in this generation: the addressed key owns a blob
	// the store can open, the legacy key ships a ready row whose bytes were never
	// addressed, the failed key ships the renderer's reason, and the unattempted key
	// ships no icon row at all.
	blobs, err := blobstore.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("icon-bytes")
	digest, size, err := blobs.Put(bytes.NewReader(body))
	if err != nil || size != int64(len(body)) {
		t.Fatalf("put: %v %d", err, size)
	}
	location, err := blobs.Location(digest)
	if err != nil {
		t.Fatal(err)
	}
	item := func(id, status, reason string) store.CatalogItem {
		return store.CatalogItem{ID: id, Evidence: "reference", IconStatus: status, IconReason: reason, Names: []store.CatalogName{{Locale: "zh_cn", Name: id}}}
	}
	c := store.Catalog{BuiltAt: 2,
		Items: []store.CatalogItem{item("demo:addressed", "ready", ""), item("demo:legacy", "ready", ""), item("demo:failed", "missing", "requires_tint"), item("demo:unattempted", "pending", "")},
		Icons: []store.CatalogIcon{
			{ItemID: "demo:addressed", Mime: "image/png", Source: "generated", Data: body, Width: 16, Height: 16, SHA1: digest, Location: location},
			{ItemID: "demo:legacy", Mime: "image/png", Source: "generated", Data: []byte("older-bytes"), Width: 16, Height: 16},
		},
	}
	repo := store.NewRepository(db)
	state, err := repo.ReadCatalogState(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	c.Revision = state.SourceRevision
	if err = repo.ReplaceCatalog(ctx, "p", c, "icon-bytes"); err != nil {
		t.Fatal(err)
	}
	revision, err := repo.GetPackConfigRevision(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	if err = repo.PublishCatalogGeneration(ctx, "p", revision, c, "test", "icon-bytes"); err != nil {
		t.Fatal(err)
	}
	handler := NewRouterWithService(service.New(db), "test")

	request := func(path string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		routed := httptest.NewRequest(http.MethodGet, path, nil)
		routed.Host = "127.0.0.1"
		handler.ServeHTTP(response, routed)
		return response
	}
	fail := func(path string, response *httptest.ResponseRecorder, want int, code string) {
		t.Helper()
		if response.Code != want {
			t.Fatalf("%s status=%d body=%s", path, response.Code, response.Body.String())
		}
		if want == http.StatusOK {
			return
		}
		var failure struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil || failure.Error.Code != code {
			t.Fatalf("%s body=%s", path, response.Body.String())
		}
	}
	sum := sha256.Sum256(body)
	fingerprint := hex.EncodeToString(sum[:])
	var names service.CatalogNamesResponse
	if err := json.Unmarshal(request("/api/packs/p/catalog/names?ids=demo:addressed,demo:legacy,demo:failed,demo:unattempted").Body.Bytes(), &names); err != nil {
		t.Fatal(err)
	}
	if len(names.Resolved) != 4 {
		t.Fatalf("the fixture must publish four keys, got %#v", names.Resolved)
	}
	keyID := map[string]string{}
	for _, resolved := range names.Resolved {
		keyID[resolved.ID] = resolved.KeyID
	}
	generation := names.Generation
	// The legacy item-id icon route can be pinned too, so old consumers that
	// still use item IDs do not silently follow a newer catalog generation.
	for _, path := range []string{
		"/api/packs/p/catalog/icon?itemId=demo%3Aaddressed",
		"/api/packs/p/catalog/icon?itemId=demo%3Aaddressed&generation=" + url.QueryEscape(generation),
	} {
		response := request(path)
		fail(path, response, http.StatusOK, "")
		if response.Body.String() != string(body) {
			t.Fatalf("%s body=%q", path, response.Body.String())
		}
	}
	if cache := request("/api/packs/p/catalog/icon?itemId=demo%3Aaddressed").Header().Get("Cache-Control"); cache != "private, no-store" {
		t.Fatalf("unpinned legacy icon cache=%q", cache)
	}
	if cache := request("/api/packs/p/catalog/icon?itemId=demo%3Aaddressed&generation=" + url.QueryEscape(generation)).Header().Get("Cache-Control"); cache != "private, max-age=31536000, immutable" {
		t.Fatalf("pinned legacy icon cache=%q", cache)
	}
	fail("unknown generation on legacy icon route",
		request("/api/packs/p/catalog/icon?itemId=demo%3Aaddressed&generation=absent"),
		http.StatusConflict, "catalog_stale")
	iconPath := func(id string, pin bool) string {
		path := "/api/packs/p/catalog/resources/" + url.PathEscape(keyID[id]) + "/icon"
		if pin {
			return path + "?generation=" + url.QueryEscape(generation)
		}
		return path
	}

	// The addressed key serves its own bytes, with the fingerprint the row recorded.
	for _, path := range []string{iconPath("demo:addressed", false), iconPath("demo:addressed", true)} {
		response := request(path)
		fail(path, response, http.StatusOK, "")
		if response.Body.String() != string(body) {
			t.Fatalf("%s body=%q", path, response.Body.String())
		}
		if response.Header().Get("Content-Type") != "image/png" || response.Header().Get("X-Content-Type-Options") != "nosniff" || response.Header().Get("ETag") != `"`+fingerprint+`"` {
			t.Fatalf("%s headers=%v", path, response.Header())
		}
	}
	// Only a pinned generation can be cached: an unpinned read follows the current catalog
	// and its bytes can be replaced by the next rebuild.
	if cache := request(iconPath("demo:addressed", false)).Header().Get("Cache-Control"); cache != "private, no-store" {
		t.Fatalf("unpinned icon cache=%q", cache)
	}
	if cache := request(iconPath("demo:addressed", true)).Header().Get("Cache-Control"); cache != "private, max-age=31536000, immutable" {
		t.Fatalf("pinned icon cache=%q", cache)
	}
	// Each no-byte state keeps its own code: none of them is "this item has no icon".
	fail(iconPath("demo:legacy", false), request(iconPath("demo:legacy", false)), http.StatusNotFound, "icon_bytes_unrecorded")
	fail(iconPath("demo:failed", false), request(iconPath("demo:failed", false)), http.StatusNotFound, "icon_failed")
	fail(iconPath("demo:unattempted", false), request(iconPath("demo:unattempted", false)), http.StatusNotFound, "icon_not_recorded")
	// A pinned generation that never published the key does not borrow the current one.
	fail(iconPath("demo:unattempted", true), request(iconPath("demo:unattempted", true)), http.StatusNotFound, "icon_not_recorded")
	unpublished := "/api/packs/p/catalog/resources/key-never-published/icon"
	fail(unpublished, request(unpublished), http.StatusNotFound, "catalog_key_not_found")
	unknownGeneration := iconPath("demo:addressed", false) + "?generation=absent"
	fail(unknownGeneration, request(unknownGeneration), http.StatusConflict, "catalog_cursor_conflict")
	fail("long key id", request("/api/packs/p/catalog/resources/"+strings.Repeat("k", 257)+"/icon"), http.StatusBadRequest, "invalid_argument")
	fail("unbuilt pack", request("/api/packs/q/catalog/resources/"+url.PathEscape(keyID["demo:addressed"])+"/icon"), http.StatusConflict, "catalog_not_built")
	fail("absent pack", request("/api/packs/absent/catalog/resources/"+url.PathEscape(keyID["demo:addressed"])+"/icon"), http.StatusNotFound, "pack_not_found")
	// The recorded address is a promise about this machine's files: when the blob is gone
	// the answer is a conflict, not an empty image and not "this item has no icon".
	if err = os.Remove(filepath.Join(dir, filepath.FromSlash(location))); err != nil {
		t.Fatal(err)
	}
	fail(iconPath("demo:addressed", false), request(iconPath("demo:addressed", false)), http.StatusConflict, "icon_blob_unavailable")
}
