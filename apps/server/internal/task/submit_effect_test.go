package task

import (
	"context"
	"database/sql"
	"errors"
	"mpackstation/internal/store"
	"testing"
)

func TestSubmitWithEffectCommitsOrRollsBackWithTask(t *testing.T) {
	ctx := context.Background()
	db := openTaskTestDB(t)
	createEffectActivities(t, db)
	q, err := NewQueue(store.NewTaskStore(db))
	if err != nil {
		t.Fatal(err)
	}
	injected := errors.New("injected business write failure")
	in := SubmitRequest{Kind: KindImport, Title: "Import", Payload: []byte(`{}`), IdempotencyKey: "same-input"}
	count := func(table string, want int) {
		t.Helper()
		var actual int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&actual); err != nil || actual != want {
			t.Fatalf("%s = %d, %v, want %d", table, actual, err, want)
		}
	}
	insert := func(ctx context.Context, tx *store.Repository, task *Task, reused bool) error {
		if reused {
			return nil
		}
		return tx.AddActivity(ctx, store.ActivityRecord{ID: "effect", Kind: "task", Action: "create", Text: task.ID}, nil, "fixture")
	}
	if _, _, err := q.SubmitWithEffect(ctx, in, func(ctx context.Context, tx *store.Repository, task *Task, reused bool) error {
		if err := insert(ctx, tx, task, reused); err != nil {
			return err
		}
		return injected
	}); !errors.Is(err, injected) {
		t.Fatalf("first submission returned %v", err)
	}
	for _, table := range []string{"tasks", "task_events", "task_idem_keys", "activities"} {
		count(table, 0)
	}
	first, reused, err := q.SubmitWithEffect(ctx, in, insert)
	if err != nil || reused {
		t.Fatalf("submission = %+v, %t, %v", first, reused, err)
	}
	if _, _, err := q.SubmitWithEffect(ctx, in, func(ctx context.Context, tx *store.Repository, task *Task, reused bool) error {
		if !reused || task.ID != first.ID {
			t.Fatalf("expected replay of %s, got %+v", first.ID, task)
		}
		if err := tx.AddActivity(ctx, store.ActivityRecord{ID: "replay-effect", Kind: "task", Action: "replay", Text: task.ID}, nil, "fixture"); err != nil {
			return err
		}
		return injected
	}); !errors.Is(err, injected) {
		t.Fatalf("replay returned %v", err)
	}
	for _, table := range []string{"tasks", "task_events", "task_idem_keys", "activities"} {
		count(table, 1)
	}
	replay, reused, err := q.SubmitWithEffect(ctx, in, insert)
	if err != nil || !reused || replay.ID != first.ID {
		t.Fatalf("replay = %+v, %t, %v", replay, reused, err)
	}
}

func createEffectActivities(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec("CREATE TABLE activities (id TEXT PRIMARY KEY,pack_id TEXT,task_id TEXT,kind TEXT NOT NULL,action TEXT NOT NULL,text TEXT NOT NULL,detail TEXT NOT NULL,request_id TEXT NOT NULL,created_at INTEGER NOT NULL)")
	if err != nil {
		t.Fatal(err)
	}
}
