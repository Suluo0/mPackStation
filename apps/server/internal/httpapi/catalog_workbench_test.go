package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

func TestCatalogWorkbenchProjectionAndScopedItemDetails(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('p','Pack',1,1,1)`); err != nil {
		t.Fatal(err)
	}
	translations := []store.CatalogName{{Locale: "zh_cn", Name: "铁锭", Key: "item.demo.iron", Source: "demo"},
		{Locale: "en_us", Name: "Iron", Key: "item.demo.iron", Source: "demo"},
		{Locale: "fr_fr", Name: "Fer", Key: "item.demo.iron", Source: "demo"}}
	catalog := store.Catalog{Revision: 1, BuiltAt: 2, Warnings: []string{},
		Items:  []store.CatalogItem{{ID: "demo:iron", Names: translations, Source: "demo", Evidence: "model", IconStatus: "missing"}},
		Blocks: []store.CatalogBlock{{ID: "demo:block", Source: "demo", Evidence: "model", Names: translations}},
		Tags: []store.CatalogTag{
			{Registry: "item", ID: "demo:shared", Status: "resolved", Names: translations, Diagnostics: []string{}, Members: []string{"demo:iron"}},
			{Registry: "block", ID: "demo:shared", Status: "resolved", Names: translations, Diagnostics: []string{}, Members: []string{"demo:block"}},
		},
		Recipes: []store.CatalogRecipe{{ID: "demo:recipe", Type: "demo:machine", Source: "demo", Path: "recipe.json", Status: "parsed",
			Payload: json.RawMessage(`{"type":"demo:machine","time":42,"input":{"item":"demo:iron"}}`), Diagnostics: []string{},
			Refs: []store.CatalogRecipeRef{{Role: "input", Kind: "item_tag", ID: "demo:shared", Count: 1}, {Role: "output", Kind: "item", ID: "demo:iron", Count: 2}}}},
	}
	catalog.Blocks[0].Names = append(append([]store.CatalogName{}, translations...), store.CatalogName{Locale: "de_de", Name: "Block", Key: "block.demo.block", Source: "demo"})
	catalog.Tags[0].Names = append(append([]store.CatalogName{}, translations...), store.CatalogName{Locale: "ja_jp", Name: "鉄", Key: "tag.demo.shared", Source: "demo"})
	repo := store.NewRepository(db)
	if err = repo.ReplaceCatalog(context.Background(), "p", catalog, "test"); err != nil {
		t.Fatal(err)
	}
	if err = repo.PublishCatalogGeneration(context.Background(), "p", 1, catalog, "test", "test"); err != nil {
		t.Fatal(err)
	}
	handler := NewRouterWithService(service.New(db), "test")
	read := func(path string, wantStatus int, target any) {
		t.Helper()
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Host = "127.0.0.1"
		handler.ServeHTTP(response, request)
		if response.Code != wantStatus {
			t.Fatalf("%s: status %d: %s", path, response.Code, response.Body.String())
		}
		if target != nil {
			if err := json.Unmarshal(response.Body.Bytes(), target); err != nil {
				t.Fatal(err)
			}
		}
	}
	var full, workspace service.ItemCatalog
	read("/api/packs/p/catalog?locale=zh_cn", 200, &full)
	read("/api/packs/p/catalog?view=workbench&locale=zh_cn", 200, &workspace)
	if len(full.Blocks) != 1 || len(full.Tags) != 2 || len(full.Items[0].Names) != 3 {
		t.Fatalf("full catalog changed: %#v", full)
	}
	if len(workspace.Blocks) != 0 || len(workspace.Tags) != 1 || workspace.Tags[0].Registry != "item" {
		t.Fatalf("projection included block data: %#v", workspace)
	}
	if workspace.Items[0].DisplayName != "铁锭" || len(workspace.Items[0].Names) != 2 || !reflect.DeepEqual(workspace.Items[0].Tags, []string{"demo:shared"}) {
		t.Fatalf("workspace item lost names/tags: %#v", workspace.Items[0])
	}
	if !reflect.DeepEqual(workspace.AvailableLocales, []string{"de_de", "en_us", "fr_fr", "ja_jp", "zh_cn"}) || !reflect.DeepEqual(full.Recipes, workspace.Recipes) {
		t.Fatalf("projection changed locales or recipe payload/refs: %#v", workspace)
	}
	var compact service.CompactCatalog
	read("/api/packs/p/catalog?view=workbench-compact&locale=zh_cn", 200, &compact)
	if compact.Version != 1 || compact.Revision != workspace.Revision || len(compact.Items) != len(workspace.Items) || len(compact.Recipes) != len(workspace.Recipes) || len(compact.Tags) != len(workspace.Tags) {
		t.Fatalf("compact projection incomplete: %#v", compact)
	}
	word := func(value any) string { t.Helper(); return compact.Strings[int(value.(float64))] }
	if word(compact.Items[0][0]) != "demo:iron" || word(compact.Items[0][1]) != "铁锭" || word(compact.Recipes[0][0]) != "demo:recipe" {
		t.Fatal("compact dictionary lost item/recipe identity")
	}
	gotPayload, _ := json.Marshal(compact.Recipes[0][3])
	var wantPayload any
	if err := json.Unmarshal(full.Recipes[0].Payload, &wantPayload); err != nil {
		t.Fatal(err)
	}
	wantJSON, _ := json.Marshal(wantPayload)
	if string(gotPayload) != string(wantJSON) {
		t.Fatal("compact payload changed")
	}
	read("/api/packs/p/catalog?view=workbench&locale=fr_fr", 200, &workspace)
	if workspace.Items[0].DisplayName != "Fer" || len(workspace.Items[0].Names) != 2 {
		t.Fatalf("language switch failed: %#v", workspace.Items[0])
	}
	read("/api/packs/p/catalog?view=workbench&locale=ja_jp", 200, &workspace)
	if workspace.Items[0].DisplayName != "Iron" {
		t.Fatal("English fallback lost")
	}
	var item service.CatalogItemView
	read("/api/packs/p/catalog/items/demo:iron?locale=zh_cn", 200, &item)
	if item.Generation == "" || item.Generation != workspace.Generation || item.KeyID != full.Items[0].KeyID {
		t.Fatalf("single item detail is not pinned to the catalog generation: %#v", item)
	}
	gotItem, wantItem := item, full.Items[0]
	gotItem.Generation = "" // Full/workbench rows carry the shared generation only at the top level.
	sort.Slice(gotItem.Names, func(i, j int) bool { return gotItem.Names[i].Locale < gotItem.Names[j].Locale })
	sort.Slice(wantItem.Names, func(i, j int) bool { return wantItem.Names[i].Locale < wantItem.Names[j].Locale })
	if !reflect.DeepEqual(gotItem, wantItem) {
		t.Fatalf("scoped details differ from full catalog: got=%#v want=%#v", gotItem, wantItem)
	}
	for _, tc := range []struct {
		path   string
		status int
		code   string
	}{
		{"/api/packs/p/catalog?view=other", 400, "invalid_argument"},
		{"/api/packs/p/catalog?view=workbench&locale=bad", 400, "invalid_argument"},
		{"/api/packs/p/catalog?view=workbench-compact&locale=bad", 400, "invalid_argument"},
		{"/api/packs/p/catalog/items/demo:missing", 404, "catalog_item_not_found"},
		{"/api/packs/missing/catalog?view=workbench", 404, "pack_not_found"},
		{"/api/packs/missing/catalog?view=workbench-compact", 404, "pack_not_found"},
		{"/api/packs/missing/catalog/items/demo:iron", 404, "pack_not_found"},
	} {
		var body struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		read(tc.path, tc.status, &body)
		if body.Error.Code != tc.code {
			t.Fatalf("%s: code %q", tc.path, body.Error.Code)
		}
	}
	if _, err = db.Exec(`UPDATE pack_catalog_state SET source_revision=source_revision+1 WHERE pack_id='p'`); err != nil {
		t.Fatal(err)
	}
	read("/api/packs/p/catalog?view=workbench", 409, nil)
	read("/api/packs/p/catalog?view=workbench-compact", 409, nil)
	read("/api/packs/p/catalog/items/demo:iron", 409, nil)
	if _, err = db.Exec(`UPDATE packs SET config_revision=config_revision+1 WHERE id='p'`); err != nil {
		t.Fatal(err)
	}
	read("/api/packs/p/catalog?view=workbench", 409, nil)
	read("/api/packs/p/catalog?view=workbench-compact", 409, nil)
	read("/api/packs/p/catalog/items/demo:iron", 409, nil)
}
