package task

import (
	"context"
	"testing"
	"time"

	"mpackstation/internal/store"
	"mpackstation/internal/workgate"
)

func TestIdleWorkerPausesInPlaceAndOrdinaryWorkerContinues(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gate := workgate.New(0)
	stopInitialActivity := gate.Begin()
	defer stopInitialActivity()
	const executionBudget = 200 * time.Millisecond
	queue, err := NewQueue(store.NewTaskStore(openTaskTestDB(t)), WithExecutionTimeout(executionBudget))
	if err != nil {
		t.Fatal(err)
	}
	batch, _, err := queue.Submit(ctx, SubmitRequest{Kind: KindCatalogInit, Title: "index", Payload: []byte("{}"), MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	quick, _, err := queue.Submit(ctx, SubmitRequest{Kind: KindDownload, Title: "download", Payload: []byte("{}")})
	if err != nil {
		t.Fatal(err)
	}

	running := make(chan struct{})
	continueIndex := make(chan struct{})
	finished := make(chan struct{})
	if err := queue.RegisterHandler(KindCatalogInit, HandlerFunc(func(ctx context.Context, ex *Execution) error {
		if !ex.IdleOnly() {
			t.Error("catalog leased by ordinary worker")
		}
		close(running)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-continueIndex:
		}
		if err := workgate.Checkpoint(gate.Bind(ctx)); err != nil {
			return err
		}
		close(finished)
		return nil
	})); err != nil {
		t.Fatal(err)
	}
	if err := queue.RegisterHandler(KindDownload, HandlerFunc(func(context.Context, *Execution) error { return nil })); err != nil {
		t.Fatal(err)
	}

	background := NewWorker(queue, "idle")
	background.Kinds, background.WaitForIdle = []Kind{KindCatalogInit}, gate.Wait
	done := make(chan error, 1)
	go func() { done <- background.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	select {
	case <-running:
		t.Fatal("index started during initial activity")
	case <-time.After(30 * time.Millisecond):
	}
	stopInitialActivity()
	select {
	case <-running:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	stopSearching := gate.Begin()
	defer stopSearching()
	close(continueIndex)
	completed, err := queue.runOnce(ctx, "ordinary", []string{string(KindCatalogInit)}, true, false)
	if err != nil || completed.ID != quick.ID {
		t.Fatalf("ordinary worker = %v, %v", completed, err)
	}
	select {
	case <-finished:
		t.Fatal("running index continued during foreground search")
	case <-time.After(2 * executionBudget):
	}
	observed, err := queue.Get(ctx, batch.ID)
	if err != nil || observed.Status != StatusRunning || observed.Attempt != 1 {
		t.Fatalf("yielded execution = %v, %v", observed, err)
	}
	stopSearching()
	select {
	case <-finished:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for {
		observed, err = queue.Get(ctx, batch.ID)
		if err != nil {
			t.Fatal(err)
		}
		if observed.Status == StatusSucceeded {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	if observed.Attempt != 1 || observed.ErrorCode != "" {
		t.Fatalf("yield consumed retry budget: %+v", observed)
	}
}

func TestIdleWorkerStillTimesOutActiveWork(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	queue, err := NewQueue(store.NewTaskStore(openTaskTestDB(t)), WithExecutionTimeout(100*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(ctx, SubmitRequest{Kind: KindCatalogInit, Title: "index", Payload: []byte("{}"), MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	gate := workgate.New(0)
	if err := queue.RegisterHandler(KindCatalogInit, HandlerFunc(func(ctx context.Context, ex *Execution) error {
		close(started)
		// This operation has not arrived at a safe boundary and does not
		// cooperate with cancellation. Its lease still has to be fenced out.
		<-release
		return ctx.Err()
	})); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := queue.runOnce(ctx, "idle", []string{string(KindCatalogInit)}, false, true)
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	stopSearching := gate.Begin()
	defer stopSearching()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("active idle-worker work was able to exceed the hard execution timeout")
	}
	current, err := queue.Get(ctx, item.ID)
	if err != nil || current.Status != StatusFailed || current.ErrorCode != "task_execution_timeout" {
		t.Fatalf("active idle worker timeout outcome = %+v, %v", current, err)
	}
}

func TestIdleWorkerCanCancelAtForegroundCheckpoint(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	queue, err := NewQueue(store.NewTaskStore(openTaskTestDB(t)), WithExecutionTimeout(200*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(ctx, SubmitRequest{Kind: KindCatalogInit, Title: "index", Payload: []byte("{}"), MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	gate := workgate.New(0)
	stopSearching := gate.Begin()
	defer stopSearching()
	started := make(chan struct{})
	if err := queue.RegisterHandler(KindCatalogInit, HandlerFunc(func(ctx context.Context, ex *Execution) error {
		close(started)
		return workgate.Checkpoint(gate.Bind(ctx))
	})); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := queue.runOnce(ctx, "idle", []string{string(KindCatalogInit)}, false, true)
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := queue.Cancel(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("foreground wait blocked user cancellation")
	}
	current, err := queue.Get(ctx, item.ID)
	if err != nil || current.Status != StatusCanceled || current.Attempt != 1 {
		t.Fatalf("yielded task cancellation = %+v, %v", current, err)
	}
}

func TestIdleWorkerShutdownRecoversExpiredParkedLease(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	workerCtx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	clock := &fakeClock{now: time.UnixMilli(1000)}
	const leaseTTL = 500 * time.Millisecond
	queue, err := NewQueue(store.NewTaskStore(openTaskTestDB(t)), WithClock(clock), WithLeaseTTL(leaseTTL), WithExecutionTimeout(100*time.Millisecond), WithDrainGrace(50*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(ctx, SubmitRequest{Kind: KindCatalogInit, Title: "index", Payload: []byte("{}"), MaxAttempts: 2})
	if err != nil {
		t.Fatal(err)
	}
	gate := workgate.New(0)
	stopSearching := gate.Begin()
	defer stopSearching()
	started := make(chan struct{})
	if err := queue.RegisterHandler(KindCatalogInit, HandlerFunc(func(ctx context.Context, ex *Execution) error {
		if ex.Task.Attempt == 1 {
			close(started)
		}
		return workgate.Checkpoint(gate.Bind(ctx))
	})); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := queue.runOnce(workerCtx, "old-idle", []string{string(KindCatalogInit)}, false, true)
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	stopWorker()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("worker shutdown did not interrupt foreground wait")
	}
	if remaining := queue.Drain(ctx); len(remaining) != 0 {
		t.Fatalf("shutdown left a parked handler behind: %+v", remaining)
	}
	if recovered, err := queue.Recover(ctx); err != nil || recovered != 0 {
		t.Fatalf("a live lease was recovered prematurely: %d, %v", recovered, err)
	}
	clock.Advance(2 * leaseTTL)
	if recovered, err := queue.Recover(ctx); err != nil || recovered != 1 {
		t.Fatalf("expired lease recovery: %d, %v", recovered, err)
	}
	stopSearching()
	if _, err := queue.runOnce(ctx, "new-idle", []string{string(KindCatalogInit)}, false, true); err != nil {
		t.Fatal(err)
	}
	current, err := queue.Get(ctx, item.ID)
	if err != nil || current.Status != StatusSucceeded || current.Attempt != 2 || current.RecoverCount != 1 {
		t.Fatalf("recovered parked work = %+v, %v", current, err)
	}
}
