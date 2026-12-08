package task

import (
	"context"
	"errors"
	"testing"
)

func TestSubmitWithEffectCommitsOrRollsBackWithTask(t *testing.T) {
	ctx := context.Background()
	db := openTaskTestDB(t)
	q, err := NewQueue(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE business_effects (task_id TEXT PRIMARY KEY)`); err != nil {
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
	insert := func(ctx context.Context, tx SubmitTransaction, task *Task, reused bool) error {
		_, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO business_effects(task_id) VALUES (?)", task.ID)
		return err
	}
	if _, _, err := q.SubmitWithEffect(ctx, in, func(ctx context.Context, tx SubmitTransaction, task *Task, reused bool) error {
		if err := insert(ctx, tx, task, reused); err != nil {
			return err
		}
		return injected
	}); !errors.Is(err, injected) {
		t.Fatalf("first submission returned %v", err)
	}
	for _, table := range []string{"tasks", "task_events", "task_idem_keys", "business_effects"} {
		count(table, 0)
	}
	first, reused, err := q.SubmitWithEffect(ctx, in, insert)
	if err != nil || reused {
		t.Fatalf("submission = %+v, %t, %v", first, reused, err)
	}
	if _, _, err := q.SubmitWithEffect(ctx, in, func(ctx context.Context, tx SubmitTransaction, task *Task, reused bool) error {
		if !reused || task.ID != first.ID {
			t.Fatalf("expected replay of %s, got %+v", first.ID, task)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM business_effects WHERE task_id=?", task.ID); err != nil {
			return err
		}
		return injected
	}); !errors.Is(err, injected) {
		t.Fatalf("replay returned %v", err)
	}
	for _, table := range []string{"tasks", "task_events", "task_idem_keys", "business_effects"} {
		count(table, 1)
	}
	replay, reused, err := q.SubmitWithEffect(ctx, in, insert)
	if err != nil || !reused || replay.ID != first.ID {
		t.Fatalf("replay = %+v, %t, %v", replay, reused, err)
	}
}
