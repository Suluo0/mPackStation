package service

// Production-chain regression for B-14 on the publish path.
//
// A publication's durable admission is the release row: it is what makes a
// repeated request return the recorded state instead of calling the provider
// again. If that row can be written by an invocation whose turn already ended,
// then a cancelled publish still books an external effect.
//
// The fixture deliberately authorizes *before* the cancellation and only then
// performs the admission write, so the test proves the fence is re-checked at
// write time rather than merely that an entry check exists.

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func TestPublishAdmissionRefusedAfterAuthorizationThenCancel(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "publish.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := store.NewRepository(db)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	if err := repo.CreatePack(ctx,
		store.PackRecord{ID: "pack-1", Name: "Publish fixture", MCVersion: "1.20.1", Loader: "fabric", Status: "active", CreatedAt: now, UpdatedAt: now, LastEditedAt: now},
		store.PackVersionRecord{ID: "ver-1", PackID: "pack-1", Version: "0.1.0", Channel: "draft", Source: "manual", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RegisterArtifact(ctx, store.ArtifactRecord{
		ID: "artifact-1", PackID: "pack-1", PackVersionID: "ver-1", Path: filepath.Join(dir, "pack.mrpack"),
		FileName: "pack.mrpack", SHA256: strings.Repeat("0", 64), SizeBytes: 1, Status: "ready", Kind: "mrpack", CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	service := NewP7Service(db)
	authorized := make(chan struct{})
	resume := make(chan struct{})
	finished := make(chan error, 1)
	registry := task.NewRegistry()
	if err := registry.Register(task.KindPublish, task.HandlerFunc(func(ctx context.Context, ex *task.Execution) error {
		// The same shape as handlePublishTask: prove the operation is owned,
		// then let the cancellation land, then attempt the admission write.
		version := "publish-input-v1"
		auth, cerr := ex.Authorize(ctx, task.Operation{
			Kind: task.KindPublish, PackID: ex.Task.PackID, Key: "ver-1",
		}, task.StatusRunning, version)
		if cerr != nil {
			finished <- cerr
			return cerr
		}
		close(authorized)
		<-resume
		invocation := service.withFencedCommit(ex, auth, version)
		_, err := invocation.PublishPack(ctx, PublishInput{
			PackID: "pack-1", PackVersionID: "ver-1", Provider: "modrinth",
			ArtifactID: "artifact-1", ProjectID: "project-1", VersionID: "remote-1",
			IdempotencyKey: "publish-idem-1",
		})
		finished <- err
		return err
	})); err != nil {
		t.Fatal(err)
	}
	queue, err := task.NewQueue(store.NewTaskStore(db), task.WithRegistry(registry))
	if err != nil {
		t.Fatal(err)
	}

	payload := []byte(`{"packId":"pack-1","packVersionId":"ver-1","provider":"modrinth","artifactId":"artifact-1","projectId":"project-1","versionId":"remote-1"}`)
	item, _, err := queue.Submit(ctx, task.SubmitRequest{Kind: task.KindPublish, Title: "Publish pack", Payload: payload, MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := queue.RunOnce(ctx, "worker-a"); done <- err }()
	select {
	case <-authorized:
	case <-time.After(5 * time.Second):
		t.Fatal("publish handler was never authorized")
	}
	// The handler already holds a granted authority. The user's cancel lands now,
	// before the admission write.
	if err := queue.Cancel(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	close(resume)

	var handlerErr error
	select {
	case handlerErr = <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("publish handler did not finish")
	}
	if !errors.Is(handlerErr, task.ErrCommitNotAuthorized) {
		t.Fatalf("publish admission after cancel = %v, want ErrCommitNotAuthorized", handlerErr)
	}
	releases, err := repo.ListReleases(ctx, "pack-1", "ver-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(releases) != 0 {
		t.Fatalf("publish admitted %d release(s) after the authority was revoked", len(releases))
	}
	current, err := queue.Get(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != task.StatusCanceled {
		t.Fatalf("task status = %s, want the user's cancel to survive", current.Status)
	}
	<-done
}
