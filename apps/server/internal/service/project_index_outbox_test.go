package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func TestProjectIndexOutboxRetriesAtomicEnqueueAfterRestart(t *testing.T) {
	f := newProjectIndexFixture(t)
	ctx := context.Background()
	now := time.Now().Add(time.Second)
	f.app.now = func() time.Time { return now }
	f.save(t, "outbox", "", projectTestRecipe)
	_, err := f.db.Exec(`CREATE TRIGGER fail_project_outbox_ack BEFORE UPDATE OF delivered_at ON outbox_events
WHEN NEW.event_type='project.file.changed' BEGIN SELECT RAISE(ABORT,'outbox ack unavailable'); END`)
	if err != nil {
		t.Fatal(err)
	}
	if count, err := f.app.DispatchProjectIndexOutbox(ctx); count != 0 || err == nil {
		t.Fatalf("transaction must fail when acknowledgement fails: %d %v", count, err)
	}
	projectIndexCount(t, f.db, `SELECT count(*) FROM tasks WHERE kind='index'`, 0)
	projectIndexCount(t, f.db, `SELECT count(*) FROM outbox_events WHERE event_type='project.file.changed' AND delivered_at IS NULL AND attempts=1 AND last_error_code='project_index_enqueue_failed'`, 1)
	if _, count, err := f.app.dispatchProjectChanges(ctx, 0, true); count != 0 || err != nil {
		t.Fatalf("recovery attempted to bypass undelivered event: %d %v", count, err)
	}
	if _, err := f.db.Exec(`DROP TRIGGER fail_project_outbox_ack`); err != nil {
		t.Fatal(err)
	}
	if count, err := f.app.DispatchProjectIndexOutbox(ctx); count != 0 || err != nil {
		t.Fatalf("delivery ignored the durable retry deadline: %d %v", count, err)
	}
	reopened := New(f.db)
	now = now.Add(time.Minute)
	reopened.now = f.app.now
	reopenedQueue, err := task.NewQueue(store.NewTaskStore(f.db))
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.RegisterProjectIndexHandler(reopenedQueue); err != nil {
		t.Fatal(err)
	}
	if count, err := reopened.DispatchProjectIndexOutbox(ctx); count != 1 || err != nil {
		t.Fatalf("durable retry: %d %v", count, err)
	}
	if count, err := reopened.DispatchProjectIndexOutbox(ctx); count != 0 || err != nil {
		t.Fatalf("acknowledged event replayed: %d %v", count, err)
	}
	projectIndexCount(t, f.db, `SELECT count(*) FROM tasks WHERE kind='index'`, 1)
	projectIndexCount(t, f.db, `SELECT count(*) FROM outbox_events WHERE event_type='project.file.changed' AND delivered_at IS NOT NULL AND attempts=2 AND last_error_code=''`, 1)
	if _, count, err := reopened.dispatchProjectChanges(ctx, 0, true); count != 1 || err != nil {
		t.Fatalf("acknowledged change is unavailable for parser recovery: %d %v", count, err)
	}
	projectIndexCount(t, f.db, `SELECT count(*) FROM tasks WHERE kind='index'`, 1)
	f.queue = reopenedQueue
	now = time.Now()
	f.run(t, task.StatusSucceeded)
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_parses`, 1)
	projectIndexCount(t, f.db, `SELECT count(*) FROM outbox_events WHERE event_type='project_file_parsed' AND delivered_at IS NULL`, 1)
}

func TestProjectIndexOutboxQuarantinesInvalidPayloadAndRecoversJournal(t *testing.T) {
	f := newProjectIndexFixture(t)
	ctx := t.Context()
	f.save(t, "poisoned-outbox", "", projectTestRecipe)
	mustExec(t, f.db, `UPDATE outbox_events SET payload=json_set(payload,'$.rootId','invalid-root') WHERE event_type='project.file.changed'`)
	if count, err := f.app.DispatchProjectIndexOutbox(ctx); count != 0 || !errors.Is(err, errInvalidProjectIndexEvent) {
		t.Fatalf("invalid event result: %d %v", count, err)
	}
	projectIndexCount(t, f.db, `SELECT count(*) FROM outbox_events WHERE event_type='project.file.changed' AND delivered_at IS NULL AND attempts=1 AND last_error_code='project_index_event_invalid'`, 1)
	if count, err := f.app.DispatchProjectIndexOutbox(ctx); count != 0 || err != nil {
		t.Fatalf("invalid event dispatched twice: %d %v", count, err)
	}
	if _, count, err := f.app.dispatchProjectChanges(ctx, 0, true); count != 1 || err != nil {
		t.Fatalf("valid change starved behind invalid event: %d %v", count, err)
	}
	f.run(t, task.StatusSucceeded)
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_parses`, 1)
}

func TestProjectIndexOutboxRetryCannotOverwriteNewerAttempt(t *testing.T) {
	f := newProjectIndexFixture(t)
	ctx := t.Context()
	f.save(t, "retry-race", "", projectTestRecipe)
	now := time.Now().Add(time.Second).UnixMilli()
	events, err := f.app.repo.PendingProjectIndexOutbox(ctx, now, 1)
	if err != nil || len(events) != 1 {
		t.Fatalf("initial event: %+v %v", events, err)
	}
	event := events[0]
	const retryCode = "project_index_enqueue_failed"
	const recordedDelay = 60_000
	start := make(chan struct{})
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			errs <- f.app.repo.DelayProjectIndexOutbox(ctx, event.ID, event.Attempts, now, now+recordedDelay, retryCode)
		}()
	}
	close(start)
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	projectIndexCount(t, f.db, `SELECT count(*) FROM outbox_events WHERE id=? AND attempts=1 AND next_attempt_at=?`, 1, event.ID, now+recordedDelay)
	if err := f.app.repo.QuarantineProjectIndexOutbox(ctx, event.ID, event.Attempts, now+1); err != nil {
		t.Fatal(err)
	}
	projectIndexCount(t, f.db, `SELECT count(*) FROM outbox_events WHERE id=? AND attempts=1 AND last_error_code=?`, 1, event.ID, retryCode)
}

func TestProjectIndexOutboxAcknowledgesRemovedJournalEntryWithoutQueueing(t *testing.T) {
	f := newProjectIndexFixture(t)
	ctx := t.Context()
	f.save(t, "removed-journal", "", projectTestRecipe)
	mustExec(t, f.db, `DELETE FROM project_file_changes`)
	if count, err := f.app.DispatchProjectIndexOutbox(ctx); count != 1 || err != nil {
		t.Fatalf("retire obsolete event: %d %v", count, err)
	}
	projectIndexCount(t, f.db, `SELECT count(*) FROM outbox_events WHERE event_type='project.file.changed' AND delivered_at IS NOT NULL AND attempts=1`, 1)
	projectIndexCount(t, f.db, `SELECT count(*) FROM tasks WHERE kind='index'`, 0)
}
