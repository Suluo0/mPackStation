package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"

	"mpackstation/internal/mountedindex"
	"mpackstation/internal/store"
	"mpackstation/internal/store/storetest"
	"mpackstation/internal/task"
)

func TestMountedCatalogReopensWithoutProjectionRows(t *testing.T) {
	f := newModCatalogFixture(t, true)
	ctx := context.Background()
	query := resourcefs.Query{Kind: "item_model", Registry: "item", Text: "Known Item", Locale: "en_us", Limit: 1}
	page, err := f.app.QueryCatalogResources(ctx, f.packID, query)
	if err != nil || len(page.Resources) != 1 || page.NextCursor == "" {
		t.Fatal(page, err)
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(f.dbPath), "cache", "semantic", "*.seg"))
	if err != nil || len(files) != 3 {
		t.Fatalf("want one segment per source: %v %v", files, err)
	}
	f.db.Close()
	f.open(t)
	query.Cursor = page.NextCursor
	second, err := f.app.QueryCatalogResources(ctx, f.packID, query)
	if err != nil || len(second.Resources) != 1 || second.Resources[0].ID == page.Resources[0].ID {
		t.Fatal(second, err)
	}
	if err := os.WriteFile(files[0], []byte("truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	f.db.Close()
	f.open(t)
	if _, err := f.app.QueryCatalogResources(ctx, f.packID, query); err != nil {
		t.Fatal(err)
	}
}

func measureMountedCatalog(t *testing.T, ctx context.Context, api *API, db *sql.DB, pack, work string, c ItemCatalog) {
	t.Helper()
	slog.SetLogLoggerLevel(slog.LevelDebug)
	storetest.RequireCount(t, db, storetest.ArchiveRows, 0)
	storetest.RequireCount(t, db, storetest.MountedProjections, 0)
	storetest.RequireCount(t, db, storetest.Generations, 1)
	t.Log("archive_rows=0 projection_rows=0 generations=1")
	size := func(path string) int64 {
		files, _ := filepath.Glob(path)
		var n int64
		for _, file := range files {
			if info, e := os.Stat(file); e == nil {
				n += info.Size()
			}
		}
		return n
	}
	seg := filepath.Join(work, "cache", "semantic", "*.seg")
	plan := filepath.Join(work, "cache", "semantic-bindings", "*.seg")
	icon := filepath.Join(work, "cache", "semantic-icons", "*.png")
	t.Logf("plan_bytes=%d icon_bytes=%d", size(plan), size(icon))
	bytes := size(seg)
	record := func() map[string]time.Time {
		files := map[string]time.Time{}
		for _, glob := range []string{seg, plan} {
			list, e := filepath.Glob(glob)
			if e != nil {
				t.Fatal(e)
			}
			for _, path := range list {
				st, e := os.Stat(path)
				if e != nil {
					t.Fatal(e)
				}
				files[path] = st.ModTime()
			}
		}
		return files
	}
	stamps := record()
	if len(stamps) != 196 {
		t.Fatalf("expected 195 segments plus one binding plan, got %d", len(stamps))
	}
	t.Logf("segment_files=%d binding_plans=1", len(stamps)-1)
	t.Logf("sqlite_bytes=%d segments_bytes=%d", size(filepath.Join(work, "probe.db*")), bytes)
	query := func(q resourcefs.Query) {
		at := time.Now()
		p, err := api.QueryCatalogResources(ctx, pack, q)
		if err != nil || len(p.Resources) == 0 {
			t.Errorf("query %+v: %v returned %d", q, err, len(p.Resources))
			return
		}
		want := 1
		switch {
		case q.Text == "#ingots/osmium" || q.Text == "/steel_casing$":
			want = 2
		case q.Role == "input":
			want = 21
		}
		if len(p.Resources) != want || (want == 1 && p.Resources[0].ID != "mekanism:steel_casing") {
			t.Fatalf("unexpected result for %+v: %d first=%s", q, len(p.Resources), p.Resources[0].ID)
		}
		t.Logf("%s/%s/%s ms=%.3f count=%d first=%s", q.Locale, q.Text, q.Role, float64(time.Since(at).Microseconds())/1000, len(p.Resources), p.Resources[0].ID)
	}
	q := resourcefs.Query{Kind: "item_model", Registry: "item", Text: "钢质机壳", Locale: "zh_cn"}
	for _, text := range []string{"钢质机壳", "gangzhijike", "gzjk", "gangzjk", "#ingots/osmium", "steel casing", "/steel_casing$"} {
		q.Text = text
		query(q)
	}
	for _, order := range []string{"name", "id", "type"} {
		at := time.Now()
		page, e := api.QueryCatalogResources(ctx, pack, resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "zh_cn", Sort: order, Limit: 200, WithTotal: true})
		if e != nil || len(page.Resources) != 200 || page.Total == nil || *page.Total != 37446 || page.NextCursor == "" {
			t.Fatalf("sort %s %v", order, e)
		}
		t.Logf("sort_%s_ms=%.3f", order, float64(time.Since(at).Microseconds())/1000)
	}
	for _, role := range []string{"input", "output"} {
		query(resourcefs.Query{RelatedTo: "mekanism:steel_casing", Role: role})
	}
	api.mounts.active.Store(nil)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	reopen := time.Now()
	db, err := store.Open(filepath.Join(work, "probe.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	api = New(db)
	q.Text = "钢质机壳"
	t.Log("reopen")
	query(q)
	t.Logf("reopen_including_db_ms=%.3f", float64(time.Since(reopen).Microseconds())/1000)
	if size(seg) != bytes || !maps.Equal(stamps, record()) {
		t.Errorf("warm reopen rewrote index")
	}
	t.Log("reopen_appended_bytes=0")
	reopened := catalogView(api.mounts.active.Load().catalog.Data, "zh_cn")
	if !reflect.DeepEqual(c.Items, reopened.Items) || !reflect.DeepEqual(c.Blocks, reopened.Blocks) || !reflect.DeepEqual(c.Recipes, reopened.Recipes) || !reflect.DeepEqual(c.Tags, reopened.Tags) {
		t.Errorf("reopen mismatch items=%t blocks=%t recipes=%t tags=%t", reflect.DeepEqual(c.Items, reopened.Items), reflect.DeepEqual(c.Blocks, reopened.Blocks), reflect.DeepEqual(c.Recipes, reopened.Recipes), reflect.DeepEqual(c.Tags, reopened.Tags))
	}
	q.Text = "steel casing"
	q.Locale = "en_us"
	query(q)
	q.Locale = "zh_cn"
	query(q)
	if got := len(api.mounts.active.Load().sources); got != 195 {
		t.Fatalf("mounted sources: %d", got)
	}
	t.Logf("sources=%d", len(api.mounts.active.Load().sources))
	if len(c.Items) != 37446 || len(c.Blocks) != 29621 || len(c.Recipes) != 34287 || len(c.Tags) != 6684 {
		t.Error("different totals")
	}
	if !maps.Equal(stamps, record()) {
		t.Fatal("language switch wrote indexes")
	}
	storetest.RequireCount(t, db, storetest.Generations, 1)
	measureMountedEdits(t, ctx, api, db, pack, work)
	after := record()
	if len(after) != len(stamps)+1 {
		t.Errorf("replacement added %d segments", len(after)-len(stamps))
	}
	for file, stamp := range stamps {
		if after[file] != stamp {
			t.Errorf("rewrote %s", file)
		}
	}
	t.Logf("after_edits_sqlite_bytes=%d segments_bytes=%d", size(filepath.Join(work, "probe.db*")), size(seg))
	if err := store.CheckIntegrity(db); err != nil {
		t.Fatal(err)
	}
}

func measureMountedEdits(t *testing.T, ctx context.Context, a *API, db *sql.DB, pack, work string) {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	q, err := task.NewQueue(store.NewTaskStore(db))
	check(err)
	check(a.RegisterProjectIndexHandler(q))
	check(q.RegisterHandler(task.KindCatalogInit, task.HandlerFunc(a.HandleCatalogInitTask)))
	workers, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() { stop(); wg.Wait() }()
	check(q.RegisterHandler(task.KindParseModContent, task.HandlerFunc(a.HandleParseModContentTask)))
	finished := make(chan struct{}, 4)
	for i := range 2 {
		w := task.NewWorker(q, fmt.Sprintf("local-%d", i))
		w.Kinds = []task.Kind{task.KindParseModContent, task.KindCatalogInit}
		w.ExcludeKinds = i == 0
		if i == 1 {
			w.AfterRun = func() {
				a.NotifyCatalogWorkerDone()
				select {
				case finished <- struct{}{}:
				default:
				}
			}
		}
		wg.Go(func() {
			if e := w.Run(workers); e != nil && workers.Err() == nil {
				t.Errorf("worker: %v", e)
			}
		})
	}
	wg.Go(func() { a.RunProjectFileDispatcher(workers) })
	previous := a.mounts.active.Load().head.ID
	await := func() {
		t.Helper()
		until := time.Now().Add(12 * time.Second)
		for time.Now().Before(until) {
			h, e := a.repo.MountHead(ctx, pack)
			check(e)
			if h.ID != "" && h.ID != previous && !h.Stale && h.ID == a.mounts.active.Load().head.ID {
				previous = h.ID
				return
			}
			time.Sleep(3 * time.Millisecond)
		}
		t.Fatal("publication timeout")
	}
	lookup := func(id string) CatalogDefinitionView {
		t.Helper()
		ref, err := a.repo.ResolveCatalogResourceRef(ctx, pack, "", "recipe", "recipe", id)
		check(err)
		d, err := a.GetCatalogDefinition(ctx, pack, ref.Generation, ref.KeyID)
		check(err)
		if d.ID != id {
			t.Fatalf("wrong recipe %s", d.ID)
		}
		return d
	}
	const id = "minecraft:iron_block"
	before := lookup(id)
	change := strings.ReplaceAll(before.RawText, "minecraft:iron_ingot", "minecraft:diamond")
	if change == before.RawText {
		t.Fatal("no edit")
	}
	verify := func(want, ingredient string) {
		t.Helper()
		cur := lookup(id)
		if cur.Generation == before.Generation || cur.RawText != want {
			t.Fatalf("unexpected recipe on publish %q", cur.RawText)
		}
		for _, role := range []string{"output", "input"} {
			related := id
			if role == "input" {
				related = ingredient
			}
			rows, err := a.QueryCatalogResources(ctx, pack, resourcefs.Query{Kind: "recipe", Registry: "recipe", RelatedTo: related, Role: role, Text: id})
			check(err)
			if len(rows.Resources) == 0 || rows.Resources[0].ID != id {
				t.Fatalf("%s lookup did not include %s", role, id)
			}
		}
	}
	start := time.Now()
	over, err := a.SaveRecipeOverride(ctx, pack, id, "edit-real", SaveRecipeOverrideInput{Generation: before.Generation, KeyID: before.KeyID, DefinitionID: before.DefinitionID, Definition: change})
	check(err)
	await()
	verify(change, "minecraft:diamond")
	t.Logf("save_ms=%.3f", float64(time.Since(start).Microseconds())/1000)
	start = time.Now()
	_, err = a.DeleteProjectFile(ctx, pack, deref(t, over.Entry.EntryID), "undo-real", deref(t, over.Entry.Revision))
	check(err)
	await()
	verify(before.RawText, "minecraft:iron_ingot")
	t.Logf("undo_ms=%.3f", float64(time.Since(start).Microseconds())/1000)
	for range 2 {
		select {
		case <-finished:
		case <-time.After(3 * time.Second):
			t.Fatal("catalog worker did not finish")
		}
	}
	stop()
	wg.Wait()
	var mod store.PackModRecord
	for _, s := range a.mounts.active.Load().sources {
		if s.mod.ModID == "mekanism" {
			mod = s.mod
		}
	}
	old := mod
	jar := filepath.Join(work, "instance", "mods")
	z, err := zip.OpenReader(filepath.Join(jar, mod.FileName))
	check(err)
	defer z.Close()
	const steel = "mekanism:steel_casing"
	base := lookup(steel)
	changed := strings.ReplaceAll(base.RawText, "minecraft:glass", "minecraft:diamond")
	if changed == base.RawText {
		changed = strings.ReplaceAll(base.RawText, "c:ingots/steel", "c:ingots/osmium")
	}
	if changed == base.RawText {
		t.Fatalf("no change to %s", base.RawText)
	}
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if f.Name == "data/mekanism/recipe/steel_casing.json" {
			dst, err := w.Create(f.Name)
			check(err)
			_, err = dst.Write([]byte(changed))
			check(err)
		} else {
			check(w.Copy(f))
		}
	}
	check(w.Close())
	check(z.Close())
	mod.FileName = "probe-alternate.jar"
	mod.SHA1 = fmt.Sprintf("%x", sha1.Sum(buf.Bytes()))
	path := filepath.Join(jar, mod.FileName)
	check(os.WriteFile(path, buf.Bytes(), 0600))
	replace := func(m store.PackModRecord, want, label string) {
		t.Helper()
		at := time.Now()
		m.UpdatedAt = at.UnixMilli()
		check(a.repo.UpdatePackMod(ctx, m))
		_, err = a.ParseModContentSync(ctx, pack, m.ID)
		check(err)
		t.Logf("%s_parse_ms=%.3f", label, float64(time.Since(at).Microseconds())/1000)
		_, err = a.RebuildItemCatalog(ctx, pack, "zh_cn", label)
		check(err)
		if lookup(steel).RawText != want {
			t.Fatal("wrong definition after " + label)
		}
		t.Logf("%s_ms=%.3f", label, float64(time.Since(at).Microseconds())/1000)
	}
	check(a.repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: mod.SHA1, FilePath: path, SizeBytes: int64(buf.Len()), ModIDs: []string{mod.ModID}, ParsedAt: time.Now().UnixMilli()}))
	replace(mod, changed, "replace")
	replace(old, base.RawText, "restore")
}

