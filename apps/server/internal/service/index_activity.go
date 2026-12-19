package service

import (
	"context"
	"time"

	"golang.org/x/sync/semaphore"
	"mpackstation/internal/task"
)

const indexIdleGrace = 4 * time.Second

// Reserve room for the heavy phases across packs and queue workers, including
// direct rebuilds. These estimates limit concurrency, not the Go heap or RSS.
// A full snapshot, icon renderer and publisher share one reservation. A single
// mod can hold both archive bytes and decoded definitions. Foreground lookups
// use their existing bounded readers without waiting behind a whole pack.
const (
	semanticWorkBudget      = 4 << 30
	archiveParseReservation = 2 << 30
)

var semanticWork = semaphore.NewWeighted(semanticWorkBudget)

func (a *API) beginIndexForeground() func() {
	if a == nil || a.indexActivity == nil {
		return func() {}
	}
	return a.indexActivity.Begin()
}

// NoteIndexActivity extends the quiet window for locally handled input.
func (a *API) NoteIndexActivity() {
	a.beginIndexForeground()()
}

func (a *API) indexWorkContext(ctx context.Context, execution *task.Execution) context.Context {
	// A production idle worker owns these jobs. Direct handler fixtures do
	// not need to wait for a wall-clock grace period.
	if execution != nil && execution.IdleOnly() && a.indexActivity != nil {
		ctx = a.indexActivity.Bind(ctx)
	}
	return ctx
}

// WaitForIndexIdle gates admission to the partition of the durable queue.
func (a *API) WaitForIndexIdle(ctx context.Context) error {
	if a == nil || a.indexActivity == nil {
		return ctx.Err()
	}
	return a.indexActivity.Wait(ctx)
}
