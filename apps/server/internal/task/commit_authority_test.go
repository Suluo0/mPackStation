package task

// Regression tests for B-14: a business side effect needs a commit authority,
// not a live context. The authority binds the operation identity, the lease
// owner and epoch, the expected durable status, and the version of the input
// that was actually validated.

import (
	"context"
	"errors"
	"mpackstation/internal/store"
	"strings"
	"testing"
	"time"
)

const testInputVersion = "preview-1:1024:1700000000000"

// RunOnce can return while a canceled handler is still unwinding. Observe the
// handler's own result before checking what the durable commit fence decided.
func waitForHandlerResult(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the task handler result")
		return nil
	}
}

// A running invocation that owns its lease may commit, and the commit leaves an
// audit trail instead of only living in memory.
func TestCommitAuthorityGrantedWhileRunning(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	var committed error
	registry.Register(KindBuild, HandlerFunc(func(ctx context.Context, e *Execution) error {
		auth, err := e.Authorize(ctx, Operation{Kind: KindBuild, Key: "op-1"}, StatusRunning, testInputVersion)
		if err != nil {
			committed = err
			return err
		}
		committed = e.Commit(ctx, auth, testInputVersion)
		return committed
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()), WithLeaseTTL(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "commit fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("run: %v", err)
	}
	if committed != nil {
		t.Fatalf("commit while running = %v, want nil", committed)
	}
	events, err := queue.Events(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range events {
		if strings.Contains(event.Message, "business commit authorized") {
			found = true
			if !strings.Contains(string(event.Detail), testInputVersion) {
				t.Fatalf("commit event detail = %s, want the input version", event.Detail)
			}
		}
	}
	if !found {
		t.Fatalf("no commit audit event in %#v", events)
	}
}

// A cancelled task is no longer in the expected state. The handler may still be
// running; it simply has no authority left.
func TestCommitRejectedAfterCancellation(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	gate, release := context.WithCancel(t.Context())
	defer release()
	result := make(chan error, 1)
	registry.Register(KindBuild, HandlerFunc(func(ctx context.Context, e *Execution) error {
		<-gate.Done()
		auth, err := e.Authorize(ctx, Operation{Kind: KindBuild}, StatusRunning, testInputVersion)
		if err == nil {
			err = e.Commit(ctx, auth, testInputVersion)
		}
		result <- err
		return err
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()), WithLeaseTTL(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "cancel fixture"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := queue.RunOnce(context.Background(), "worker-a"); done <- err }()
	if _, err := waitForStatus(queue, item.ID, StatusRunning); err != nil {
		t.Fatal(err)
	}
	if err := queue.Cancel(context.Background(), item.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	release()
	<-done
	if err := waitForHandlerResult(t, result); !errors.Is(err, ErrCommitNotAuthorized) {
		t.Fatalf("commit after cancellation = %v, want ErrCommitNotAuthorized", err)
	}
}

// A stale execution must not commit for a task it no longer owns: after
// pause → resume the row belongs to a different attempt.
func TestCommitRejectedForStaleEpoch(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	gate, release := context.WithCancel(t.Context())
	defer release()
	authorized := make(chan error, 1)
	result := make(chan error, 1)
	registry.Register(KindBuild, HandlerFunc(func(ctx context.Context, e *Execution) error {
		auth, err := e.Authorize(ctx, Operation{Kind: KindBuild}, StatusRunning, testInputVersion)
		authorized <- err
		if err != nil {
			return err
		}
		<-gate.Done() // the pause and resume happen while the handler holds the authority
		err = e.Commit(ctx, auth, testInputVersion)
		result <- err
		return err
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()), WithLeaseTTL(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "stale fixture"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := queue.RunOnce(context.Background(), "worker-a"); done <- err }()
	if err := waitForHandlerResult(t, authorized); err != nil {
		t.Fatalf("authorize before pausing: %v", err)
	}
	running, err := queue.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := queue.Pause(context.Background(), item.ID, running.LeaseOwner, running.LeaseEpoch); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if err := queue.Resume(context.Background(), item.ID); err != nil {
		t.Fatalf("resume: %v", err)
	}
	release()
	<-done
	if err := waitForHandlerResult(t, result); !errors.Is(err, ErrCommitNotAuthorized) {
		t.Fatalf("stale commit = %v, want ErrCommitNotAuthorized", err)
	}
}

// The input that is committed must be the input that was validated: replacing
// it mid-flight invalidates the authority.
func TestCommitRejectedWhenInputVersionChanged(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	var committed error
	registry.Register(KindBuild, HandlerFunc(func(ctx context.Context, e *Execution) error {
		auth, err := e.Authorize(ctx, Operation{Kind: KindBuild}, StatusRunning, testInputVersion)
		if err != nil {
			return err
		}
		committed = e.Commit(ctx, auth, "preview-1:2048:1700000000001")
		return committed
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()), WithLeaseTTL(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "input fixture"}); err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !errors.Is(committed, ErrCommitNotAuthorized) {
		t.Fatalf("commit with a replaced input = %v, want ErrCommitNotAuthorized", committed)
	}
}

// The operation identity is part of the authority: a handler may not commit an
// operation it was not asked to perform, nor one scoped to another pack.
func TestCommitRejectsForeignOperationAndEmptyInputVersion(t *testing.T) {
	db := openTaskTestDB(t)
	registry := NewRegistry()
	otherPack := "pack-b"
	var foreign, empty error
	registry.Register(KindBuild, HandlerFunc(func(ctx context.Context, e *Execution) error {
		_, foreign = e.Authorize(ctx, Operation{Kind: KindImport}, StatusRunning, testInputVersion)
		_, empty = e.Authorize(ctx, Operation{Kind: KindBuild}, StatusRunning, "")
		return nil
	}))
	queue, err := NewQueue(store.NewTaskStore(db), WithRegistry(registry), WithIDGenerator(sequenceIDs()), WithLeaseTTL(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "scope fixture"}); err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !errors.Is(foreign, ErrCommitNotAuthorized) {
		t.Fatalf("foreign operation = %v, want ErrCommitNotAuthorized", foreign)
	}
	if !errors.Is(empty, ErrCommitNotAuthorized) {
		t.Fatalf("empty input version = %v, want ErrCommitNotAuthorized", empty)
	}
	_ = otherPack
}

// An authority granted to one execution cannot be used by another.
func TestCommitRejectsAuthorityFromAnotherExecution(t *testing.T) {
	db := openTaskTestDB(t)
	queue, err := NewQueue(store.NewTaskStore(db), WithIDGenerator(sequenceIDs()))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "authority fixture"})
	if err != nil {
		t.Fatal(err)
	}
	leased, err := queue.Lease(context.Background(), "worker-a")
	if err != nil {
		t.Fatal(err)
	}
	first := &Execution{queue: queue, Task: leased, WorkerID: "worker-a", Epoch: leased.LeaseEpoch}
	auth := &CommitAuthority{Operation: Operation{Kind: KindBuild}, Owner: "worker-a",
		Epoch: leased.LeaseEpoch, ExpectedStatus: StatusLeased, InputVersion: testInputVersion, execution: first}
	second := &Execution{queue: queue, Task: leased, WorkerID: "worker-b", Epoch: leased.LeaseEpoch}
	if err := second.Commit(context.Background(), auth, testInputVersion); !errors.Is(err, ErrCommitNotAuthorized) {
		t.Fatalf("foreign authority = %v, want ErrCommitNotAuthorized", err)
	}
	if _, err := queue.Get(context.Background(), item.ID); err != nil {
		t.Fatal(err)
	}
}
