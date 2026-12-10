package httpapi

import (
	"archive/zip"
	"context"
	"encoding/json"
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

// Exercise the same early R/U endpoints as the workbench against real, read-only
// mod archives. The semantic SQL catalog is deliberately empty for the entire run.
func TestRealArchiveRecipeRelations(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	f := openRealArchiveFixture(t, ctx)
	router := newRouter(f.app, nil, nil, nil, "real-relations")
	base := "/api/packs/" + f.pack.ID
	get := func(path string, out any) {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, base+path, nil).WithContext(ctx)
		r.Host = "localhost"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: HTTP %d: %s", path, w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	search := func(item, role string, poll bool, cursor string) service.ArchiveSearch {
		t.Helper()
		params := url.Values{"item": {item}, "role": {role}, "limit": {"100"}}
		if poll {
			params.Set("poll", "1")
		}
		if cursor != "" {
			params.Set("cursor", cursor)
		}
		var page service.ArchiveSearch
		get("/archive/recipe-relations?"+params.Encode(), &page)
		return page
	}
	archives := make(map[string]string)
	for _, src := range f.manifest.Inputs {
		archives[src.ModID] = src.File
	}
	archives["minecraft"] = f.manifest.MinecraftJar
	checkOriginal := func(hit service.ArchiveHit) {
		t.Helper()
		if hit.Revision == "" || hit.Path == "" || hit.Kind != "recipe" {
			t.Fatalf("unusable original locator: %+v", hit)
		}
		var preview struct{ Text, Revision string }
		params := url.Values{"path": {hit.Path}, "revision": {hit.Revision}}
		get("/mods/"+url.PathEscape(hit.Source)+"/archive/preview?"+params.Encode(), &preview)
		jar, err := zip.OpenReader(archives[hit.Source])
		if err != nil {
			t.Fatal(err)
		}
		body, err := fs.ReadFile(jar, hit.Path)
		_ = jar.Close()
		if err != nil || preview.Text != string(body) || preview.Revision != hit.Revision {
			t.Fatalf("wrong original bytes for %s %s: %v", hit.Source, hit.Path, err)
		}
	}
	const target = "mekanism:steel_casing"
	start := time.Now()
	page := search(target, "output", false, "")
	if page.Complete || len(page.Ready) != 0 || len(page.Items) != 1 || page.Items[0].ID != target || page.Items[0].Revision == "" {
		t.Fatalf("expected a pinned canonical recipe on the very first request to an empty index: ready=%d hits=%+v", len(page.Ready), page.Items)
	}
	first := time.Duration(-1)
	for {
		if len(page.Failed) != 0 {
			t.Fatalf("real sources failed: %v", page.Failed)
		}
		if first < 0 && len(page.Items) > 0 {
			first = time.Since(start)
		}
		if page.Complete {
			break
		}
		if len(page.Pending) == 0 || time.Since(start) > time.Minute {
			t.Fatalf("R/U coverage stalled: ready=%d pending=%d", len(page.Ready), len(page.Pending))
		}
		time.Sleep(100 * time.Millisecond)
		page = search(target, "output", true, "")
	}
	all := time.Since(start)
	if len(page.Ready) != 195 || len(page.Items) != 1 || page.Items[0].Source != "mekanism" || page.Items[0].ID != target {
		t.Fatalf("unexpected R coverage=%d hits=%+v", len(page.Ready), page.Items)
	}
	checkOriginal(page.Items[0])
	t.Logf("cold R: first=%v all_195_sources=%v original=%s", first, all, page.Items[0].Path)

	// Cross-mod direct declarations and an explicit tag are independent queries.
	for _, sample := range []struct {
		item, role string
		minimum    int
	}{
		{"minecraft:iron_ingot", "input", 170},
		{"#c:ingots/osmium", "input", 9},
		{"mekanism:ingot_osmium", "input", 9},
		{"ae2:cable_anchor", "output", 1},
	} {
		at := time.Now()
		result := search(sample.item, sample.role, false, "")
		query := time.Since(at)
		if !result.Complete || result.Total < sample.minimum || len(result.Items) == 0 {
			t.Fatalf("%s %s: total=%d ready=%d", sample.item, sample.role, result.Total, len(result.Ready))
		}
		checkOriginal(result.Items[0])
		if sample.item == "minecraft:iron_ingot" {
			seen := make(map[[2]string]bool)
			visits, crossMod := 0, false
			for part := result; ; part = search(sample.item, sample.role, false, part.NextCursor) {
				visits++
				if part.Total != result.Total || len(part.Items) == 0 {
					t.Fatal("inconsistent recipe pages")
				}
				for _, hit := range part.Items {
					identity := [2]string{hit.Source, hit.Path}
					if seen[identity] {
						t.Fatalf("repeated recipe across pages: %v", identity)
					}
					seen[identity] = true
					crossMod = crossMod || hit.Source != "minecraft"
				}
				if visits == 2 {
					checkOriginal(part.Items[0])
				}
				if part.NextCursor == "" {
					break
				}
			}
			if !crossMod || visits < 2 || len(seen) != result.Total {
				t.Fatalf("missing cross-mod results or incomplete paging: visits=%d returned=%d total=%d", visits, len(seen), result.Total)
			}
		}
		if sample.item == "mekanism:ingot_osmium" {
			tagged := false
			for part := result; ; part = search(sample.item, sample.role, false, part.NextCursor) {
				for _, hit := range part.Items {
					if hit.Source == "mekanism" && hit.ID == target {
						checkOriginal(hit)
						tagged = true
					}
				}
				if tagged || part.NextCursor == "" {
					break
				}
			}
			if !tagged {
				t.Fatal("missing steel casing via the c:ingots/osmium tag")
			}
		}
		t.Logf("warm %s %s: elapsed=%v total=%d first=%s", sample.role, sample.item, query, result.Total, result.Items[0].Path)
	}
	segments, err := filepath.Glob(filepath.Join(f.work, "mounted-index", "*", "main.midx"))
	if err != nil || len(segments) != 1 {
		t.Fatalf("expected one mounted index, got %v: %v", segments, err)
	}
	before, err := os.Stat(segments[0])
	if err != nil {
		t.Fatal(err)
	}
	f.app.CloseArchiveIndexes()
	reopened := service.New(f.db)
	t.Cleanup(reopened.CloseArchiveIndexes)
	router = newRouter(reopened, nil, nil, nil, "reopened-relations")
	at := time.Now()
	reused := search(target, "output", false, "")
	if len(reused.Items) != 1 || reused.Items[0].Revision != page.Items[0].Revision {
		t.Fatalf("reopened namespace did not reuse its persisted result on the first read: ready=%d hits=%+v", len(reused.Ready), reused.Items)
	}
	t.Logf("reopened R: first=%v ready=%d index_bytes=%d", time.Since(at), len(reused.Ready), before.Size())
	checkOriginal(reused.Items[0])
	after, err := os.Stat(segments[0])
	if err != nil || before.Size() != after.Size() {
		t.Fatalf("reopening rewrote stored segments: %v, %v", after, err)
	}
	var runs, generations, tasks int
	if err := f.db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM mod_content_runs),(SELECT count(*) FROM catalog_generations),(SELECT count(*) FROM tasks)").Scan(&runs, &generations, &tasks); err != nil || runs+generations+tasks != 0 {
		t.Fatalf("R/U emitted full-catalog work: runs=%d generations=%d tasks=%d error=%v", runs, generations, tasks, err)
	}
}
