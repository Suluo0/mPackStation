package service

// Regression test for B-14 at the production handler level, exercised through
// the B-12 leftover-work path.
//
// Cancelling ends the task's durable turn, not the handler goroutine. The build
// handler performs an irreversible write (export directory and artifacts), so
// when it wakes up after its turn ended it must refuse to commit: the row is no
// longer owned by that invocation. A live context is not an authority.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func TestBuildHandlerRefusesCommitAfterItsTurnEnded(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "build.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	registry := task.NewRegistry()
	queue, err := task.NewQueue(store.NewTaskStore(db), task.WithRegistry(registry))
	if err != nil {
		t.Fatal(err)
	}
	service := NewP7Service(db)
	started := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan error, 1)
	registry.Register(task.KindBuild, task.HandlerFunc(func(ctx context.Context, ex *task.Execution) error {
		close(started)
		<-release // the cancellation lands while the handler holds its input
		err := service.handleBuildTask(ctx, ex)
		finished <- err
		return err
	}))
	payload := []byte(`{"packId":"pack-1","packVersionId":"ver-1","exportDirName":"export-1","files":[]}`)
	item, _, err := queue.Submit(context.Background(), task.SubmitRequest{
		Kind: task.KindBuild, Title: "Build pack", Payload: payload,
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := queue.RunOnce(context.Background(), "worker-a"); done <- err }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("build handler did not start")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		current, err := queue.Get(context.Background(), item.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.Status == task.StatusRunning {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("task never reached running (last %s)", current.Status)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := queue.Cancel(context.Background(), item.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	// The runner's turn ends here; the handler goroutine becomes supervised
	// leftover work and only continues when the fixture releases it.
	if err := <-done; err != nil {
		t.Fatalf("run: %v", err)
	}
	close(release)
	var handlerErr error
	select {
	case handlerErr = <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("leftover build handler did not finish")
	}
	if !errors.Is(handlerErr, task.ErrCommitNotAuthorized) {
		t.Fatalf("build handler after its turn ended = %v, want ErrCommitNotAuthorized", handlerErr)
	}
	current, err := queue.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != task.StatusCanceled {
		t.Fatalf("task status = %s, want the user's cancel to survive", current.Status)
	}
	entries, err := filepath.Glob(filepath.Join(dir, "export-1*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("build produced artifacts after losing its authority: %v", entries)
	}
}
