package task

import (
	"context"
	"mpackstation/internal/store"
	"testing"
	"time"
)

func TestRunnerRenewsSilentHandlerAndPreservesUserPause(t *testing.T) {
	q, err := NewQueue(store.NewTaskStore(openTaskTestDB(t)), WithLeaseTTL(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := q.RegisterHandler(KindBuild, HandlerFunc(func(work context.Context, ex *Execution) error {
		select {
		case <-time.After(3 * time.Second):
			return nil
		case <-work.Done():
			return work.Err()
		}
	})); err != nil {
		t.Fatal(err)
	}
	item, _, err := q.Submit(ctx, SubmitRequest{Kind: KindBuild, Title: "silent work"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.RunOnce(ctx, "worker"); err != nil {
		t.Fatal(err)
	}
	current, err := q.Get(ctx, item.ID)
	if err != nil || current.Status != StatusSucceeded || current.RecoverCount != 0 {
		t.Fatalf("silent task expired: %#v %v", current, err)
	}
	// A user pause cancels the running handler but must stay paused, not canceled.
	if err := q.RegisterHandler(KindBuild, HandlerFunc(func(work context.Context, ex *Execution) error {
		if err := q.Pause(ctx, ex.Task.ID, ex.WorkerID, ex.Epoch); err != nil {
			return err
		}
		<-work.Done()
		return work.Err()
	})); err != nil {
		t.Fatal(err)
	}
	paused, _, err := q.Submit(ctx, SubmitRequest{Kind: KindBuild, Title: "pause work"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.RunOnce(ctx, "worker"); err != nil {
		t.Fatal(err)
	}
	current, err = q.Get(ctx, paused.ID)
	if err != nil || current.Status != StatusPaused || current.LeaseOwner != "" {
		t.Fatalf("pause was changed by runner: %#v %v", current, err)
	}
}
