package httpapi

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mpackstation/internal/service"
)

func TestRealArchiveForegroundDemand(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	fixture := openRealArchiveFixture(t, ctx)
	router := newRouter(fixture.app, nil, nil, nil, "real-test")
	packURL := "/api/packs/" + fixture.pack.ID
	request := func(method, path string, status int, out any) {
		t.Helper()
		r := httptest.NewRequest(method, path, nil).WithContext(ctx)
		r.Host = "localhost"
		r.Header.Set("Origin", "http://localhost")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: status %d, %s", method, path, w.Code, w.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	files := map[string]string{}
	for _, input := range fixture.manifest.Inputs {
		files[input.ModID] = input.File
	}
	for _, sample := range []struct{ source, id, path string }{
		{"ae2", "ae2:network/parts/cable_anchor", "data/ae2/recipe/network/parts/cable_anchor.json"},
		{"mekanism", "mekanism:steel_casing", "data/mekanism/recipe/steel_casing.json"},
	} {
		base := packURL + "/mods/" + sample.source + "/archive"
		query := base + "/recipes?limit=1&q=" + url.QueryEscape(sample.id)
		var page struct {
			Source, Revision string
			Items            []struct{ ID, Path, Revision string }
		}
		for i := 0; i < 2; i++ {
			start := time.Now()
			request(http.MethodGet, query, http.StatusOK, &page)
			t.Logf("scoped source=%s request=%d elapsed=%v", sample.source, i+1, time.Since(start))
			if len(page.Items) != 1 || page.Source != sample.source || page.Items[0].ID != sample.id ||
				page.Items[0].Path != sample.path || page.Revision == "" || page.Items[0].Revision != page.Revision {
				t.Fatalf("exact recipe is not the first result: %+v", page)
			}
		}
		var preview struct{ Text, Revision string }
		start := time.Now()
		request(http.MethodGet, base+"/preview?path="+url.QueryEscape(sample.path)+"&revision="+page.Revision, http.StatusOK, &preview)
		t.Logf("original source=%s elapsed=%v", sample.source, time.Since(start))
		jar, err := zip.OpenReader(files[sample.source])
		if err != nil {
			t.Fatal(err)
		}
		want, err := fs.ReadFile(jar, sample.path)
		_ = jar.Close()
		if err != nil || preview.Text != string(want) || preview.Revision != page.Revision {
			t.Fatalf("preview differs from %s in the selected JAR: %v", sample.path, err)
		}
	}
	packHash := sha256.Sum256([]byte(fixture.pack.ID))
	index := filepath.Join(fixture.work, "mounted-index", hex.EncodeToString(packHash[:]), "main.midx")
	if _, err := os.Stat(index); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("scoped reads created the whole-pack file index or stat failed: %v", err)
	}
	var runs, generations int
	if err := fixture.db.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM mod_content_runs), (SELECT COUNT(*) FROM catalog_generations)").Scan(&runs, &generations); err != nil || runs != 0 || generations != 0 {
		t.Fatalf("scoped reads produced semantic state: runs=%d generations=%d err=%v", runs, generations, err)
	}
	var snapshot service.ArchiveSearch
	searchURL := packURL + "/archive/search?q=cable_anchor&limit=1"
	request(http.MethodGet, searchURL, http.StatusOK, &snapshot)
	if snapshot.Complete || len(snapshot.Pending) != 195 || len(snapshot.Ready) != 0 {
		t.Fatalf("cold search coverage was not reported: %+v", snapshot)
	}
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		request(http.MethodPost, "/api/index-activity", http.StatusNoContent, nil)
		time.Sleep(400 * time.Millisecond)
		request(http.MethodGet, searchURL+"&poll=1", http.StatusOK, &snapshot)
		if len(snapshot.Ready) > 0 || len(snapshot.Failed) > 0 {
			t.Fatalf("bulk work ran during foreground activity: %d ready, errors %v", len(snapshot.Ready), snapshot.Failed)
		}
	}
	idle := time.Now()
	for !snapshot.Complete && ctx.Err() == nil {
		time.Sleep(200 * time.Millisecond)
		request(http.MethodGet, searchURL+"&poll=1", http.StatusOK, &snapshot)
	}
	if !snapshot.Complete || len(snapshot.Ready) != 195 || len(snapshot.Failed) != 0 || len(snapshot.Items) == 0 {
		t.Fatalf("idle scan did not complete the same search: ready=%d errors=%v hits=%d", len(snapshot.Ready), snapshot.Failed, len(snapshot.Items))
	}
	t.Logf("foreground sources ready=0, semantic runs=%d, semantic generations=%d, idle sources ready=%d, idle to complete=%v", runs, generations, len(snapshot.Ready), time.Since(idle))
}
