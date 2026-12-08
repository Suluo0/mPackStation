package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"mpackstation/internal/task"
)

type projectRecoveryQueueClock struct{ now time.Time }

func (c projectRecoveryQueueClock) Now() time.Time { return c.now }

func TestRecoveredProjectParseRejectsOldExecutionOfSameWorker(t *testing.T) {
	f, oldSink, file, resources := newProjectParseFixture(t)
	ctx := context.Background()
	q, err := task.NewQueue(f.db, task.WithClock(projectRecoveryQueueClock{time.UnixMilli(10_000)}))
	if err != nil {
		t.Fatal(err)
	}
	if count, err := q.Recover(ctx); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	lease, err := q.Lease(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err = q.Begin(ctx, lease.ID, "owner", lease.LeaseEpoch); err != nil {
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
