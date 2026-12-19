package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

// Exercise replacement and undo without writing into the selected instance.
// The changed JAR is only for the static archive reader and must never be run.
func TestRealArchiveRecipeRefresh(t *testing.T) {
	var soak time.Duration
	if requested := os.Getenv("MPACK_REAL_ARCHIVE_SOAK"); requested != "" {
		d, err := time.ParseDuration(requested)
		if err != nil || d <= 0 || d > time.Hour {
			t.Fatal("expected a positive soak duration up to 1h", requested)
		}
		soak = d
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute+soak)
	defer cancel()
	f := openRealArchiveFixture(t, ctx)
	repo := store.NewRepository(f.db)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	instance := filepath.Join(f.work, "copy")
	dir := filepath.Join(instance, "mods")
	check(os.MkdirAll(dir, 0700))
	for _, src := range f.manifest.Inputs {
		in, err := os.Open(src.File)
		check(err)
		out, err := os.OpenFile(filepath.Join(dir, filepath.Base(src.File)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		check(err)
		hash := sha1.New()
		_, err = io.Copy(io.MultiWriter(out, hash), in)
		check(in.Close())
		check(out.Close())
		check(err)
		if !strings.EqualFold(src.SHA1, hex.EncodeToString(hash.Sum(nil))) {
			t.Fatal("unexpected archive bytes", src.ModID)
		}
	}
	check(repo.SetPackInstanceDir(ctx, f.pack.ID, instance))
	const source = "mekanism"
	const name = "data/mekanism/recipe/steel_casing.json"
	const oldID = "mekanism:steel_casing"
	const newID = "mekanism:wk3_fixture_casing"
	original, err := repo.GetPackModInPack(ctx, f.pack.ID, source)
	check(err)
	jar, err := zip.OpenReader(filepath.Join(dir, original.FileName))
	check(err)
	defer jar.Close()
	raw, err := fs.ReadFile(jar, name)
	check(err)
	updated := bytes.Replace(raw, []byte(oldID), []byte(newID), 1)
	if bytes.Equal(updated, raw) || !json.Valid(updated) {
		t.Fatal("expected steel casing recipe")
	}
	changed := original
	changed.FileName = "wk3-test-only.jar"
	path := filepath.Join(dir, changed.FileName)
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	check(err)
	h := sha1.New()
	defer out.Close()
	z := zip.NewWriter(io.MultiWriter(out, h))
	for _, entry := range jar.File {
		if entry.FileInfo().IsDir() {
			_, err := z.Create(entry.Name)
			check(err)
			continue
		}
		if entry.Name != name {
			check(z.Copy(entry))
			continue
		}
		file, err := z.Create(name)
		check(err)
		_, err = file.Write(updated)
		check(err)
	}
	check(z.Close())
	check(out.Close())
	changed.SHA1 = hex.EncodeToString(h.Sum(nil))
	check(repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: changed.SHA1, FilePath: path, ModIDs: []string{source}}))
	router := newRouter(f.app, nil, nil, nil, "recipe-refresh")
	base := "/api/packs/" + f.pack.ID
	search := func(id string, poll bool) service.ArchiveSearch {
		t.Helper()
		q := url.Values{"item": {id}, "role": {"output"}, "limit": {"100"}}
		if poll {
			q.Set("poll", "1")
		}
		w := mcDo(t, router, http.MethodGet, base+"/archive/recipe-relations?"+q.Encode(), false)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var result service.ArchiveSearch
		check(json.Unmarshal(w.Body.Bytes(), &result))
		return result
	}
	preview := func(rev string, want []byte) {
		t.Helper()
		q := url.Values{"path": {name}, "revision": {rev}}
		w := mcDo(t, router, http.MethodGet, base+"/mods/"+source+"/archive/preview?"+q.Encode(), false)
		if want == nil {
			if w.Code != 409 || !strings.Contains(w.Body.String(), "archive_changed") {
				t.Fatal("stale locator accepted", w.Code)
			}
			return
		}
		var file struct{ Text, Revision string }
		check(json.Unmarshal(w.Body.Bytes(), &file))
		if w.Code != 200 || file.Revision != rev || file.Text != string(want) {
			t.Fatal("preview mismatch", w.Code)
		}
	}
	var lastRevision string
	var previous int64
	versions := []struct {
		mod            store.PackModRecord
		target, absent string
		want           []byte
	}{
		{original, oldID, newID, raw}, {changed, newID, oldID, updated},
	}
	var warmed time.Time
	for i := 0; ; i++ {
		step := versions[i%2]
		start := time.Now()
		if i > 0 {
			check(repo.UpdatePackMod(ctx, step.mod))
		}
		admit := time.Since(start)
		var first time.Duration
		page := search(step.target, false)
		firstReady := len(page.Ready)
		if i > 0 && firstReady < 194 {
			t.Fatalf("unchanged sources unavailable on first query: %d", firstReady)
		}
		for {
			if len(page.Failed) != 0 || ctx.Err() != nil {
				t.Fatal(page.Failed, ctx.Err())
			}
			if len(page.Items) > 0 && first == 0 {
				first = time.Since(start)
			}
			if page.Complete {
				break
			}
			time.Sleep(100 * time.Millisecond)
			page = search(step.target, true)
		}
		all := time.Since(start)
		if len(page.Ready) != 195 || len(page.Items) != 1 || page.Items[0].Path != name || page.Items[0].Source != source || page.Items[0].Revision == lastRevision {
			t.Fatalf("stale or incomplete step %d, ready=%d items=%v", i, len(page.Ready), page.Items)
		}
		if other := search(step.absent, false); !other.Complete || other.Total != 0 || len(other.Items) != 0 {
			t.Fatal("obsolete result", step.absent, other.Total)
		}
		if lastRevision != "" {
			preview(lastRevision, nil)
		}
		lastRevision = page.Items[0].Revision
		preview(lastRevision, step.want)
		files, err := filepath.Glob(filepath.Join(f.work, "mounted-index", "*", "main.midx"))
		check(err)
		if len(files) != 1 {
			t.Fatal("unexpected index files", files)
		}
		index, err := os.Stat(files[0])
		check(err)
		if growth := index.Size() - previous; index.Size() <= 0 || (i > 0 && (growth < 0 || growth > 64<<10)) {
			t.Fatal("unexpected index growth", growth)
		}
		if i > 2 && index.Size() != previous {
			t.Fatalf("warm selection %d rewrote the index: %d -> %d", i, previous, index.Size())
		}
		t.Logf("step=%d first_ready=%d selected=%s admit=%s first=%s all195=%s index=%d appended=%d", i, firstReady, step.mod.SHA1, admit, first, all, index.Size(), index.Size()-previous)
		previous = index.Size()
		// Start timing only after both revisions have been indexed. Always
		// finish with the original selected and its exact bytes verified.
		if i == 2 {
			warmed = time.Now()
		}
		if i >= 2 && i%2 == 0 {
			elapsed := time.Since(warmed)
			if soak > 0 && ((i-2)%100 == 0 || elapsed >= soak) {
				var mem runtime.MemStats
				runtime.ReadMemStats(&mem)
				t.Logf("warm_switches=%d elapsed=%s heap_bytes=%d goroutines=%d index_bytes=%d", i-2, elapsed, mem.HeapAlloc, runtime.NumGoroutine(), previous)
			}
			if elapsed >= soak {
				break
			}
		}
	}
}
