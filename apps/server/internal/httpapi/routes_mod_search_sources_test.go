package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

func TestModSearchSourcesUsesCachedJarDeclarations(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), "sources.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := service.New(db)
	pack, err := app.CreatePack(ctx, service.CreatePackInput{Name: "Source picker", MCVersion: "1.21.1", Loader: "neoforge"}, "pack")
	if err != nil {
		t.Fatal(err)
	}
	repo := store.NewRepository(db)
	sha := strings.Repeat("a", 40)
	if err := repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: sha, FilePath: "unused.jar", ModIDs: []string{"mekanism", "mekanismtools", "mekanism", "../ignored"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO platform_projects(id,platform,external_project_id,slug,display_name) VALUES('local-metadata','modrinth','project-id','mekanism','Mekanism')`); err != nil {
		t.Fatal(err)
	}
	legacy := store.PackModRecord{ID: "legacy-source", PackID: pack.ID, Source: "modrinth", ProjectID: "project-id", DisplayName: "Mekanism", FileName: "Mekanism.jar", SHA1: sha, Status: "installed", Origin: "manual"}
	canonical := store.PackModRecord{ID: "canonical-source", PackID: pack.ID, Source: "local", ModID: "demo", DisplayName: "本地模组", FileName: "demo.jar", Status: "installed", Origin: "manual"}
	disabled := store.PackModRecord{ID: "disabled-source", PackID: pack.ID, Source: "local", ModID: "disabled", DisplayName: "Disabled", FileName: "disabled.jar", Status: "disabled", Origin: "manual"}
	for _, mod := range []store.PackModRecord{legacy, canonical, disabled} {
		if err := repo.AddPackMod(ctx, &mod); err != nil {
			t.Fatal(err)
		}
	}
	router := newRouter(app, nil, nil, nil, "test")
	response := mcDo(t, router, http.MethodGet, "/api/packs/"+pack.ID+"/mods/search-sources", false)
	var payload struct {
		Items []service.ModSearchSource `json:"items"`
	}
	if response.Code != 200 || response.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(response.Body.Bytes(), &payload) != nil || len(payload.Items) != 3 {
		t.Fatal(response.Code, response.Body.String())
	}
	seen := map[string]service.ModSearchSource{}
	for _, item := range payload.Items {
		seen[item.ID] = item
		if item.PackID != pack.ID || item.NamespaceIDs == nil {
			t.Fatalf("invalid source scope: %+v", item)
		}
	}
	if item := seen[legacy.ID]; item.NameZh != "通用机械" || !slices.Equal(item.NamespaceIDs, []string{"mekanism", "mekanismtools"}) {
		t.Fatalf("legacy cached declarations and localized name lost: %+v", item)
	}
	if item := seen[canonical.ID]; item.DisplayName != "本地模组" || !slices.Equal(item.NamespaceIDs, []string{"demo"}) {
		t.Fatalf("canonical source name lost: %+v", item)
	}
	if item := seen["minecraft-"+pack.ID]; item.NameZh != "我的世界" || !slices.Equal(item.NamespaceIDs, []string{"minecraft"}) {
		t.Fatalf("builtin source missing: %+v", item)
	}
	if target := os.Getenv("MPACK_MOD_SEARCH_SOURCES_HTTP_FIXTURE"); target != "" {
		body, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, append(body, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