func TestMountedLanguageFencesAndSourceRecovery(t *testing.T) {
	f := newModCatalogFixture(t, true)
	ctx := t.Context()
	q := resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "en_us", Limit: 1}
	old, e := f.app.repo.QueryCatalogResources(ctx, f.packID, q)
	if e != nil || old.NextCursor == "" {
		t.Fatal(old, e)
	}
	for _, locale := range []string{"zh_cn", "fr_fr", "en_us"} {
		next, err := f.app.GetCatalogStatsForLocale(ctx, f.packID, "", locale)
		if err != nil || next.Generation == old.Generation || !strings.HasSuffix(next.Generation, "."+locale) {
			t.Fatal(next, err)
		}
		for _, langs := range f.app.mounts.active.Load().languages {
			for loc := range langs {
				if loc != "en_us" && loc != locale {
					t.Fatalf("retained inactive language %s", loc)
				}
			}
		}
	}
	q.Cursor = old.NextCursor
	if _, e = f.app.repo.QueryCatalogResources(ctx, f.packID, q); !errors.Is(e, store.ErrCatalogCursorConflict) {
		t.Fatalf("stale cursor %v", e)
	}
	q.Cursor = ""
	q.Generation = old.Generation
	if _, e = f.app.repo.QueryCatalogResources(ctx, f.packID, q); !errors.Is(e, store.ErrCatalogCursorConflict) {
		t.Fatalf("old generation %v", e)
	}
	storetest.RequireCount(t, f.db, storetest.Generations, 1)
	storetest.RequireCount(t, f.db, storetest.ArchiveRows, 0)
	storetest.RequireCount(t, f.db, storetest.MountedProjections, 0)
	path := filepath.Join(f.instance, "mods", "alpha.jar")
	original, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	damaged := bytes.Clone(original)
	damaged[0] ^= 1
	if e = os.WriteFile(path, damaged, 0600); e != nil {
		t.Fatal(e)
	}
	f.db.Close()
	f.open(t)
	q.Generation = ""
	if _, e = f.app.repo.QueryCatalogResources(ctx, f.packID, q); !errors.Is(e, mountedindex.ErrArchiveChanged) {
		t.Fatalf("accepted replaced JAR %v", e)
	}
	if e = os.WriteFile(path, original, 0600); e != nil {
		t.Fatal(e)
	}
	if e = f.app.segmentCache().Trim(0, time.Hour); e != nil {
		t.Fatal(e)
	}
	if rows, _, _, _, err := f.app.ListModContent(ctx, f.packID, f.alphaID, "item_model", 50, ""); err != nil || len(rows) != 1 {
		t.Fatalf("evicted source %v %v", rows, err)
	}
	if _, e = f.app.repo.QueryCatalogResources(ctx, f.packID, q); e != nil {
		t.Fatal(e)
	}
}

