package store

import (
	"context"
	"errors"
	"testing"
)

func TestRecoveredProjectParseRejectsOldExecutionOfSameWorker(t *testing.T) {
	f, oldSink, file, resources := newProjectParseFixture(t)
	ctx := context.Background()
	persistence := NewTaskStore(f.db)
	const now int64 = 10_000
	write, err := persistence.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer write.Rollback()
	expired, err := write.Expired(ctx, now)
	if err != nil || len(expired) != 1 {
		t.Fatalf("expired task = %+v, %v", expired, err)
	}
	id := expired[0].ID
	if changed, err := write.RequeueExpired(ctx, id, expired[0].RecoverCount+1, now); err != nil || !changed {
		t.Fatalf("requeue: %v, %v", changed, err)
	}
	if changed, err := write.Claim(ctx, id, "owner", now+30_000, now); err != nil || !changed {
		t.Fatalf("claim: %v, %v", changed, err)
	}
	lease, err := write.Read(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := write.Start(ctx, TaskFence{ID: id, Owner: "owner", Epoch: lease.LeaseEpoch, At: now}); err != nil || !changed {
		t.Fatalf("start: %v, %v", changed, err)
	}
	if err := write.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = oldSink.PublishFile(ctx, "instance", file, "recovery-v1", resources); !errors.Is(err, ErrParseLeaseLost) {
		t.Fatal("old invocation committed project resource definitions after recovery", err)
	}
	tableCount(t, f.db, "project_file_parses", 0)
	tableCount(t, f.db, "parse_runs", 0)
	newSink, err := NewProjectParseStore(f.journal, ProjectParseLease{TaskID: lease.ID, Owner: "owner", Epoch: lease.LeaseEpoch, ConfigRevision: oldSink.lease.ConfigRevision})
	if err != nil {
		t.Fatal(err)
	}
	if err = newSink.PublishFile(ctx, "instance", file, "recovery-v1", resources); err != nil {
		t.Fatal("replacement execution cannot publish", err)
	}
	tableCount(t, f.db, "project_file_parses", 1)
	tableCount(t, f.db, "parse_runs", 1)
}
