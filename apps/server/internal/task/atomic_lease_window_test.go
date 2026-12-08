package task

import (
	"context"
	"errors"
	"mpackstation/internal/store"
	"runtime"
	"testing"
	"time"
)

func TestAtomicLeaseWindowLifecycleAndBounds(t *testing.T) {
	ctx := context.Background()
	clock := &fakeClock{now: time.UnixMilli(100_000)}
	q, err := NewQueue(store.NewTaskStore(openTaskTestDB(t)), WithClock(clock), WithIDGenerator(sequenceIDs()))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := q.Submit(ctx, SubmitRequest{Kind: KindPublish, Title: "publish"})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := q.Lease(ctx, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Begin(ctx, item.ID, "worker", lease.LeaseEpoch); err != nil {
		t.Fatal(err)
	}
	e := &Execution{queue: q, Task: item, WorkerID: "worker", Epoch: lease.LeaseEpoch}
	if err := e.BeginAtomicPhase(ctx, 2*time.Minute+time.Nanosecond); err == nil {
		t.Fatal("oversized window accepted")
	}
	if err := e.BeginAtomicPhase(ctx, 0); err == nil {
		t.Fatal("zero window accepted")
	}
	if err := e.BeginAtomicPhase(ctx, 2*time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := e.BeginAtomicPhase(ctx, time.Minute); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("nested begin = %v", err)
	}
	if err := e.Progress(ctx, 80, "atomic phase"); err != nil {
		t.Fatal(err)
	}
	got, err := q.Get(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := clock.Now().Add(2 * time.Minute)
	if got.LeaseExpiresAt == nil || !got.LeaseExpiresAt.Equal(want) {
		t.Fatalf("progress shortened window: expiry=%v want=%v", got.LeaseExpiresAt, want)
	}
	if err := e.EndAtomicPhase(ctx); err != nil {
		t.Fatal(err)
	}
	got, err = q.Get(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LeaseExpiresAt == nil || !got.LeaseExpiresAt.Equal(clock.Now().Add(defaultLeaseTTL)) {
		t.Fatalf("end did not restore ordinary TTL: %v", got.LeaseExpiresAt)
	}
	if err := e.EndAtomicPhase(ctx); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("unmatched end = %v", err)
	}
}

func TestAtomicLeaseWindowChecksClockAfterWriterLockWait(t *testing.T) {
	ctx := context.Background()
	clock := &fakeClock{now: time.UnixMilli(300_000)}
	db := openTaskTestDB(t)
	db.SetMaxOpenConns(2)
	q, err := NewQueue(store.NewTaskStore(db), WithClock(clock), WithIDGenerator(sequenceIDs()))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := q.Submit(ctx, SubmitRequest{Kind: KindPublish, Title: "publish"})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := q.Lease(ctx, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Begin(ctx, item.ID, "worker", lease.LeaseEpoch); err != nil {
		t.Fatal(err)
	}
	e := &Execution{queue: q, Task: item, WorkerID: "worker", Epoch: lease.LeaseEpoch}

	blocker, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback() }()
	if _, err := blocker.ExecContext(ctx, `UPDATE tasks SET message=message WHERE id=?`, item.ID); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- e.BeginAtomicPhase(ctx, time.Minute) }()

	// Wait until the second connection has been checked out and is blocked
	// acquiring SQLite's writer lock. The fake clock, not wall time, controls expiry.
	deadline := time.After(2 * time.Second)
	for db.Stats().InUse < 2 {
		select {
		case err := <-result:
			t.Fatalf("phase returned before writer lock wait: %v", err)
		case <-deadline:
			t.Fatal("phase did not reach writer lock wait")
		default:
			runtime.Gosched()
		}
	}
	clock.Advance(defaultLeaseTTL)
	if err := blocker.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("phase after lease expired while waiting = %v", err)
	}
	current, err := q.Get(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.LeaseExpiresAt == nil || !current.LeaseExpiresAt.Equal(clock.Now()) {
		t.Fatalf("wait revived lease: %v", current.LeaseExpiresAt)
	}
}

func TestAtomicLeaseWindowDoesNotReviveExpiredOrCanceledLease(t *testing.T) {
	ctx := context.Background()
	clock := &fakeClock{now: time.UnixMilli(200_000)}
	q, err := NewQueue(store.NewTaskStore(openTaskTestDB(t)), WithClock(clock), WithIDGenerator(sequenceIDs()))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := q.Submit(ctx, SubmitRequest{Kind: KindPublish, Title: "publish"})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := q.Lease(ctx, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Begin(ctx, item.ID, "worker", lease.LeaseEpoch); err != nil {
		t.Fatal(err)
	}
	e := &Execution{queue: q, Task: item, WorkerID: "worker", Epoch: lease.LeaseEpoch}
	clock.Advance(defaultLeaseTTL)
	if err := e.BeginAtomicPhase(ctx, time.Minute); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("expired begin = %v", err)
	}
	got, err := q.Get(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LeaseExpiresAt == nil || !got.LeaseExpiresAt.Equal(clock.Now()) {
		t.Fatalf("expired lease changed: %v", got.LeaseExpiresAt)
	}

	clock.Advance(-defaultLeaseTTL)
	if err := q.Cancel(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.BeginAtomicPhase(ctx, time.Minute); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("canceled begin = %v", err)
	}
}

func TestAtomicLeaseWindowEndRejectsLostExecution(t *testing.T) {
	for _, scenario := range []string{"owner", "epoch", "expired", "canceled"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			clock := &fakeClock{now: time.UnixMilli(400_000)}
			q, err := NewQueue(store.NewTaskStore(openTaskTestDB(t)), WithClock(clock), WithIDGenerator(sequenceIDs()))
			if err != nil {
				t.Fatal(err)
			}
			item, _, err := q.Submit(ctx, SubmitRequest{Kind: KindPublish, Title: "atomic"})
			if err != nil {
				t.Fatal(err)
			}
			lease, err := q.Lease(ctx, "worker")
			if err != nil {
				t.Fatal(err)
			}
			if err = q.Begin(ctx, item.ID, "worker", lease.LeaseEpoch); err != nil {
				t.Fatal(err)
			}
			e := &Execution{queue: q, Task: item, WorkerID: "worker", Epoch: lease.LeaseEpoch}
			if err = e.BeginAtomicPhase(ctx, 2*time.Minute); err != nil {
				t.Fatal(err)
			}
			before, err := q.Get(ctx, item.ID)
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "owner":
				e.WorkerID = "stale-worker"
			case "epoch":
				e.Epoch++
			case "expired":
				clock.Advance(2 * time.Minute)
			case "canceled":
				if err = q.Cancel(ctx, item.ID); err != nil {
					t.Fatal(err)
				}
			}
			if err = e.EndAtomicPhase(ctx); !errors.Is(err, ErrLeaseLost) {
				t.Fatal(err)
			}
			after, err := q.Get(ctx, item.ID)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "canceled" {
				if after.Status != StatusCanceled || after.LeaseExpiresAt != nil {
					t.Fatal(after)
				}
			} else if after.LeaseExpiresAt == nil || !after.LeaseExpiresAt.Equal(*before.LeaseExpiresAt) {
				t.Fatal("lost execution rewrote lease", after)
			}
		})
	}
}
