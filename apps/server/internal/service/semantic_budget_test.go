package service

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"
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
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	f1, f2, f3 := newModCatalogFixture(t, false), newModCatalogFixture(t, false), newModCatalogFixture(t, false)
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
	projectIndexCount(t, f3.db, "SELECT COUNT(*) FROM mod_content_runs", 0)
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
