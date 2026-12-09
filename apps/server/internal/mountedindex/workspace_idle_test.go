package mountedindex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"mpackstation/internal/workgate"
)

func TestForegroundSourcePromotesActiveSweepAndReusesWarmSegment(t *testing.T) {
	initial, manifest, index := workspaceFixture(t, "alpha", "beta")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := initial.Ensure(ctx, "alpha", 100); err != nil {
		t.Fatal(err)
	}
	if err := initial.Close(); err != nil {
		t.Fatal(err)
	}

	w, err := newWorkspace(manifest, index)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	gate := workgate.New(0)
	w.SetBackgroundContext(gate.Bind)
	started := make(chan struct{})
	var visits atomic.Int32
	w.beforeBuild = func(ctx context.Context, source string) error {
		if source == "alpha" && visits.Add(1) == 1 {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}
	if err := w.StartProgressive(); err != nil {
		t.Fatal(err)
	}
	waitSignal(t, started)
	release := gate.Begin()
	defer release()
	if err := w.Ensure(ctx, "alpha", 100); err != nil {
		t.Fatal(err)
	}
	state := w.Stats()
	if state.Reused != 1 || state.Built != 0 || state.Ready != 1 || state.Segments != 1 {
		t.Fatalf("selected warm source was not reused during activity: %+v", state)
	}
	hits := w.Search("diamond", "", "alpha", 10)
	if hits.Total == 0 || len(hits.ReadySources) != 1 || len(hits.PendingSources) != 1 {
		t.Fatalf("unexpected partial coverage: %+v", hits)
	}
	release()
	if err := w.WaitAll(ctx); err != nil {
		t.Fatal(err)
	}
	state = w.Stats()
	if state.Reused != 2 || state.Built != 0 || state.Segments != 1 || visits.Load() != 2 {
		t.Fatalf("sweep did not complete from the same segment: %+v, alpha visits %d", state, visits.Load())
	}
}

func TestColdSourceSearchUsesFilenameBeforeIdleAndReopensWarm(t *testing.T) {
	root := t.TempDir()
	archive := filepath.Join(root, "source.jar")
	fixtureArchive(t, archive, false)
	manifest := Manifest{Inputs: []Input{{ModID: "alpha", File: archive}, {ModID: "beta", File: archive}}}
	index := filepath.Join(root, "cache", "main.midx")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	w, err := OpenLazy(manifest, index, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	gate := workgate.New(0)
	w.SetBackgroundContext(gate.Bind)
	release := gate.Begin()
	defer release()
	cold, err := w.SearchSource(ctx, "alpha", "diamond", "", 10)
	if err != nil || cold.Complete || cold.Total == 0 || len(cold.ReadySources) != 0 || cold.SourceRevisions["alpha"] == "" {
		t.Fatalf("cold query didn't return a partial original locator: %+v (%v)", cold, err)
	}
	original, _, err := w.ReadOriginal(ctx, "alpha", cold.Hits[0].Path, cold.SourceRevisions["alpha"])
	if err != nil || len(original) == 0 {
		t.Fatalf("cold hit did not locate bytes: %v", err)
	}
	if _, err := os.Stat(index); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cold foreground search created index file: %v", err)
	}
	release()
	for {
		current, err := w.SearchSource(ctx, "alpha", "钻石", "", 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(current.ReadySources) != 0 {
			if current.Total == 0 || current.Complete || len(current.PendingSources) != 1 || current.PendingSources[0] != "beta" {
				t.Fatalf("idle did not finish only the requested source: %+v", current)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenLazy(manifest, index, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	reopened.SetBackgroundContext(gate.Bind)
	releaseWarm := gate.Begin()
	defer releaseWarm()
	warm, err := reopened.SearchSource(ctx, "alpha", "钻石", "", 10)
	if err != nil || warm.Total == 0 || len(warm.ReadySources) != 1 || len(warm.PendingSources) != 1 {
		t.Fatalf("verified persisted segment was not immediately searchable: %+v (%v)", warm, err)
	}
	stats := reopened.Stats()
	if stats.Built != 0 || stats.Reused != 1 || stats.Segments != 1 || stats.Queued != 0 {
		t.Fatalf("reopened search scheduled or rebuilt work: %+v", stats)
	}
}
