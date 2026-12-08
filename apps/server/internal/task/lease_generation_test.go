package task

import (
	"context"
	"errors"
	"mpackstation/internal/store"
	"testing"
	"time"
)

func TestSameWorkerOldExecutionCannotWriteAfterRecoveryOrRetry(t *testing.T) {
	for _, transition := range []string{"expired", "retryable failure", "pause", "manual retry"} {
		t.Run(transition, func(t *testing.T) {
			db := openTaskTestDB(t)
			clock := &fakeClock{now: time.UnixMilli(1000)}
			q, err := NewQueue(store.NewTaskStore(db), WithClock(clock.NowClock()), WithIDGenerator(sequenceIDs()), WithLeaseTTL(30*time.Second))
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			item, _, err := q.Submit(ctx, SubmitRequest{Kind: KindIndex, Title: "file index", MaxAttempts: 3})
			if err != nil {
				t.Fatal(err)
			}
			first, err := q.Lease(ctx, "same-worker")
			if err != nil {
				t.Fatal(err)
			}
			if err = q.Begin(ctx, item.ID, "same-worker", first.LeaseEpoch); err != nil {
				t.Fatal(err)
			}
			switch transition {
			case "expired":
				clock.Advance(31 * time.Second)
				_, err = q.Recover(ctx)
			case "retryable failure":
				err = q.Fail(ctx, item.ID, "same-worker", first.LeaseEpoch, &TaskError{Retryable: true})
				clock.Advance(time.Second)
			case "pause":
				err = q.Pause(ctx, item.ID, "same-worker", first.LeaseEpoch)
				if err == nil {
					err = q.Resume(ctx, item.ID)
				}
			case "manual retry":
				err = q.Cancel(ctx, item.ID)
				if err == nil {
					err = q.Retry(ctx, item.ID)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			second, err := q.Lease(ctx, "same-worker")
			if err != nil {
				t.Fatal(err)
			}
			if err = q.Begin(ctx, item.ID, "same-worker", second.LeaseEpoch); err != nil {
				t.Fatal(err)
			}
			// Test the actual late writes before checking the token itself: a
			// recycled epoch can otherwise look like successful fencing tests.
			if err = q.Progress(ctx, item.ID, "same-worker", first.LeaseEpoch, 99, "stale index"); !errors.Is(err, ErrLeaseLost) {
				t.Errorf("old execution progress accepted after %s: %v", transition, err)
			}
			if err = q.Heartbeat(ctx, item.ID, "same-worker", first.LeaseEpoch); !errors.Is(err, ErrLeaseLost) {
				t.Errorf("old execution heartbeat accepted: %v", err)
			}
			if err = q.Succeed(ctx, item.ID, "same-worker", first.LeaseEpoch, "stale completion"); !errors.Is(err, ErrLeaseLost) {
				t.Errorf("old execution completed replacement: %v", err)
			}
			if second.LeaseEpoch <= first.LeaseEpoch {
				t.Errorf("lease token recycled: %d -> %d", first.LeaseEpoch, second.LeaseEpoch)
			}
			current, err := q.Get(ctx, item.ID)
			if err != nil || current.Status != StatusRunning || current.Progress != 0 {
				t.Errorf("replacement task was changed by stale execution: %#v %v", current, err)
			}
		})
	}
}
