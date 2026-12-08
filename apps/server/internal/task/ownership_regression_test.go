package task

// Regression tests for batch 1 (2026-10-13): operation identity scope (B-17),
// single terminal owner and epoch-fenced cancellation (B-18), handler deadline
// and panic isolation (B-12), and one queue shared by controls and execution
// (B-01). Each case fails against the pre-fix behaviour it names.

import (
	"context"
	"errors"
	"fmt"
	"mpackstation/internal/store"
	"sync/atomic"
	"testing"
	"time"
)

// B-17: an idempotency key names one business operation. Reusing it for a
// different kind must be a request conflict instead of returning the unrelated
// task that happens to carry the same payload.
func TestSubmitRejectsIdempotencyKeyReusedAcrossKind(t *testing.T) {
	db := openTaskTestDB(t)
	queue, err := NewQueue(store.NewTaskStore(db), WithIDGenerator(sequenceIDs()))
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"mod":"sodium"}`)
	first, _, err := queue.Submit(context.Background(), SubmitRequest{
		Kind: KindDownload, Title: "下载", Payload: payload, IdempotencyKey: "op-key",
	})
	if err != nil {
		t.Fatalf("submit download: %v", err)
	}
	_, _, err = queue.Submit(context.Background(), SubmitRequest{
		Kind: KindBuild, Title: "构建", Payload: payload, IdempotencyKey: "op-key",
	})
	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("same key reused for another kind = %v, want ErrIdempotencyConflict", err)
	}
	current, err := queue.Get(context.Background(), first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Kind != KindDownload {
		t.Fatalf("conflicting submit mutated the original task kind to %q", current.Kind)
	}
}

// B-17: the same key inside another pack is another operation, not a replay.
func TestSubmitRejectsIdempotencyKeyReusedAcrossPack(t *testing.T) {
	db := openTaskTestDB(t)
	queue, err := NewQueue(store.NewTaskStore(db), WithIDGenerator(sequenceIDs()))
	if err != nil {
		t.Fatal(err)
	}
	packA, packB := "pack-a", "pack-b"
	payload := []byte(`{"mod":"sodium"}`)
	if _, _, err := queue.Submit(context.Background(), SubmitRequest{
		PackID: &packA, Kind: KindDownload, Title: "下载", Payload: payload, IdempotencyKey: "pack-op",
	}); err != nil {
		t.Fatalf("submit pack A: %v", err)
	}
	_, _, err = queue.Submit(context.Background(), SubmitRequest{
		PackID: &packB, Kind: KindDownload, Title: "下载", Payload: payload, IdempotencyKey: "pack-op",
	})
	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("same key reused across packs = %v, want ErrIdempotencyConflict", err)
	}
	// The same pack and payload is still a legitimate replay.
	again, reused, err := queue.Submit(context.Background(), SubmitRequest{
		PackID: &packA, Kind: KindDownload, Title: "下载", Payload: []byte(`{ "mod" : "sodium" }`), IdempotencyKey: "pack-op",
	})
	if err != nil || !reused {
		t.Fatalf("replay inside the same pack = task %v reused %v err %v", again, reused, err)
	}
}

// B-18: exactly one writer commits a terminal state. When the handler already
// committed success, the runner must not write again — the pre-fix runner
// returned ErrLeaseLost for a task whose durable state was already correct.
func TestRunOnceAcceptsHandlerOwnedTerminalState(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	registry.Register(KindBuild, HandlerFunc(func(ctx context.Context, execution *Execution) error {
		return execution.Succeed(ctx, "handler owned the outcome")
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()), WithLeaseTTL(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "构建"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("run once with handler-owned success = %v, want nil", err)
	}
	current, err := queue.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != StatusSucceeded || current.Message != "handler owned the outcome" {
		t.Fatalf("terminal state = %#v", current)
	}
}

// B-18: a handler that commits its own failure also owns that attempt.
func TestRunOnceAcceptsHandlerOwnedFailure(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	registry.Register(KindBuild, HandlerFunc(func(ctx context.Context, execution *Execution) error {
		return execution.Fail(ctx, &TaskError{Code: "domain_rejected", Message: "领域校验失败"})
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()), WithLeaseTTL(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "构建"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("run once with handler-owned failure = %v, want nil", err)
	}
	current, err := queue.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != StatusFailed || current.ErrorCode != "domain_rejected" {
		t.Fatalf("terminal state = %#v", current)
	}
}

// B-18: after pause → resume, a stale handler whose context was cancelled by
// the pause must not cancel the replacement execution. The pre-fix runner used
// an unfenced Cancel and turned the resumed task into canceled.
func TestStaleHandlerCancellationDoesNotCancelResumedTask(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	release := make(chan struct{})
	registry.Register(KindBuild, HandlerFunc(func(ctx context.Context, _ *Execution) error {
		<-ctx.Done() // caused by the pause
		<-release    // the task is resumed before the handler unwinds
		return ctx.Err()
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()), WithLeaseTTL(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "构建"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := queue.RunOnce(context.Background(), "worker-a"); done <- err }()

	running, err := waitForStatus(queue, item.ID, StatusRunning)
	if err != nil {
		t.Fatal(err)
	}
	if err := queue.Pause(context.Background(), item.ID, running.LeaseOwner, running.LeaseEpoch); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if err := queue.Resume(context.Background(), item.ID); err != nil {
		t.Fatalf("resume: %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("stale handler exit = %v, want nil", err)
	}
	current, err := queue.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != StatusQueued {
		t.Fatalf("resumed task status = %q, want queued (stale cancel must not win)", current.Status)
	}
}

// B-12: a handler that panics becomes a durable failure instead of taking the
// worker down. Without recover the panic escapes RunOnce and kills the process.
func TestHandlerPanicBecomesDurableFailure(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	registry.Register(KindBuild, HandlerFunc(func(context.Context, *Execution) error {
		panic("handler bug")
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()), WithLeaseTTL(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "构建"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("run once after panic: %v", err)
	}
	current, err := queue.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != StatusFailed || current.ErrorCode != "task_panic" {
		t.Fatalf("panicked task = %#v, want failed/task_panic", current)
	}
}

// B-12: a handler that ignores context cancellation still loses its lease at
// the execution deadline. The pre-fix runner had no deadline at all and would
// keep renewing the lease indefinitely.
func TestExecutionDeadlineFailsHungHandler(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	blocked := make(chan struct{})
	t.Cleanup(func() { close(blocked) })
	registry.Register(KindBuild, HandlerFunc(func(context.Context, *Execution) error {
		<-blocked // deliberately ignores ctx
		return nil
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()),
		WithLeaseTTL(time.Hour), WithExecutionTimeout(30*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "构建"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("run once with hung handler: %v", err)
	}
	current, err := queue.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != StatusFailed || current.ErrorCode != "task_execution_timeout" {
		t.Fatalf("hung task = %#v, want failed/task_execution_timeout", current)
	}
}

// B-01: user controls and execution share one queue instance, so a pause
// reaches the handler context that is actually running. A queue built
// separately by the transport could only flip the row and wait for a
// heartbeat.
func TestHTTPAdapterPauseCancelsRunningHandlerOnSameQueue(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	var cancelled atomic.Bool
	started := make(chan struct{})
	registry.Register(KindBuild, HandlerFunc(func(ctx context.Context, _ *Execution) error {
		close(started)
		<-ctx.Done()
		cancelled.Store(true)
		return ctx.Err()
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()), WithLeaseTTL(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	adapter := NewHTTPAdapter(queue)
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "构建"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := queue.RunOnce(context.Background(), "worker-a"); done <- err }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not start")
	}
	if _, err := waitForStatus(queue, item.ID, StatusRunning); err != nil {
		t.Fatal(err)
	}
	if err := adapter.Pause(context.Background(), item.ID); err != nil {
		t.Fatalf("adapter pause: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !cancelled.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !cancelled.Load() {
		t.Fatal("pause did not reach the running handler on the shared queue")
	}
	<-done
	current, err := queue.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != StatusPaused {
		t.Fatalf("paused task status = %q", current.Status)
	}
}

// A queue constructed without a database handle is unavailable rather than
// silently inventing a second task owner.
func TestHTTPAdapterWithoutQueueIsUnavailable(t *testing.T) {
	adapter := NewHTTPAdapter(nil)
	if err := adapter.Cancel(context.Background(), "any"); !IsAdapterUnavailable(err) {
		t.Fatalf("cancel without queue = %v, want unavailable", err)
	}
}

// waitForStatus polls the durable row until it reaches want. Polling the
// database rather than signalling from the handler keeps the assertion about
// committed state instead of about goroutine scheduling.
func waitForStatus(queue *Queue, id string, want Status) (*Task, error) {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		current, err := queue.Get(context.Background(), id)
		if err == nil && current.Status == want {
			return current, nil
		}
		time.Sleep(5 * time.Millisecond)
	}
	current, err := queue.Get(context.Background(), id)
	if err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("task never reached %q (last %q)", want, current.Status)
}
