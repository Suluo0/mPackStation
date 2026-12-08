package task

import (
	"context"
	"errors"
	"mpackstation/internal/store"
	"testing"
	"time"
)

func TestCompletedSupervisionRecordDoesNotBlockAdmission(t *testing.T) {
	for _, state := range []supervisionState{supervisionDraining, supervisionQuarantined} {
		t.Run(string(state), func(t *testing.T) {
			q, err := NewQueue(store.NewTaskStore(openTaskTestDB(t)), WithDrainGrace(10*time.Millisecond))
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			record := &supervisedExecution{taskID: "finished", epoch: 1, done: done, state: state}
			q.orphans["finished"] = []*supervisedExecution{record}
			if err = q.awaitPriorWork(context.Background(), "finished"); !errors.Is(err, ErrOrphanWorkActive) {
				t.Fatalf("active work must still block admission: %v", err)
			}
			close(done) // work exited; deliberately do not run diagnostic cleanup
			if err = q.awaitPriorWork(context.Background(), "finished"); err != nil {
				t.Fatalf("completed work refused because cleanup was delayed: %v", err)
			}
		})
	}
}
