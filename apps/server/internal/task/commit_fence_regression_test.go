package task

// Formal regressions for the B-14 commit boundary. They reproduce, inside the
// repository, the three properties the independent review required:
//
//  1. a lease that already expired is not an authorization, even while the row
//     still carries the same owner/epoch (the window between expiry and
//     recovery);
//  2. the fence is re-checked inside the write transaction, so a cancel that
//     lands after an earlier authorization read still stops the commit;
//  3. a business mutation runs in that same transaction and shares its outcome,
//     instead of being a separate write that the fence never saw.

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"
)

// fencedFixture leases and begins one task, returning an execution that owns it.
func fencedFixture(t *testing.T) (*Queue, *Execution, *fakeClock, *sql.DB) {
	t.Helper()
	db := openTaskTestDB(t)
	if _, err := db.Exec(`CREATE TABLE business_writes (id TEXT PRIMARY KEY, note TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	clock := &fakeClock{now: time.UnixMilli(1000)}
	queue, err := NewQueue(db, WithClock(clock), WithIDGenerator(sequenceIDs()), WithLeaseTTL(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(context.Background(), SubmitRequest{Kind: KindBuild, Title: "fence fixture"})
	if err != nil {
		t.Fatal(err)
	}
	leased, err := queue.Lease(context.Background(), "worker-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := queue.Begin(context.Background(), item.ID, "worker-a", leased.LeaseEpoch); err != nil {
		t.Fatal(err)
	}
	return queue, &Execution{queue: queue, Task: leased, WorkerID: "worker-a", Epoch: leased.LeaseEpoch}, clock, db
}

// An expired lease is not an authority. Between expiry and recovery the row is
// still running with the same owner and epoch, so a fence that only looks at
// status and ownership would authorize work the queue has already given up on.
func TestCommitAuthorityRejectsExpiredLease(t *testing.T) {
	_, execution, clock, _ := fencedFixture(t)
	clock.Advance(2 * time.Second)

	auth, err := execution.Authorize(context.Background(),
		Operation{Kind: KindBuild, Key: "op-1"}, StatusRunning, "input-v1")
	if err == nil {
		err = execution.Commit(context.Background(), auth, "input-v1")
	}
	if !errors.Is(err, ErrCommitNotAuthorized) {
		t.Fatalf("expired lease = %v, want ErrCommitNotAuthorized", err)
	}
}

// The fence must be re-read inside the write transaction. This holds the writer
// connection, cancels the task from another connection, then releases it: the
// authorization read succeeded earlier, but the transaction that actually
// writes must observe the cancellation and refuse.
func TestCommitAuthorityRechecksFenceInsideTransaction(t *testing.T) {
	queue, execution, _, db := fencedFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var path string
	if err := db.QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path); err != nil {
		t.Fatal(err)
	}
	reader, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	reader.SetMaxOpenConns(1)
	queue.reader = reader

	auth, err := execution.Authorize(ctx, Operation{Kind: KindBuild, Key: "op-1"}, StatusRunning, "input-v1")
	if err != nil {
		t.Fatal(err)
	}
	held, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Rollback()

	waitBefore := db.Stats().WaitCount
	done := make(chan error, 1)
	go func() { done <- execution.Commit(ctx, auth, "input-v1") }()
	deadline := time.Now().Add(2 * time.Second)
	for db.Stats().WaitCount == waitBefore {
		if time.Now().After(deadline) {
			t.Fatal("commit did not reach the held writer after authorizing")
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := held.ExecContext(ctx, `UPDATE tasks SET status='canceled', lease_owner=NULL, lease_epoch=NULL, lease_expires_at=NULL WHERE id=?`, execution.Task.ID); err != nil {
		t.Fatal(err)
	}
	if err := held.Commit(); err != nil {
		t.Fatal(err)
	}

	var commitErr error
	select {
	case commitErr = <-done:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if !errors.Is(commitErr, ErrCommitNotAuthorized) {
		t.Fatalf("commit after cancellation between authorization and write = %v, want ErrCommitNotAuthorized", commitErr)
	}
	current, err := queue.Get(ctx, execution.Task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != StatusCanceled {
		t.Fatalf("task status = %s, want the cancellation to survive", current.Status)
	}
}

// A business mutation shares the fence's transaction: it runs and commits only
// when the fence holds, and it leaves nothing behind when the fence fails.
func TestCommitEffectSharesTheFenceTransaction(t *testing.T) {
	queue, execution, _, db := fencedFixture(t)
	ctx := context.Background()

	write := func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO business_writes(id, note) VALUES(?, ?)`, "biz-1", "build output")
		return err
	}
	countRows := func() int {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM business_writes`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	auth, err := execution.Authorize(ctx, Operation{Kind: KindBuild, Key: "op-1"}, StatusRunning, "input-v1")
	if err != nil {
		t.Fatal(err)
	}
	if err := execution.CommitEffect(ctx, auth, "input-v1", write); err != nil {
		t.Fatalf("commit with a healthy fence: %v", err)
	}
	if got := countRows(); got != 1 {
		t.Fatalf("business writes after a successful commit = %d, want 1", got)
	}

	// Same operation, this time after the row no longer belongs to the
	// invocation: the business write must not happen at all.
	if err := queue.Cancel(ctx, execution.Task.ID); err != nil {
		t.Fatal(err)
	}
	if err := execution.CommitEffect(ctx, auth, "input-v1", write); !errors.Is(err, ErrCommitNotAuthorized) {
		t.Fatalf("commit after cancellation = %v, want ErrCommitNotAuthorized", err)
	}
	if got := countRows(); got != 1 {
		t.Fatalf("business writes after a rejected commit = %d, want the earlier single write", got)
	}
	events, err := queue.Events(ctx, execution.Task.ID)
	if err != nil {
		t.Fatal(err)
	}
	applied := 0
	for _, event := range events {
		if strings.Contains(event.Message, "business commit applied") {
			applied++
		}
	}
	if applied != 1 {
		t.Fatalf("applied commit events = %d, want exactly the one that was written", applied)
	}
}
