package task

// Regression tests for the second repair pass (2026-10-13): handler work that
// outlives its durable turn (B-12) and terminal-state ownership against a
// racing lease renewal (B-18).
//
// Ending a task's turn — timeout, cancel, pause — ends the row's turn, not the
// goroutine's. These tests pin down what the queue owes that goroutine: an
// owner, a bounded unwind budget, a commit fence, and an admission rule that
// keeps two executions of one operation from overlapping.

import (
	"context"
	"errors"
	"mpackstation/internal/store"
	"sync/atomic"
	"testing"
	"time"
)

// B-12: the review regression. A timed-out handler that is still running must
// not be overlapped by a retry entering the same business operation.
func TestTimedOutHandlerWorkCannotOverlapRetry(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	release := make(chan struct{})
	released := make(chan struct{})
	var calls atomic.Int32
	var active atomic.Bool
	var overlap atomic.Bool
	defer func() {
		close(release)
		select {
		case <-released:
		case <-time.After(2 * time.Second):
			t.Error("leftover handler did not exit after the fixture released it")
		}
	}()
	registry.Register(KindBuild, HandlerFunc(func(ctx context.Context, _ *Execution) error {
		if calls.Add(1) == 1 {
			active.Store(true)
			<-release // ignores ctx: the work is still running
			active.Store(false)
			close(released)
			return nil
		}
		overlap.Store(active.Load())
		return nil
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()),
		WithLeaseTTL(time.Hour), WithExecutionTimeout(50*time.Millisecond), WithDrainGrace(80*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "overlap fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("first run: %v", err)
	}
	current, err := queue.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != StatusFailed || current.ErrorCode != "task_execution_timeout" {
		t.Fatalf("timed out task = %s/%s", current.Status, current.ErrorCode)
	}
	if err := queue.Retry(context.Background(), item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("retry run: %v", err)
	}
	if overlap.Load() {
		t.Fatal("retry entered the business handler while the timed-out handler still owned active work")
	}
	// The refusal is explicit and visible, not a silent skip.
	current, err = queue.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.ErrorCode != "task_orphan_work_active" {
		t.Fatalf("refused attempt error code = %q, want task_orphan_work_active", current.ErrorCode)
	}
}

// B-12/B-14: leftover work keeps its commit fence. A handler that wakes up
// after its turn ended must not be able to write the row it no longer owns.
func TestAbandonedHandlerCannotCommitAfterItsTurn(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	release := make(chan struct{})
	released := make(chan struct{})
	var lateCommit atomic.Value
	registry.Register(KindBuild, HandlerFunc(func(ctx context.Context, e *Execution) error {
		<-ctx.Done()
		<-release
		defer close(released)
		if err := e.Succeed(ctx, "late commit"); err == nil {
			lateCommit.Store(true)
		}
		return nil
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()),
		WithLeaseTTL(time.Hour), WithExecutionTimeout(40*time.Millisecond), WithDrainGrace(100*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "late commit fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("run: %v", err)
	}
	close(release)
	select {
	case <-released:
	case <-time.After(2 * time.Second):
		t.Fatal("leftover handler did not exit")
	}
	if lateCommit.Load() != nil {
		t.Fatal("an abandoned handler committed a terminal state after its turn ended")
	}
	current, err := queue.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != StatusFailed || current.ErrorCode != "task_execution_timeout" {
		t.Fatalf("row after late commit attempt = %s/%s", current.Status, current.ErrorCode)
	}
}

// B-12: leftover work has an owner until it exits. The record must appear while
// the work is still running and disappear once it returns.
func TestSupervisedWorkHasOwnerUntilItExits(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	release := make(chan struct{})
	released := make(chan struct{})
	registry.Register(KindBuild, HandlerFunc(func(context.Context, *Execution) error {
		<-release
		close(released)
		return nil
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()),
		WithLeaseTTL(time.Hour), WithExecutionTimeout(40*time.Millisecond), WithDrainGrace(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "owner fixture"}); err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("run: %v", err)
	}
	supervised := queue.SupervisedExecutions()
	if len(supervised) != 1 {
		t.Fatalf("supervised records = %d, want 1", len(supervised))
	}
	if supervised[0].State != string(supervisionDraining) {
		t.Fatalf("supervised state = %q, want draining", supervised[0].State)
	}
	close(release)
	select {
	case <-released:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not exit")
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(queue.SupervisedExecutions()) > 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if left := queue.SupervisedExecutions(); len(left) != 0 {
		t.Fatalf("supervision record survived the handler exit: %#v", left)
	}
}

// B-12: work that exceeded the drain budget is quarantined, and a further
// attempt is refused immediately instead of spending another budget.
func TestQuarantinedWorkRefusesWithoutAnotherGraceWait(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	release := make(chan struct{})
	released := make(chan struct{})
	var calls atomic.Int32
	registry.Register(KindBuild, HandlerFunc(func(ctx context.Context, _ *Execution) error {
		if calls.Add(1) == 1 {
			<-release
			close(released)
			return nil
		}
		return nil
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()),
		WithLeaseTTL(time.Hour), WithExecutionTimeout(40*time.Millisecond), WithDrainGrace(300*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		close(release)
		select {
		case <-released:
		case <-time.After(2 * time.Second):
		}
	}()
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "quarantine fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("first run: %v", err)
	}
	// First refusal pays the drain budget, second one must not.
	start := time.Now()
	if err := queue.awaitPriorWork(context.Background(), item.ID); !errors.Is(err, ErrOrphanWorkActive) {
		t.Fatalf("first admission check = %v, want ErrOrphanWorkActive", err)
	}
	first := time.Since(start)
	if first < 250*time.Millisecond {
		t.Fatalf("first admission check waited %s, want the drain grace", first)
	}
	start = time.Now()
	if err := queue.awaitPriorWork(context.Background(), item.ID); !errors.Is(err, ErrOrphanWorkActive) {
		t.Fatalf("second admission check = %v, want ErrOrphanWorkActive", err)
	}
	second := time.Since(start)
	if second > 150*time.Millisecond {
		t.Fatalf("second admission check waited %s, quarantined work must be refused at once", second)
	}
	if calls.Load() != 1 {
		t.Fatalf("handler invocations = %d, want 1 (no overlapping execution)", calls.Load())
	}
}

// B-12: a handler that unwinds cooperatively within the budget must not block
// the next attempt forever — the budget is a wait, not a permanent refusal.
func TestCooperativeUnwindDoesNotBlockNextAttempt(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	var calls atomic.Int32
	registry.Register(KindBuild, HandlerFunc(func(ctx context.Context, _ *Execution) error {
		if calls.Add(1) == 1 {
			<-ctx.Done() // pause
			time.Sleep(120 * time.Millisecond)
			return ctx.Err()
		}
		return nil
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()),
		WithLeaseTTL(time.Hour), WithDrainGrace(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "unwind fixture"})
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
	if err := <-done; err != nil {
		t.Fatalf("paused run: %v", err)
	}
	if err := queue.Resume(context.Background(), item.ID); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("resumed run: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("handler invocations = %d, want 2 (the unwind released the next attempt)", calls.Load())
	}
	current, err := queue.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != StatusSucceeded {
		t.Fatalf("resumed task = %s, want succeeded", current.Status)
	}
}

// B-12: shutdown drains supervised work and reports what is still running
// instead of abandoning goroutines without a trace.
func TestDrainWaitsAndReportsLeftoverWork(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	release := make(chan struct{})
	released := make(chan struct{})
	registry.Register(KindBuild, HandlerFunc(func(context.Context, *Execution) error {
		<-release
		close(released)
		return nil
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()),
		WithLeaseTTL(time.Hour), WithExecutionTimeout(40*time.Millisecond), WithDrainGrace(150*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "drain fixture"}); err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("run: %v", err)
	}
	if left := queue.Drain(context.Background()); len(left) != 1 {
		t.Fatalf("drain reported %d records, want the one running handler", len(left))
	}
	close(release)
	select {
	case <-released:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not exit")
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(queue.Drain(context.Background())) > 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if left := queue.Drain(context.Background()); len(left) != 0 {
		t.Fatalf("drain still reports %#v after the handler exited", left)
	}
}

// B-18: a renewal that races a committed terminal state must not turn a
// successful task into a runner error. Committing clears the lease, so the
// renewal that follows is expected to fail.
func TestTerminalCommitSurvivesLateHeartbeat(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	registry.Register(KindBuild, HandlerFunc(func(ctx context.Context, e *Execution) error {
		if err := e.Succeed(ctx, "completed business operation"); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
		case <-time.After(300 * time.Millisecond):
		}
		return nil
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()),
		WithLeaseTTL(150*time.Millisecond), WithExecutionTimeout(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "heartbeat fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("durable success reported as runner error: %v", err)
	}
	current, err := queue.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != StatusSucceeded {
		t.Fatalf("status = %s, want succeeded", current.Status)
	}
}

// B-18: the same coordination must not swallow a real lease loss. When the
// handler committed nothing and the lease is taken away, the runner reports it.
func TestGenuineLeaseLossStillSurfaces(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	release := make(chan struct{})
	released := make(chan struct{})
	registry.Register(KindBuild, HandlerFunc(func(context.Context, *Execution) error {
		<-release // ignores ctx: never commits anything
		close(released)
		return nil
	}))
	clock := &fakeClock{now: time.UnixMilli(1_000_000)}
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()), WithClock(clock),
		WithLeaseTTL(time.Second), WithExecutionTimeout(time.Hour), WithDrainGrace(100*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		close(release)
		select {
		case <-released:
		case <-time.After(2 * time.Second):
		}
	}()
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "lease loss fixture"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := queue.RunOnce(context.Background(), "worker-a"); done <- err }()
	if _, err := waitForStatus(queue, item.ID, StatusRunning); err != nil {
		t.Fatal(err)
	}
	// The lease expires without the handler ever committing: this is what
	// recovery would take away, and the renewal must report it.
	clock.Advance(5 * time.Second)
	select {
	case err := <-done:
		if !errors.Is(err, ErrLeaseLost) {
			t.Fatalf("runner result = %v, want ErrLeaseLost", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not report the lost lease")
	}
	current, err := queue.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status == StatusSucceeded {
		t.Fatal("a lost lease produced a successful task")
	}
}
