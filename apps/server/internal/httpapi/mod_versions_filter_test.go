package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"mpackstation/internal/provider"
	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

func TestModVersionsFiltersByPackCompatibilityByDefault(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "mod-versions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	app := service.New(db)
	adapter, err := provider.NewModrinthFixture([]byte(`{
		"projects":[{"id":"ferrite","slug":"ferrite-core","name":"FerriteCore"}],
		"versions":[
			{"id":"v-fabric-26","projectId":"ferrite","name":"9.0.0-fabric","versionNumber":"9.0.0-fabric","gameVersions":["26.1"],"loaders":["fabric"]},
			{"id":"v-neo-1211","projectId":"ferrite","name":"7.0.3-neoforge","versionNumber":"7.0.3-neoforge","gameVersions":["1.21.1"],"loaders":["neoforge"]},
			{"id":"v-neo-1201","projectId":"ferrite","name":"6.0.0-neoforge","versionNumber":"6.0.0-neoforge","gameVersions":["1.20.1"],"loaders":["neoforge"]},
			{"id":"v-unknown-meta","projectId":"ferrite","name":"0.0.1-generic","versionNumber":"0.0.1-generic"}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	app.SetProviderRegistry(provider.NewRegistry(adapter))
	handler := NewRouterWithService(app, "test")

	pack, err := app.CreatePack(context.Background(), service.CreatePackInput{
		Name:          "NeoForge 1.21.1 Pack",
		MCVersion:     "1.21.1",
		Loader:        "neoforge",
		LoaderVersion: "21.1.247",
	}, "req-mod-versions-filter")
	if err != nil {
		t.Fatal(err)
	}

	// Default route should only return versions compatible with 1.21.1 + neoforge
	// (plus versions whose provider metadata left those dimensions unspecified).
	res := p5HTTPDo(t, handler, http.MethodGet, "/api/packs/"+pack.ID+"/mod-versions?provider=modrinth&projectId=ferrite", nil, false)
	if res.Code != http.StatusOK {
		t.Fatalf("default mod-versions status=%d body=%s", res.Code, res.Body.String())
	}
	var filtered struct {
		Items []provider.Version `json:"items"`
		Total int                `json:"total"`
	}
	if err := json.NewDecoder(res.Body).Decode(&filtered); err != nil {
		t.Fatalf("decode filtered: %v", err)
	}
	if filtered.Total != 2 || len(filtered.Items) != 2 {
		t.Fatalf("expected 2 compatible versions, got total=%d items=%#v", filtered.Total, filtered.Items)
	}
	if filtered.Items[0].ID != "v-neo-1211" || filtered.Items[1].ID != "v-unknown-meta" {
		t.Fatalf("unexpected filtered order/ids: %#v", filtered.Items)
	}

	// Explicit includeIncompatible=true preserves full unfiltered provider output.
	resAll := p5HTTPDo(t, handler, http.MethodGet, "/api/packs/"+pack.ID+"/mod-versions?provider=modrinth&projectId=ferrite&includeIncompatible=true", nil, false)
	if resAll.Code != http.StatusOK {
		t.Fatalf("includeIncompatible mod-versions status=%d body=%s", resAll.Code, resAll.Body.String())
	}
	var all struct {
		Items []provider.Version `json:"items"`
		Total int                `json:"total"`
	}
	if err := json.NewDecoder(resAll.Body).Decode(&all); err != nil {
		t.Fatalf("decode all: %v", err)
	}
	if all.Total != 4 || len(all.Items) != 4 {
		t.Fatalf("expected 4 unfiltered versions, got total=%d items=%#v", all.Total, all.Items)
	}
}
