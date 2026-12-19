package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"testing"
	"time"

	"mpackstation/internal/provider"
	"mpackstation/internal/store"
	"mpackstation/internal/store/storetest"
	"mpackstation/internal/task"
)

// Opt-in real-byte probe; reads existing selected archives only. It deliberately
// does not mutate the shared database or call providers. A passing run measures
// extraction, not end-to-end catalog readiness.
func TestRealSelectedArchiveExtractionPerformance(t *testing.T) {
	manifest := os.Getenv("MPACK_REAL_PARSE_INPUTS")
	if manifest == "" {
		t.Skip("opt-in: set MPACK_REAL_PARSE_INPUTS to a selected-archive manifest")
	}
	data, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var input struct {
		Inputs  []struct{ ModID, File, SHA1 string }
		Missing []string
	}
	if err := json.Unmarshal(data, &input); err != nil {
		t.Fatal(err)
	}
	if len(input.Missing) > 0 || len(input.Inputs) == 0 {
		t.Fatal("probe requires the complete selected archive set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	start := time.Now()
	var readTime, hashTime, extractTime time.Duration
	var byteCount int64
	files, parsed, errorsCount := 0, 0, 0
	for i, archive := range input.Inputs {
		at := time.Now()
		content, err := os.ReadFile(archive.File)
		if err != nil {
			t.Fatal(err)
		}
		readTime += time.Since(at)
		byteCount += int64(len(content))
		at = time.Now()
		if _, _, _, err := validateMeasuredDownload(archive.SHA1, "", content); err != nil {
			t.Fatalf("selected archive %s: %v", archive.ModID, err)
		}
		hashTime += time.Since(at)
		at = time.Now()
		result, err := extractModContentArchive(ctx, bytes.NewReader(content), int64(len(content)))
		if err != nil {
			t.Fatalf("archive %s: %v", archive.ModID, err)
		}
		extractTime += time.Since(at)
		files += result.Stats.TotalFiles
		parsed += result.Stats.ParsedCount
		errorsCount += result.Stats.ErrorCount
		if (i+1)%25 == 0 {
			t.Logf("archives=%d/%d elapsed=%s", i+1, len(input.Inputs), time.Since(start))
		}
	}
	result := map[string]any{"archives": len(input.Inputs), "bytes": byteCount, "files": files, "parsed": parsed, "parseErrors": errorsCount,
		"totalMs": time.Since(start).Milliseconds(), "readMs": readTime.Milliseconds(), "hashMs": hashTime.Milliseconds(), "extractIncludingIconsMs": extractTime.Milliseconds(),
		"scope": "selected mod extraction only; excludes vanilla, persistence, overlay and catalog publication; OS file cache uncontrolled"}
	encoded, _ := json.Marshal(result)
	t.Log(string(encoded))
}

func logRealCatalogEvidence(t *testing.T, ctx context.Context, db *sql.DB, pack string, catalog ItemCatalog) {
	t.Helper()
	// Publication timestamps are execution metadata. Persisted ordering keys
	// and the semantic response are compared without the run-specific ID.
	catalog.BuiltAt = 0
	sources := make(map[string]string)
	sourceRows, err := db.QueryContext(ctx, `SELECT s.id,COALESCE(NULLIF(m.mod_id,''),s.display_name)
FROM pack_content_sources s LEFT JOIN pack_mods m ON m.pack_id=s.pack_id AND m.current_selection_id=s.selection_id
WHERE s.pack_id=?`, pack)
	if err != nil {
		t.Fatal(err)
	}
	for sourceRows.Next() {
		var id, label string
		if err := sourceRows.Scan(&id, &label); err != nil {
			sourceRows.Close()
			t.Fatal(err)
		}
		sources[id] = label
	}
	if err := sourceRows.Err(); err != nil {
		sourceRows.Close()
		t.Fatal(err)
	}
	sourceRows.Close()
	normalizeNames := func(names []store.CatalogName) {
		for i := range names {
			if label, found := sources[names[i].Source]; found {
				names[i].Source = label
			}
		}
	}
	for i := range catalog.Items {
		normalizeNames(catalog.Items[i].Names)
	}
	for i := range catalog.Blocks {
		normalizeNames(catalog.Blocks[i].Names)
	}
	sort.Strings(catalog.Warnings)
	digest := sha256.New()
	if err := json.NewEncoder(digest).Encode(catalog); err != nil {
		t.Fatal(err)
	}
	evidence := map[string]any{"catalogSha256": fmt.Sprintf("%x", digest.Sum(nil)), "items": len(catalog.Items), "blocks": len(catalog.Blocks),
		"tags": len(catalog.Tags), "recipes": len(catalog.Recipes), "locales": len(catalog.AvailableLocales)}
	var generation, completeness string
	if err := db.QueryRowContext(ctx, `SELECT g.id,g.completeness FROM packs p JOIN catalog_generations g
ON g.pack_id=p.id AND g.id=p.current_generation_id WHERE p.id=? AND g.status='ready'`, pack).Scan(&generation, &completeness); err != nil {
		t.Fatal(err)
	}
	evidence["completeness"] = completeness
	rows, err := storetest.PublishedNameOrders(ctx, db, pack, generation)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	digest.Reset()
	count := 0
	encoder := json.NewEncoder(digest)
	for rows.Next() {
		var name [6]string
		if err := rows.Scan(&name[0], &name[1], &name[2], &name[3], &name[4], &name[5]); err != nil {
			t.Fatal(err)
		}
		if err := encoder.Encode(name); err != nil {
			t.Fatal(err)
		}
		count++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	evidence["nameOrderRows"] = count
	evidence["nameOrderSha256"] = fmt.Sprintf("%x", digest.Sum(nil))
	coverage, err := db.QueryContext(ctx, `SELECT kind,resource_status,completeness,count(*),sum(scanned_count),sum(parsed_count),sum(dynamic_count),sum(invalid_count)
FROM parse_coverage WHERE pack_id=? GROUP BY kind,resource_status,completeness ORDER BY kind,resource_status,completeness`, pack)
	if err != nil {
		t.Fatal(err)
	}
	defer coverage.Close()
	digest.Reset()
	count = 0
	for coverage.Next() {
		var kind, status, completeness string
		var runs, scanned, parsed, dynamic, invalid int64
		if err := coverage.Scan(&kind, &status, &completeness, &runs, &scanned, &parsed, &dynamic, &invalid); err != nil {
			t.Fatal(err)
		}
		if err := encoder.Encode([]any{kind, status, completeness, runs, scanned, parsed, dynamic, invalid}); err != nil {
			t.Fatal(err)
		}
		count++
	}
	if err := coverage.Err(); err != nil {
		t.Fatal(err)
	}
	evidence["coverageGroups"] = count
	evidence["coverageSha256"] = fmt.Sprintf("%x", digest.Sum(nil))
	encoded, err := json.Marshal(evidence)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("catalog_evidence %s", encoded)
}

// An opt-in cold semantic rebuild on real selected bytes in a disposable test
// database. Existing instance archives and cached vanilla inputs are read-only.
// No shared runtime is started or migrated. It is not the 24 GB live-DB result.
func TestRealPackParseAndCatalogPerformance(t *testing.T) {
	manifest := os.Getenv("MPACK_REAL_PARSE_INPUTS")
	if manifest == "" {
		t.Skip("opt-in real selected inputs")
	}
	data, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var input struct {
		MCVersion, Loader, LoaderVersion, InstanceDir, MinecraftJar, MinecraftLanguage string
		Inputs                                                                         []struct{ ModID, File, SHA1 string }
	}
	if err := json.Unmarshal(data, &input); err != nil {
		t.Fatal(err)
	}
	if len(input.Inputs) == 0 {
		t.Fatal("no real inputs")
	}
	if value := os.Getenv("MPACK_REAL_PARSE_LIMIT"); value != "" {
		limit, err := strconv.Atoi(value)
		if err != nil || limit < 1 || limit > len(input.Inputs) {
			t.Fatal("invalid diagnostic archive limit")
		}
		input.Inputs = input.Inputs[:limit]
	}
	work := t.TempDir()
	if os.Getenv("MPACK_REAL_PARSE_EVIDENCE") == "1" {
		// The mutation probe may write KubeJS and a replacement archive.
		// Never point a writable pack at the supplied offline instance.
		input.InstanceDir = filepath.Join(work, "instance")
		dir := filepath.Join(input.InstanceDir, "mods")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for i, a := range input.Inputs {
			dst := filepath.Join(dir, filepath.Base(a.File))
			from, err := os.Open(a.File)
			if err != nil {
				t.Fatal(err)
			}
			to, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
			if err != nil {
				from.Close()
				t.Fatal(err)
			}
			_, err = io.Copy(to, from)
			from.Close()
			if closeErr := to.Close(); err != nil || closeErr != nil {
				t.Fatal(err, closeErr)
			}
			input.Inputs[i].File = dst
		}
	}
	for _, cache := range []struct{ src, dst string }{
		{input.MinecraftJar, filepath.Join(work, "cache", "minecraft-assets", input.MCVersion+".jar")},
		{input.MinecraftLanguage, filepath.Join(work, "cache", "minecraft-assets", input.MCVersion, "lang", "zh_cn.json")},
	} {
		bytes, err := os.ReadFile(cache.src)
		if err != nil {
			t.Fatal("offline cache required: ", err)
		}
		if err := os.MkdirAll(filepath.Dir(cache.dst), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cache.dst, bytes, 0600); err != nil {
			t.Fatal(err)
		}
	}
	db, err := store.Open(filepath.Join(work, "probe.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	api := New(db)
	api.SetProviderRegistry(provider.NewRegistry())
	budget := 8 * time.Minute
	if value := os.Getenv("MPACK_REAL_PARSE_BUDGET_SECONDS"); value != "" {
		seconds, err := strconv.Atoi(value)
		if err != nil || seconds < 1 || seconds > 1800 {
			t.Fatal("invalid diagnostic time budget")
		}
		budget = time.Duration(seconds) * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	pack, err := api.CreatePack(ctx, CreatePackInput{Name: "Real parse performance fixture", MCVersion: input.MCVersion, Loader: input.Loader, LoaderVersion: input.LoaderVersion}, "real-byte-probe")
	if err != nil {
		t.Fatal(err)
	}
	if err := api.repo.SetPackInstanceDir(ctx, pack.ID, input.InstanceDir); err != nil {
		t.Fatal(err)
	}
	for i, archive := range input.Inputs {
		now := time.Now().UnixMilli()
		info, err := os.Stat(archive.File)
		if err != nil {
			t.Fatal(err)
		}
		if err := api.repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: archive.SHA1, FilePath: archive.File, SizeBytes: info.Size(), ModIDs: []string{archive.ModID}, ParsedAt: now}); err != nil {
			t.Fatal(err)
		}
		mod := store.PackModRecord{ID: fmt.Sprintf("probe-mod-%d", i), PackID: pack.ID, Source: "local", ModID: archive.ModID, DisplayName: archive.ModID, FileName: filepath.Base(archive.File), SHA1: archive.SHA1, Status: "installed", Origin: "manual", AddedAt: now, UpdatedAt: now}
		if err := api.repo.AddPackMod(ctx, &mod); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("MPACK_PARSE_DIAG_NO_ROW_INVALIDATION") == "1" {
		// Diagnostic ablation in this disposable database only. This is never
		// a production policy or a functional acceptance test.
		for _, trigger := range []string{"catalog_mod_content_INSERT", "catalog_mod_content_UPDATE", "catalog_mod_content_DELETE"} {
			if _, err := db.Exec("DROP TRIGGER " + trigger); err != nil {
				t.Fatal(err)
			}
		}
		t.Log("diagnostic only: row invalidation triggers removed in disposable fixture")
	}
	start := time.Now()
	var queue *task.Queue
	run := func(kind task.Kind) {
		t.Helper()
		job, e := queue.RunOnce(ctx, "catalog-cold-worker")
		if e != nil {
			t.Fatal(e)
		}
		state, e := queue.Get(ctx, job.ID)
		if e != nil || state.Status != task.StatusSucceeded || state.Kind != kind {
			t.Fatalf("job %+v err=%v", state, e)
		}
	}
	if os.Getenv("MPACK_REAL_PARSE_EVIDENCE") == "1" {
		queue, err = task.NewQueue(store.NewTaskStore(db))
		if err != nil {
			t.Fatal(err)
		}
		api.SetTaskQueue(queue)
		if err = queue.RegisterHandler(task.KindParseModContent, task.HandlerFunc(api.HandleParseModContentTask)); err != nil {
			t.Fatal(err)
		}
		if err = queue.RegisterHandler(task.KindCatalogInit, task.HandlerFunc(api.HandleCatalogInitTask)); err != nil {
			t.Fatal(err)
		}
		status, err := api.PrepareCatalogSearch(ctx, pack.ID)
		if err != nil || !status.Accepted {
			t.Fatalf("prepare %+v %v", status, err)
		}
		t.Logf("cold_admission_ms=%.3f state=%s", float64(time.Since(start).Microseconds())/1000, status.State)
		run(task.KindParseModContent)
	} else {
		mods, err := api.repo.ListPackMods(ctx, pack.ID)
		if err != nil {
			t.Fatal(err)
		}
		failures, err := api.parseBatch(ctx, mods, "", false, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i, failure := range failures {
			if failure != nil {
				t.Fatalf("%s: %v", mods[i].ModID, failure)
			}
		}
	}
	parseDuration := time.Since(start)
	t.Logf("parse_and_persist_completed mods=%d elapsed_ms=%d", len(input.Inputs), parseDuration.Milliseconds())
	if os.Getenv("MPACK_REAL_PARSE_PHASE") == "parse" {
		t.Logf("diagnostic parse-only completion; excludes catalog; total_ms=%d", parseDuration.Milliseconds())
		var definitions, legacy, definitionBytes, legacyBytes, pageSize, pageCount int64
		if err := db.QueryRow(`SELECT count(*),coalesce(sum(length(CAST(raw_text AS BLOB))),0) FROM content_definitions`).Scan(&definitions, &definitionBytes); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(`SELECT count(*),coalesce(sum(length(CAST(payload AS BLOB))),0) FROM mod_content`).Scan(&legacy, &legacyBytes); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(`PRAGMA page_size`).Scan(&pageSize); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(`PRAGMA page_count`).Scan(&pageCount); err != nil {
			t.Fatal(err)
		}
		t.Logf("diagnostic_storage definitions=%d definition_payload_bytes=%d legacy_rows=%d legacy_payload_bytes=%d db_bytes=%d", definitions, definitionBytes, legacy, legacyBytes, pageSize*pageCount)
		return
	}
	if os.Getenv("MPACK_REAL_INDEX_INTERACTION") == "1" {
		for i, archive := range input.Inputs {
			if archive.ModID == "mekanism" {
				checkRealSearchDuringPublication(t, ctx, api, db, pack.ID, fmt.Sprintf("probe-mod-%d", i))
				return
			}
		}
		t.Fatal("interactive measurement requires the selected Mekanism archive")
	}
	catalogAt := time.Now()
	var catalog ItemCatalog
	if queue != nil {
		run(task.KindCatalogInit)
		current := api.mounts.active.Load()
		if current == nil {
			t.Fatal("missing snapshot")
		}
		catalog = catalogView(current.catalog.Data, current.catalog.Locale)
		catalog.Generation = current.catalog.Generation
	} else {
		catalog, err = api.RebuildItemCatalog(ctx, pack.ID, "zh_cn", "real-byte-probe")
	}
	if err != nil {
		t.Fatalf("catalog after %s: %v", time.Since(start), err)
	}
	result := map[string]any{"mods": len(input.Inputs), "parseAndPersistMs": parseDuration.Milliseconds(), "catalogIncludingVanillaMs": time.Since(catalogAt).Milliseconds(), "totalMs": time.Since(start).Milliseconds(), "scope": "real selected mod+vanilla inputs in fresh disposable DB; no network; excludes fixture setup and worker scheduling delay; OS file cache uncontrolled", "catalog": catalog}
	// Avoid dumping the large catalog. Its contents can be checked with normal
	// catalog contract regressions; this probe records only phase durations.
	delete(result, "catalog")
	encoded, _ := json.Marshal(result)
	t.Log(string(encoded))
	t.Logf("mounted totals items=%d blocks=%d recipes=%d tags=%d", len(catalog.Items), len(catalog.Blocks), len(catalog.Recipes), len(catalog.Tags))
	if queue != nil {
		pngs, e := filepath.Glob(filepath.Join(work, "cache", "semantic-icons", "*.png"))
		if e != nil || len(pngs) != 0 {
			t.Fatalf("cold build rendered %d icons: %v", len(pngs), e)
		}
		t.Log("icons_before_requests=0")
	}
	if os.Getenv("MPACK_REAL_KINDLING_SAMPLES") == "1" {
		files := map[string]string{"minecraft": input.MinecraftJar}
		for _, source := range input.Inputs {
			files[source.ModID] = source.File
		}
		verifyKindlingSamples(t, ctx, api, pack.ID, catalog, files)
	}
	if os.Getenv("MPACK_REAL_PARSE_EVIDENCE") == "1" {
		measureMountedCatalog(t, ctx, api, db, pack.ID, work, catalog)
	}
}
