package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpackstation/internal/provider"
	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

func TestArchiveRoutesOriginalBytesWithoutSemanticParse(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	app := service.New(db)
	t.Cleanup(app.CloseArchiveIndexes)
	pack, err := app.CreatePack(ctx, service.CreatePackInput{Name: "Archive HTTP", MCVersion: "1.20.1", Loader: "fabric", LoaderVersion: "0.15"}, "pack")
	if err != nil {
		t.Fatal(err)
	}
	jar := buildMinimalJarHTTP(t)
	app.SetProviderRegistry(provider.NewRegistry(&fakeHTTPProvider{jar: jar}))
	mod, err := app.AddPackMod(ctx, pack.ID, service.AddModInput{Provider: "modrinth", ProjectID: "proj", VersionID: "ver"}, "mod")
	if err != nil {
		t.Fatal(err)
	}
	instance := t.TempDir()
	if err = os.Mkdir(filepath.Join(instance, "mods"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(instance, "mods", "test.jar"), jar, 0600); err != nil {
		t.Fatal(err)
	}
	if err = store.NewRepository(db).SetPackInstanceDir(ctx, pack.ID, instance); err != nil {
		t.Fatal(err)
	}
	app.SetProviderRegistry(provider.NewRegistry())
	router := newRouter(app, nil, nil, nil, "test")
	base := "/api/packs/" + pack.ID + "/mods/" + mod.ID + "/archive"
	fixtures := map[string]json.RawMessage{}
	request := func(method, target, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Host = "localhost"
		r.Header.Set("Origin", "http://localhost")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	root := request("GET", base, "")
	if root.Code != 200 {
		t.Fatal(root.Code, root.Body.String())
	}
	var directory service.ArchiveDirectory
	if err = json.Unmarshal(root.Body.Bytes(), &directory); err != nil || directory.Revision == "" {
		t.Fatal(err, root.Body.String())
	}
	fixtures["directory"] = append([]byte(nil), root.Body.Bytes()...)
	name := "data/testmod/recipe/simple.json"
	query := "?path=" + url.QueryEscape(name) + "&revision=" + directory.Revision
	raw := request("GET", base+"/file"+query, "")
	want := []byte(`{"type":"minecraft:crafting_shapeless","ingredients":[{"item":"minecraft:dirt"}],"result":{"id":"testmod:magic_dirt","count":1}}`)
	if raw.Code != 200 || !bytes.Equal(raw.Body.Bytes(), want) || raw.Header().Get("ETag") != `"`+directory.Revision+`"` || !strings.HasPrefix(raw.Header().Get("Content-Disposition"), "attachment") {
		t.Fatal("original bytes/version/attachment", raw.Code, raw.Header(), raw.Body.String())
	}
	preview := request("GET", base+"/preview"+query, "")
	if preview.Code != 200 {
		t.Fatal(preview.Code, preview.Body.String())
	}
	fixtures["preview"] = append([]byte(nil), preview.Body.Bytes()...)
	for _, target := range []string{base + "/file?path=../secret", base + "?limit=101", base + "?path=../secret"} {
		got := request("GET", target, "")
		if got.Code != 400 {
			t.Fatalf("invalid query %s: %d %s", target, got.Code, got.Body.String())
		}
	}
	stale := request("GET", base+"/file?path="+url.QueryEscape(name)+"&revision=wrong", "")
	if stale.Code != 409 {
		t.Fatal(stale.Code, stale.Body.String())
	}
	fixtures["stale"] = append([]byte(nil), stale.Body.Bytes()...)
	missing := request("GET", "/api/packs/"+pack.ID+"/mods/not-a-member/archive", "")
	if missing.Code != 404 || strings.Contains(missing.Body.String(), instance) {
		t.Fatal(missing.Code, missing.Body.String())
	}
	start := request("POST", "/api/packs/"+pack.ID+"/archive/index", `{"source":"`+mod.ID+`","path":"`+name+`"}`)
	if start.Code != 202 {
		t.Fatal(start.Code, start.Body.String())
	}
	fixtures["index"] = append([]byte(nil), start.Body.Bytes()...)
	searchURL := "/api/packs/" + pack.ID + "/archive/search?source=" + mod.ID + "&q=simple"
	cold := request("GET", searchURL, "")
	var partial service.ArchiveSearch
	if cold.Code != 200 || json.Unmarshal(cold.Body.Bytes(), &partial) != nil || partial.Complete ||
		len(partial.Items) != 1 || partial.Items[0].Path != name || partial.Items[0].Revision != directory.Revision {
		t.Fatal("cold source search must return partial original hits", cold.Code, cold.Body.String())
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		response := request("GET", searchURL+"&poll=1", "")
		if response.Code != 200 {
			t.Fatal(response.Code, response.Body.String())
		}
		var result service.ArchiveSearch
		if err = json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.Complete {
			if len(result.Items) != 1 || result.Items[0].Path != name || result.Items[0].Revision != directory.Revision {
				t.Fatal("wrong locator", result)
			}
			fixtures["search"] = append([]byte(nil), response.Body.Bytes()...)
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("index never completed", response.Body.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	var runs int
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM mod_content_runs").Scan(&runs); err != nil || runs != 0 {
		t.Fatal("raw browse/search used legacy parser", runs, err)
	}
	if target := os.Getenv("MPACK_ARCHIVE_HTTP_FIXTURES"); target != "" {
		b, _ := json.MarshalIndent(fixtures, "", "  ")
		if err = os.WriteFile(target, append(b, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got := request(http.MethodPost, "/api/packs/"+pack.ID+"/archive/index", `{"source":"missing"}`); got.Code != 404 {
		t.Fatal(got.Code, got.Body.String())
	}
}
