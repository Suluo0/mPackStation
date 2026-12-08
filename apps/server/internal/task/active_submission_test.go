package task

import (
	"context"
	"mpackstation/internal/store"
	"testing"
)

func TestActiveSubmissionLifecycleAndCanonicalPayload(t *testing.T) {
	q, err := NewQueue(store.NewTaskStore(openTaskTestDB(t)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pack := "pack-a"
	request := SubmitRequest{PackID: &pack, Kind: KindParseModContent, Title: "Parse", Payload: []byte(`{"batch":true,"force":false}`)}
	first, reused, err := q.SubmitActive(ctx, request)
	if err != nil || reused {
		t.Fatalf("initial: %v %v", reused, err)
	}
	request.Payload = []byte(` { "force": false, "batch": true } `)
	checkReuse := func(state string) {
		t.Helper()
		duplicate, reused, err := q.SubmitActive(ctx, request)
		if err != nil || !reused || duplicate.ID != first.ID {
			t.Fatalf("%s duplicate: %v %v %v", state, duplicate, reused, err)
		}
	}
	checkReuse("queued")
	leased, err := q.Lease(ctx, "worker")
	if err != nil {
		t.Fatal(err)
	}
	checkReuse("leased")
	if err := q.Begin(ctx, first.ID, "worker", leased.LeaseEpoch); err != nil {
		t.Fatal(err)
	}
	checkReuse("running")
	if err := q.Pause(ctx, first.ID, "worker", leased.LeaseEpoch); err != nil {
		t.Fatal(err)
	}
	checkReuse("paused")
	if err := q.Cancel(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	second, reused, err := q.SubmitActive(ctx, request)
	if err != nil || reused || second.ID == first.ID {
		t.Fatalf("terminal resubmit: %v %v %v", second, reused, err)
	}
	otherPack := "pack-b"
	request.PackID = &otherPack
	other, reused, err := q.SubmitActive(ctx, request)
	if err != nil || reused || other.ID == second.ID {
		t.Fatalf("pack isolation: %v %v %v", other, reused, err)
	}
	request.PackID = &pack
	request.Payload = []byte(`{"batch":true,"force":true}`)
	forced, reused, err := q.SubmitActive(ctx, request)
	if err != nil || reused || forced.ID == second.ID {
		t.Fatalf("different options: %v %v %v", forced, reused, err)
	}
	request.IdempotencyKey = "permanent"
	permanent, reused, err := q.SubmitActive(ctx, request)
	if err != nil || reused || permanent.ID == forced.ID {
		t.Fatalf("explicit permanent key must be registered separately: %v %v %v", permanent, reused, err)
	}
	if err := q.Cancel(ctx, permanent.ID); err != nil {
		t.Fatal(err)
	}
	repeated, reused, err := q.SubmitActive(ctx, request)
	if err != nil || !reused || repeated.ID != permanent.ID {
		t.Fatalf("permanent key semantics changed: %v %v %v", repeated, reused, err)
	}
}
