package httpapi

import (
	"context"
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

// TestCatalogTagMembersEndpoint locks the tag-member read at the wire level: the
// page must agree with the browse page and the detail read for the same keys, the
// cursor must stay bound to its own conditions, and the two states of member
// evidence must stay distinguishable.
func TestCatalogTagMembersEndpoint(t *testing.T) {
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
	// The web3 boundary parses these live bodies through zod
	// (apps/web3/tests/catalog-tag-members-contract.test.mjs), so the recorded shape
	// here is the client contract. Only per-database ids are placeholdered, and each
	// body is recorded at the moment the assertions above observed it.
	observed := map[string]any{}
	record := func(name, path string) {
		t.Helper()
		var body map[string]any
		decode(path, &body)
		generation, ok := body["generation"].(string)
		if !ok || generation == "" {
			t.Fatal(path, "every member body must pin one generation", body)
		}
		body["generation"] = "<generation>"
		// The cursor embeds the generation id, so it is not stable across databases.
		if cursor, ok := body["nextCursor"].(string); ok && cursor != "" {
			body["nextCursor"] = "<cursor>"
		}
		observed[name] = body
	}
	var suggestions service.CatalogTagSuggestions
	decode("/api/packs/p/catalog/tag-suggestions?registry=item&limit=20", &suggestions)
	if len(suggestions.Tags) != 2 {
		t.Fatal("fixture must publish two item tags", suggestions)
	}
	byTag := map[string]string{}
	for _, tag := range suggestions.Tags {
		byTag[tag.ID] = tag.KeyID
	}
	var page service.CatalogResourcePage
	decode("/api/packs/p/catalog/resources?kind=item_model&registry=item&limit=50", &page)
	summaryByKey := map[string]service.CatalogResourceSummary{}
	for _, row := range page.Resources {
		summaryByKey[row.KeyID] = row
	}
	toolsKey := byTag["demo:tools"]
	var members service.CatalogTagMemberPage
	decode("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&total=1", &members)
	if members.Generation != page.Generation || members.Stale || members.Completeness == "" || members.Locale != "zh_cn" {
		t.Fatal("member page must bind the current generation", members)
	}
	if members.TagKeyID != toolsKey || members.TagID != "demo:tools" || members.Kind != "tag" || members.Registry != "item" || members.Limit != 50 {
		t.Fatal("tag identity must come from the published row", members)
	}
	if len(members.Members) != 2 || members.NextCursor != "" || members.Total == nil || *members.Total != 2 {
		t.Fatal("the whole member set must fit one page with a counted total", members)
	}
	// A member row is the same projection the browse page showed for that key, minus
	// the relation list this read never performs.
	for _, member := range members.Members {
		row, ok := summaryByKey[member.KeyID]
		if !ok {
			t.Fatalf("member key is absent from the browse page %#v", member)
		}
		if member.ID != row.ID || member.Kind != row.Kind || member.Registry != row.Registry || member.DisplayName != row.DisplayName || member.ResolvedLocale != row.ResolvedLocale {
			t.Fatalf("member display drifted from the page %#v %#v", member, row)
		}
		if member.Type != row.Type || member.Availability != row.Availability || member.SourceID != row.SourceID || member.SourceName != row.SourceName {
			t.Fatalf("member source drifted from the page %#v %#v", member, row)
		}
		if member.DefinitionID != row.DefinitionID || member.DefinitionPath != row.DefinitionPath {
			t.Fatalf("member definition identity drifted from the page %#v %#v", member, row)
		}
		var detail service.CatalogResourceDetailView
		decode("/api/packs/p/catalog/resources/"+url.PathEscape(member.KeyID)+"?generation="+url.QueryEscape(page.Generation), &detail)
		if detail.ID != member.ID || detail.DisplayName != member.DisplayName || detail.Availability != member.Availability {
			t.Fatalf("member and detail disagree about the same key %#v %#v", member, detail)
		}
		if member.Certainty != "confirmed" {
			t.Fatalf("membership certainty must be forwarded as published %#v", member)
		}
		// These tags are catalog-only in this fixture, so the generation records no
		// definition evidence for them. Evidence attached to a real parsed tag
		// definition is covered in the store test against the project parse pipeline
		// (internal/store/catalog_query_tag_members_test.go).
		if member.Evidence == nil || len(member.Evidence) != 0 || member.EvidenceTruncated {
			t.Fatalf("an evidence-free membership must be an empty array %#v", member)
		}
	}
	bamboo := members.Members[0]
	if bamboo.ID == "demo:hinge" {
		bamboo = members.Members[1]
	}
	if bamboo.ID != "minecraft:bamboo" || bamboo.Icon.Status != "ready" || bamboo.Icon.Width != 16 || bamboo.Icon.InputSHA256 == "" || bamboo.Icon.Reason != "" {
		t.Fatalf("the icon-bearing member must report ready with no reason %#v", bamboo)
	}
	// The member that failed to render reports the failure this generation recorded,
	// and the sibling tag's member, which the build never attempted, stays 'none'.
	for _, member := range members.Members {
		if member.ID == "demo:hinge" && (member.Icon.Status != "missing" || member.Icon.Reason != "unsupported_model" || member.Icon.RendererVersion != "item-icon-v3" || member.Icon.Mime != "" || member.Icon.InputSHA256 != "") {
			t.Fatalf("a failed member icon must report the attempt and its reason %#v", member.Icon)
		}
	}
	// Paging with a bound cursor reproduces the same two rows in the same order.
	record("members", "/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&total=1&locale=zh_cn")
	var first service.CatalogTagMemberPage
	decode("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&limit=1", &first)
	if len(first.Members) != 1 || first.NextCursor == "" || first.Total != nil {
		t.Fatal("a full page must offer a cursor and no unrequested total", first)
	}
	record("firstPage", "/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&limit=1&locale=zh_cn")
	if len(first.Members[0].Evidence) != 0 {
		t.Fatal("evidence must stay an array on a paged member", first.Members[0])
	}
	var second service.CatalogTagMemberPage
	decode("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&limit=1&cursor="+url.QueryEscape(first.NextCursor), &second)
	if len(second.Members) != 1 || second.NextCursor != "" {
		t.Fatal("the last page must end the walk", second)
	}
	if second.Members[0].KeyID == first.Members[0].KeyID {
		t.Fatal("the cursor repeated a member", first.Members[0].KeyID)
	}
	if got := []string{first.Members[0].KeyID, second.Members[0].KeyID}; !reflect.DeepEqual(got, []string{members.Members[0].KeyID, members.Members[1].KeyID}) {
		t.Fatalf("paged order differs from the single page order %v %#v", got, members.Members)
	}
	// The sibling tag answers for itself and never shows the other tag's members.
	var pickaxes service.CatalogTagMemberPage
	decode("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(byTag["minecraft:pickaxes"])+"&total=1", &pickaxes)
	if len(pickaxes.Members) != 1 || pickaxes.Members[0].ID != "minecraft:chest" || pickaxes.Total == nil || *pickaxes.Total != 1 {
		t.Fatal("each tag must page only its own members", pickaxes)
	}
	if pickaxes.Members[0].Icon != (service.CatalogIconStatus{Status: "none"}) {
		t.Fatalf("a member the build never attempted must claim no icon facts %#v", pickaxes.Members[0].Icon)
	}
	record("sibling", "/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(byTag["minecraft:pickaxes"])+"&total=1&locale=en_us")
	// A pinned generation is echoed back and marked stale once the catalog is rebuilt.
	repo := store.NewRepository(db)
	ctx := context.Background()
	state, err := repo.ReadCatalogState(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	named := func(id, name string) store.CatalogItem {
		return store.CatalogItem{ID: id, Evidence: "reference", IconStatus: "missing", Names: []store.CatalogName{{Locale: "zh_cn", Name: name}}}
	}
	next := store.Catalog{BuiltAt: 3, Revision: state.SourceRevision, Items: []store.CatalogItem{named("minecraft:bamboo", "新竹")},
		Tags: []store.CatalogTag{{ID: "demo:tools", Registry: "item", Status: "resolved", Members: []string{"minecraft:bamboo"}}}}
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
	var pinned service.CatalogTagMemberPage
	decode("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&generation="+url.QueryEscape(page.Generation), &pinned)
	if pinned.Generation != page.Generation || !pinned.Stale || len(pinned.Members) != 2 || pinned.Members[0].DisplayName == "新竹" {
		t.Fatal("a pinned member page must keep the old generation's rows", pinned)
	}
	record("pinned", "/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&generation="+url.QueryEscape(page.Generation)+"&locale=zh_cn")
	var current service.CatalogTagMemberPage
	decode("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey), &current)
	if current.Generation == page.Generation || current.Stale || len(current.Members) != 1 || current.Members[0].DisplayName != "新竹" {
		t.Fatal("the current generation must answer for itself", current)
	}
	record("current", "/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&total=1&locale=zh_cn")
	// The old cursor belongs to a generation this pack no longer reports as current,
	// so replaying it against the newest version is a conflict rather than a silent
	// continuation.
	read("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&limit=1&cursor="+url.QueryEscape(first.NextCursor), 409, "catalog_cursor_conflict")
	// Bad input is rejected before the catalog is consulted; a key that is not a tag
	// is the same 404 as a key that does not exist, so the error code leaks nothing.
	read("/api/packs/p/catalog/tag-members", 400, "invalid_argument")
	read("/api/packs/p/catalog/tag-members?tagKeyId=", 400, "invalid_argument")
	read("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(strings.Repeat("k", 257)), 400, "invalid_argument")
	read("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&limit=0", 400, "invalid_argument")
	read("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&limit=abc", 400, "invalid_argument")
	read("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&limit=201", 400, "invalid_argument")
	read("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&total=2", 400, "invalid_argument")
	read("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&locale=zh+cn", 400, "invalid_argument")
	read("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&cursor=not-a-cursor", 400, "invalid_argument")
	read("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(page.Resources[0].KeyID), 404, "catalog_key_not_found")
	read("/api/packs/p/catalog/tag-members?tagKeyId=key-does-not-exist", 404, "catalog_key_not_found")
	read("/api/packs/p/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey)+"&generation=absent", 409, "catalog_cursor_conflict")
	read("/api/packs/q/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey), 409, "catalog_not_built")
	read("/api/packs/absent/catalog/tag-members?tagKeyId="+url.QueryEscape(toolsKey), 404, "pack_not_found")
	fixture := filepath.Join("..", "..", "..", "web3", "src", "api", "fixtures", "catalog-tag-members.json")
	recordWeb3Fixture(t, fixture, observed)
	recorded, readErr := os.ReadFile(fixture)
	if readErr != nil {
		t.Fatal(readErr)
	}
	var expected map[string]any
	if err = json.Unmarshal(recorded, &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(observed, expected) {
		dumped, _ := json.Marshal(observed)
		t.Fatalf("the committed web3 HTTP fixture is stale, live bodies are:\n%s", dumped)
	}
}
