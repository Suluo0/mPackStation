package service

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

// Exercise the production idle worker against the same read-only real archives
// as the opt-in cold benchmark. Foreground activity starts after committed
// staging rows exist, so deferring only the start of the build cannot pass.
func checkRealSearchDuringPublication(t *testing.T, ctx context.Context, api *API, db *sql.DB, packID, source string) {
	t.Helper()
	queue, err := task.NewQueue(store.NewTaskStore(db))
	if err != nil {
		t.Fatal(err)
	}
	api.SetTaskQueue(queue)
	defer api.CloseArchiveIndexes()
	if err := queue.RegisterHandler(task.KindCatalogInit, task.HandlerFunc(api.HandleCatalogInitTask)); err != nil {
		t.Fatal(err)
	}
	job, err := api.SubmitCatalogInit(ctx, packID, "zh_cn")
	if err != nil {
		t.Fatal(err)
	}
	worker := task.NewWorker(queue, "index-test")
	worker.Kinds, worker.WaitForIdle = []task.Kind{task.KindCatalogInit}, api.WaitForIndexIdle
	workerCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	start := time.Now()
	go func() { defer close(done); _ = worker.Run(workerCtx) }()
	defer func() { stop(); <-done }()

	checkJob := func() *task.Task {
		t.Helper()
		state, err := queue.Get(ctx, job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if state.Status == task.StatusFailed || state.Status == task.StatusCanceled {
			t.Fatalf("catalog task %s: %s %s", state.Status, state.ErrorCode, state.ErrorMessage)
		}
		return state
	}
	var staging bool
	for !staging {
		if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM catalog_entries WHERE pack_id=? LIMIT 1)", packID).Scan(&staging); err != nil {
			t.Fatal(err)
		}
		if !staging {
			if checkJob().Status == task.StatusSucceeded {
				t.Fatal("expected to observe active staging")
			}
			time.Sleep(150 * time.Millisecond)
		}
	}
	readCount := func() int {
		t.Helper()
		var n int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM catalog_entries WHERE pack_id=?", packID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	api.NoteIndexActivity()
	const recipe = "mekanism:steel_casing"
	readAt := time.Now()
	page, err := api.SearchArchiveRecipes(ctx, packID, source, recipe, "", "", 1)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != recipe {
		t.Fatalf("foreground lookup during publication: %+v %v", page, err)
	}
	lookup := time.Since(readAt)
	// Work already in a bounded transaction may finish before the safe point.
	time.Sleep(400 * time.Millisecond)
	staged := readCount()
	state := checkJob()
	if state.Status != task.StatusRunning || state.LeaseOwner != worker.ID || state.LeaseEpoch == 0 || state.Attempt != 1 {
		t.Fatalf("unexpected worker ownership before yielding: %+v", state)
	}
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		api.NoteIndexActivity()
		time.Sleep(400 * time.Millisecond)
	}
	held := checkJob()
	if n := readCount(); n != staged || staged <= 0 || held.Status != task.StatusRunning || held.LeaseOwner != state.LeaseOwner || held.LeaseEpoch != state.LeaseEpoch {
		t.Fatalf("catalog changed during search: staged=%d now=%d before=%+v after=%+v", staged, n, state, held)
	}
	t.Logf("foreground during running semantic publication: recipe=%s elapsed=%v staged_rows_stable=%d attempt=%d", recipe, lookup, staged, state.Attempt)
	for checkJob().Status != task.StatusSucceeded {
		time.Sleep(500 * time.Millisecond)
	}
	final := checkJob()
	stats, err := api.GetCatalogStats(ctx, packID, "")
	if err != nil || stats.Items < 1 || stats.Recipes < 1 || stats.Generation == "" || stats.Stale {
		t.Fatalf("publication did not finish with usable results: %+v err=%v", stats, err)
	}
	// Terminal tasks release the lease. A new claim would have incremented Attempt.
	if final.Status != task.StatusSucceeded || final.Attempt != state.Attempt || final.RecoverCount != 0 || final.LeaseEpoch != 0 || final.LeaseOwner != "" {
		t.Fatalf("unexpected completion or lease release: %+v", final)
	}
	t.Logf("completed same publication: elapsed=%v items=%d recipes=%d attempt=%d running_epoch=%d lease_released=true", time.Since(start), stats.Items, stats.Recipes, final.Attempt, held.LeaseEpoch)
}