func TestMountedReceiptRollsBackOnlyFailedSourceAndRetries(t *testing.T) {
	f := newModCatalogFixture(t, false)
	ctx := t.Context()
	ids := []string{f.alphaID, f.bravoID}
	mods := make([]store.PackModRecord, len(ids))
	for i, id := range ids {
		m, err := f.app.repo.GetPackModInPack(ctx, f.packID, id)
		if err != nil {
			t.Fatal(err)
		}
		mods[i] = m
	}
	restore := storetest.RejectAlphaReceipt(t, f.db)
	failures, err := f.app.parseBatch(ctx, mods, "test-batch", false, nil)
	if err != nil || failures[0] == nil || failures[1] != nil {
		t.Fatalf("failed source not isolated: %v %v", err, failures)
	}
	pack, err := f.app.repo.GetPack(ctx, f.packID)
	if err != nil {
		t.Fatal(err)
	}
	_, env := modContentEnvironment(pack)
	for i, id := range ids {
		current, err := f.app.repo.HasCurrentScopedParse(ctx, f.packID, id, modContentParserVersion, env)
		if err != nil || current != (i == 1) {
			t.Fatalf("member %s eligible=%v err=%v", id, current, err)
		}
	}
	restore()
	retry, err := f.app.parseBatch(ctx, mods, "test-retry", false, nil)
	if err != nil || retry[0] != nil || retry[1] != nil {
		t.Fatalf("failed retry: %v %v", err, retry)
	}
	for _, id := range ids {
		r, err := f.app.repo.LatestModContentRun(ctx, id)
		if err != nil || r.Status != "succeeded" {
			t.Fatalf("retry %s: %+v %v", id, r, err)
		}
	}
	storetest.RequireCount(t, f.db, storetest.ArchiveRows, 0)
}
