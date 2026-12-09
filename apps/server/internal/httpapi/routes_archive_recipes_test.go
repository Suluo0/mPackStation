package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

func TestScopedArchiveRecipesColdSearchAndPreview(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	db, err := store.Open(filepath.Join(work, "recipes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := service.New(db)
	defer app.CloseArchiveIndexes()
	pack, err := app.CreatePack(ctx, service.CreatePackInput{Name: "Static recipes", MCVersion: "1.20.1", Loader: "fabric"}, "pack")
	if err != nil {
		t.Fatal(err)
	}
	repo := store.NewRepository(db)
	if err := repo.SetPackInstanceDir(ctx, pack.ID, work); err != nil {
		t.Fatal(err)
	}
	modsDir := filepath.Join(work, "mods")
	if err := os.Mkdir(modsDir, 0700); err != nil {
		t.Fatal(err)
	}
	const exactPath = "data/example/recipes/z_item.json"
	const exactJSON = `{"type":"minecraft:crafting_shapeless","ingredients":["minecraft:dirt"],"result":{"id":"example:z_item"}}`
	const customPath = "data/example/recipe/a_uses_z_item.json"
	const customJSON = `{"type":"example:pressing","materials":["example:z_item"]}`
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, file := range []struct{ name, json string }{
		{customPath, customJSON}, {exactPath, exactJSON},
		{"assets/example/recipes/model.json", exactJSON}, {"data/example/recipe/gallery.txt", exactJSON},
		{"data/example/recipe/duplicate.json", exactJSON}, {"data/example/recipe/duplicate.json", customJSON},
	} {
		entry, err := writer.Create(file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, file.json); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	jar := archive.Bytes()
	jarPath := filepath.Join(modsDir, "example.jar")
	if err := os.WriteFile(jarPath, jar, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum(jar)
	sha := hex.EncodeToString(sum[:])
	if err := repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: sha, FilePath: jarPath}); err != nil {
		t.Fatal(err)
	}
	mod := store.PackModRecord{ID: "example-source", ModID: "example", PackID: pack.ID, Source: "local", FileName: "example.jar", DisplayName: "Example Mod", SHA1: sha, Status: "installed"}
	if err := repo.AddPackMod(ctx, &mod); err != nil {
		t.Fatal(err)
	}
	unreadableSibling := store.PackModRecord{ID: "missing-source", ModID: "missing", PackID: pack.ID, Source: "local", FileName: "no-such-file.jar", DisplayName: "Missing Mod", Status: "installed"}
	if err := repo.AddPackMod(ctx, &unreadableSibling); err != nil {
		t.Fatal(err)
	}
	lang := filepath.Join(work, "cache", "minecraft-assets", "1.20.1", "lang")
	if err := os.MkdirAll(lang, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lang, "zh_cn.json"), []byte(`malformed unrelated cache`), 0600); err != nil {
		t.Fatal(err)
	}

	router := newRouter(app, nil, nil, nil, "test")
	base := "/api/packs/" + pack.ID + "/mods/" + mod.ID + "/archive/"
	search := func(query string) (service.ArchiveRecipes, []byte) {
		t.Helper()
		response := mcDo(t, router, http.MethodGet, base+"recipes?"+query, false)
		var page service.ArchiveRecipes
		if response.Code != 200 || response.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(response.Body.Bytes(), &page) != nil {
			t.Fatal(response.Code, response.Body.String())
		}
		return page, response.Body.Bytes()
	}
	const query = "q=example%3Az_item&limit=1"
	page, realFixture := search(query)
	if page.Source != mod.ID || len(page.Revision) != 64 || len(page.Items) != 1 || page.Items[0].Path != exactPath ||
		page.Items[0].Revision != page.Revision || page.Items[0].ID != "example:z_item" || page.Items[0].ParseStatus != "parsed" || page.NextCursor == nil {
		t.Fatalf("wrong first-page result: %+v", page)
	}
	second, _ := search(query + "&revision=" + page.Revision + "&cursor=" + url.QueryEscape(*page.NextCursor))
	if len(second.Items) != 1 || second.Items[0].Path != customPath || second.Items[0].ParseStatus != "unsupported" || second.NextCursor != nil {
		t.Fatalf("wrong continuation: %+v", second)
	}
	localKey, _ := search("q=z_item")
	if len(localKey.Items) != 1 || localKey.Items[0].Path != exactPath || localKey.NextCursor == nil {
		t.Fatalf("short exact key did not precede substring locators: %+v", localKey)
	}
	sourceList, _ := search("q=example")
	if len(sourceList.Items) != 2 || sourceList.NextCursor != nil {
		t.Fatalf("source filter included non-recipes or duplicate paths: %+v", sourceList)
	}
	knownReference, _ := search("q=minecraft%3Adirt")
	if len(knownReference.Items) != 1 || knownReference.Items[0].Path != exactPath {
		t.Fatalf("known ingredient failed: %+v", knownReference)
	}
	empty, _ := search("q=absent")
	if empty.Items == nil || len(empty.Items) != 0 || empty.NextCursor != nil {
		t.Fatalf("unexpected matches: %+v", empty)
	}
	preview := mcDo(t, router, http.MethodGet, base+"preview?path="+url.QueryEscape(exactPath)+"&revision="+page.Revision, false)
	var original struct{ Text, Revision string }
	if preview.Code != 200 || json.Unmarshal(preview.Body.Bytes(), &original) != nil || original.Text != exactJSON || original.Revision != page.Revision {
		t.Fatal(preview.Code, preview.Body.String())
	}
	for _, tc := range []struct {
		target, code string
		status       int
	}{
		{base + "recipes?limit=101", "invalid_argument", 400},
		{base + "recipes?cursor=" + url.QueryEscape(exactPath), "invalid_argument", 400},
		{base + "recipes?revision=" + strings.Repeat("0", 64), "archive_changed", 409},
		{"/api/packs/not-this-pack/mods/" + mod.ID + "/archive/recipes", "archive_not_found", 404},
	} {
		got := mcDo(t, router, http.MethodGet, tc.target, false)
		if got.Code != tc.status || !strings.Contains(got.Body.String(), tc.code) || strings.Contains(got.Body.String(), work) {
			t.Fatalf("%s: %d %s", tc.target, got.Code, got.Body.String())
		}
	}
	archive.Reset()
	if err := zip.NewWriter(&archive).Close(); err != nil {
		t.Fatal(err)
	}
	mod.FileName = "example-v2.jar"
	replacement := filepath.Join(modsDir, mod.FileName)
	if err := os.WriteFile(replacement, archive.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	sum = sha1.Sum(archive.Bytes())
	mod.SHA1 = hex.EncodeToString(sum[:])
	if err := repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: mod.SHA1, FilePath: replacement}); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdatePackMod(ctx, mod); err != nil {
		t.Fatal(err)
	}
	stale := mcDo(t, router, http.MethodGet, base+"recipes?revision="+page.Revision, false)
	if stale.Code != 409 || !strings.Contains(stale.Body.String(), "archive_changed") {
		t.Fatal(stale.Code, stale.Body.String())
	}
	updated, _ := search("")
	if updated.Revision == page.Revision || len(updated.Items) != 0 {
		t.Fatalf("replacement source still uses old locators: %+v", updated)
	}

	mod.Status = "disabled"
	if err := repo.UpdatePackMod(ctx, mod); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"recipes", "preview?path=" + url.QueryEscape(exactPath) + "&revision=" + page.Revision} {
		got := mcDo(t, router, http.MethodGet, base+suffix, false)
		if got.Code != 404 || !strings.Contains(got.Body.String(), "archive_not_found") {
			t.Fatal(got.Code, got.Body.String())
		}
	}
	if _, err := os.Stat(filepath.Join(work, "mounted-index")); !os.IsNotExist(err) {
		t.Fatalf("scoped browse created an index: %v", err)
	}
	var runs int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM mod_content_runs").Scan(&runs); err != nil || runs != 0 {
		t.Fatalf("scoped browse created parse runs: %d %v", runs, err)
	}
	if target := os.Getenv("MPACK_ARCHIVE_RECIPE_HTTP_FIXTURE"); target != "" {
		var formatted bytes.Buffer
		if err := json.Indent(&formatted, bytes.TrimSpace(realFixture), "", "  "); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, append(formatted.Bytes(), '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
