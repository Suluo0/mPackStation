package service

import (
	"context"
	"runtime"
	"sync"

	"mpackstation/internal/workgate"
)

// Bound process-wide render concurrency. A single accepted texture may decode
// to 16 million pixels, and a model can retain multiple decoded face textures.
// This limits simultaneous render jobs, not per-model bytes or process heap.
const maxConcurrentIconRenders = 2

var iconRenderSlots = make(chan struct{}, maxConcurrentIconRenders)

type iconRenderResult struct {
	id     string
	reason string
	data   []byte
}

// renderIconResults runs at most min(GOMAXPROCS, the hard process cap) jobs per
// caller, while iconRenderSlots shares the cap across concurrent callers. The
// output is indexed by input position, so completion order cannot affect order.
func renderIconResults(ctx context.Context, keys []string, render func(string) iconRenderResult) ([]iconRenderResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	results := make([]iconRenderResult, len(keys))
	if len(keys) == 0 {
		return results, nil
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > maxConcurrentIconRenders {
		workers = maxConcurrentIconRenders
	}
	if workers > len(keys) {
		workers = len(keys)
	}
	jobs := make(chan int)
	completed := make(chan struct{}, workers)
	var group sync.WaitGroup
	group.Add(workers)
	for worker := 0; worker < workers; worker++ {
		go func() {
			defer group.Done()
			for index := range jobs {
				select {
				case iconRenderSlots <- struct{}{}:
				case <-ctx.Done():
					return
				}
				// A ready slot and cancellation can both win select. Do not start
				// another decode after cancellation has already been observed.
				if ctx.Err() != nil {
					<-iconRenderSlots
					return
				}
				result := render(keys[index])
				<-iconRenderSlots
				if ctx.Err() != nil {
					return
				}
				results[index] = result
				completed <- struct{}{}
			}
		}()
	}

	// Only the coordinator enters a foreground checkpoint. Finish the current
	// wave before parking, so an unfinished decoder continues to count toward
	// the execution timeout even if another icon is ready.
	var dispatchErr error
dispatch:
	for first := 0; first < len(keys); first += workers {
		if dispatchErr = workgate.Checkpoint(ctx); dispatchErr != nil {
			break
		}
		last := min(first+workers, len(keys))
		for index := first; index < last; index++ {
			select {
			case jobs <- index:
			case <-ctx.Done():
				break dispatch
			}
		}
		for range last - first {
			select {
			case <-completed:
			case <-ctx.Done():
				break dispatch
			}
		}
	}

	close(jobs)
	group.Wait()
	if dispatchErr != nil {
		return nil, dispatchErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}
