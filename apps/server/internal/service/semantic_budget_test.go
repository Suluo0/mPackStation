package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"testing"
	"time"

	"mpackstation/internal/provider"
	"mpackstation/internal/store"
	"mpackstation/internal/store/storetest"
)

// Saturate the process across independent API instances. An operation that
// cannot get a reservation must not start a parse, write a run or leak permits.
func TestSemanticBudgetCancellationAndRecovery(t *testing.T) {
	first, second := newModCatalogFixture(t, false), newModCatalogFixture(t, false)
	func() {
		for range 2 {
			if !semanticWork.TryAcquire(archiveParseReservation) {
				t.Fatal("parse capacity missing")
			}
			defer semanticWork.Release(archiveParseReservation)
		}
		done := make(chan error, 2)
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		go func() { _, err := first.app.ParseModContentSync(ctx, first.packID, first.alphaID); done <- err }()
		go func() { _, err := second.app.ParseModContentSync(ctx, second.packID, second.bravoID); done <- err }()
		for range 2 {
			if err := <-done; !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("unexpected admission", err)
			}
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if _, err := first.app.ParseModContentSync(ctx, first.packID, first.alphaID); err != nil {
		t.Fatal(err)
	}
	if _, err := second.app.RebuildItemCatalog(ctx, second.packID, "en_us", "recovered"); err != nil {
		t.Fatal(err)
	}
	if !semanticWork.TryAcquire(semanticWorkBudget) {
		t.Fatal("reservation leaked after publication")
	}
	semanticWork.Release(semanticWorkBudget)
}

// Exercise the reservation at the point where each worker actually holds its
// verified archive. The third parser must wait, even for another pack.
func TestTwoParsingWorkersShareBudgetAcrossPacks(t *testing.T) {
	runTwoParsingWorkers(t, 20*time.Second, newModCatalogFixture(t, false), newModCatalogFixture(t, false), newModCatalogFixture(t, false))
}

// Opt in separately so this does not overlap a large catalog probe. Copy only
// the three largest verified inputs into independent disposable packs.
func TestRealConcurrentArchiveBudget(t *testing.T) {
	path := os.Getenv("MPACK_REAL_PARSE_INPUTS")
	if path == "" || os.Getenv("MPACK_REAL_CONCURRENT") != "1" {
		t.Skip("opt-in real archive concurrency")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(path)
	check(err)
	var manifest struct {
		MCVersion, Loader, LoaderVersion string
		Inputs                           []struct {
			ModID, File, SHA1 string
			Size              int64
		}
	}
	check(json.Unmarshal(b, &manifest))
	if len(manifest.Inputs) < 3 {
		t.Fatal("need at least three input files")
	}
	for i, src := range manifest.Inputs {
		info, err := os.Stat(src.File)
		check(err)
		manifest.Inputs[i].Size = info.Size()
	}
	sort.Slice(manifest.Inputs, func(i, j int) bool { return manifest.Inputs[i].Size > manifest.Inputs[j].Size })
	var fixtures []*modCatalogFixture
	for _, src := range manifest.Inputs[:3] {
		ctx := t.Context()
		f := &modCatalogFixture{dbPath: filepath.Join(t.TempDir(), "worker.db"), instance: t.TempDir(), alphaID: src.ModID}
		f.open(t)
		t.Cleanup(func() { f.app.CloseArchiveIndexes(); _ = f.db.Close() })
		f.app.SetProviderRegistry(provider.NewRegistry())
		pack, err := f.app.CreatePack(ctx, CreatePackInput{Name: "worker", MCVersion: manifest.MCVersion, Loader: manifest.Loader, LoaderVersion: manifest.LoaderVersion}, "concurrent")
		check(err)
		f.packID = pack.ID
		check(f.app.repo.SetPackInstanceDir(ctx, f.packID, f.instance))
		name := filepath.Base(src.File)
		check(os.Mkdir(filepath.Join(f.instance, "mods"), 0700))
		copyPath := filepath.Join(f.instance, "mods", name)
		in, err := os.Open(src.File)
		check(err)
		out, err := os.OpenFile(copyPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		check(err)
		n, err := io.Copy(out, in)
		check(in.Close())
		check(out.Close())
		check(err)
		if n != src.Size || src.SHA1 == "" {
			t.Fatal("incomplete input", src.ModID)
		}
		check(f.app.repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: src.SHA1, FilePath: copyPath, SizeBytes: n, ModIDs: []string{src.ModID}}))
		check(f.app.repo.AddPackMod(ctx, &store.PackModRecord{ID: f.alphaID, ModID: src.ModID, PackID: f.packID, Source: "local", FileName: name, SHA1: src.SHA1, Status: "installed", Origin: "manual", DisplayName: src.ModID}))
		t.Logf("worker=%s input_bytes=%d sha1=%s", src.ModID, n, src.SHA1)
		fixtures = append(fixtures, f)
	}
	runTwoParsingWorkers(t, 8*time.Minute, fixtures[0], fixtures[1], fixtures[2])
	for _, f := range fixtures {
		check(store.CheckIntegrity(f.db))
		storetest.RequireCount(t, f.db, storetest.ParseRuns, 1)
	}
}

func runTwoParsingWorkers(t *testing.T, limit time.Duration, f1, f2, f3 *modCatalogFixture) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	ready := make(chan struct{}, 2)
	release := make(chan struct{})
	done := make(chan error, 2)
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	for _, f := range []*modCatalogFixture{f1, f2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.app.parseAndPersistModContentOpts(ctx, f.packID, f.alphaID, "", func(p float64, _ string) {
				if p == 30 {
					ready <- struct{}{}
					select {
					case <-release:
					case <-ctx.Done():
					}
				}
			}, true)
			done <- err
		}()
	}
	for range 2 {
		select {
		case <-ready:
		case err := <-done:
			t.Fatal("early exit", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	t.Logf("active=2 reserved_bytes=%d heap_at_barrier=%d", 2*archiveParseReservation, mem.HeapAlloc)
	wait, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	if _, err := f3.app.ParseModContentSync(wait, f3.packID, f3.alphaID); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("third parse got %v", err)
	}
	storetest.RequireCount(t, f3.db, storetest.ParseRuns, 0)
	close(release)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f3.app.ParseModContentSync(ctx, f3.packID, f3.alphaID); err != nil {
		t.Fatal(err)
	}
}
