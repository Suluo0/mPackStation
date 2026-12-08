package service

import (
	"context"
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
