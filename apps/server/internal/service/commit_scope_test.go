package service

// Regressions for isolation between task authority and synchronous requests.
import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpackstation/internal/platform"
	"mpackstation/internal/provider"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

type independentGatedPublisher struct {
	provider.Adapter // Other adapter methods are unused by this fixture.
	entered          chan struct{}
	resume           chan struct{}
}

func (p *independentGatedPublisher) Name() provider.Name { return provider.Modrinth }
func (p *independentGatedPublisher) Publish(context.Context, provider.PublishRequest) (provider.PublishResult, error) {
	close(p.entered)
	<-p.resume // Model provider work that has not exited after cancellation.
	return provider.PublishResult{RemoteID: "fixture-remote", Status: "succeeded"}, nil
}

func independentSharedService(t *testing.T) (*sql.DB, *P7Service, PublishInput, PublishInput) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "review.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	box, err := platform.NewSecretBox(filepath.Join(dir, "fixture.key"))
	if err != nil {
		t.Fatal(err)
	}
	repo := store.NewRepositoryWithSecrets(db, box)
	s := &P7Service{repo: repo, now: time.Now}
	var inputs []PublishInput
	for _, suffix := range []string{"a", "b"} {
		packID, versionID := "pack-"+suffix, "ver-"+suffix
		now := time.Now().UnixMilli()
		if err := repo.CreatePack(context.Background(),
			store.PackRecord{ID: packID, Name: packID, MCVersion: "1.20.1", Loader: "fabric", Status: "active", CreatedAt: now, UpdatedAt: now, LastEditedAt: now},
			store.PackVersionRecord{ID: versionID, PackID: packID, Version: "0.1.0", Channel: "draft", Source: "manual", CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		bytes := []byte("independent artifact " + suffix)
		path := filepath.Join(dir, suffix+".mrpack")
		if err := os.WriteFile(path, bytes, 0600); err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(bytes)
		artifactID := "artifact-" + suffix
		if _, err := repo.RegisterArtifact(context.Background(), store.ArtifactRecord{
			ID: artifactID, PackID: packID, PackVersionID: versionID, Path: path, FileName: suffix + ".mrpack",
			SHA256: hex.EncodeToString(digest[:]), SizeBytes: int64(len(bytes)), Status: "ready", Kind: "mrpack", CreatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, PublishInput{PackID: packID, PackVersionID: versionID, Provider: "local", ArtifactID: artifactID, IdempotencyKey: "publish-" + suffix})
	}
	return db, s, inputs[0], inputs[1]
}

func independentStartActualPublish(t *testing.T, db *sql.DB, s *P7Service, in PublishInput) (*task.Queue, *task.Task) {
	t.Helper()
	gate := &independentGatedPublisher{entered: make(chan struct{}), resume: make(chan struct{})}
	s.SetProviderRegistry(provider.NewRegistry(gate))
	exited := make(chan struct{})
	registry := task.NewRegistry()
	if err := registry.Register(task.KindPublish, task.HandlerFunc(func(ctx context.Context, ex *task.Execution) error {
		defer close(exited)
		return s.handlePublishTask(ctx, ex) // Exercise the actual production handler.
	})); err != nil {
		t.Fatal(err)
	}
	queue, err := task.NewQueue(store.NewTaskStore(db), task.WithRegistry(registry))
	if err != nil {
		t.Fatal(err)
	}
	s.SetTaskQueue(queue)
	in.Provider, in.ProjectID, in.VersionID = "modrinth", "fixture-project", "fixture-version"
	item, _, err := s.SubmitPublishTask(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := queue.RunOnce(context.Background(), "worker-a"); done <- err }()
	t.Cleanup(func() {
		close(gate.resume)
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			t.Error("fixture handler failed to exit")
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("fixture runner failed to exit")
		}
	})
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("actual publish handler never entered fixture provider")
	}
	return queue, item
}

func independentAppliedCount(t *testing.T, q *task.Queue, id string) int {
	t.Helper()
	events, err := q.Events(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range events {
		if strings.Contains(e.Message, "business commit applied") {
			n++
		}
	}
	return n
}

func TestIndependentSynchronousPublishControl(t *testing.T) {
	_, s, _, other := independentSharedService(t)
	release, err := s.PublishPack(context.Background(), other)
	if err != nil || release.Status != "succeeded" {
		t.Fatalf("unbound synchronous publication = %#v, %v", release, err)
	}
}

func TestIndependentUnrelatedPublishDoesNotUseOtherTaskAuthority(t *testing.T) {
	db, s, first, other := independentSharedService(t)
	queue, item := independentStartActualPublish(t, db, s, first)
	before := independentAppliedCount(t, queue, item.ID)
	release, err := s.PublishPack(context.Background(), other)
	if err != nil || release.Status != "succeeded" {
		t.Fatalf("independent synchronous publication = %#v, %v", release, err)
	}
	after := independentAppliedCount(t, queue, item.ID)
	if after != before {
		t.Fatalf("pack-b synchronous publication used pack-a task authority: applied events %d -> %d on task %s", before, after, item.ID)
	}
}

func TestIndependentCancelDoesNotRevokeUnrelatedSynchronousPublish(t *testing.T) {
	db, s, first, other := independentSharedService(t)
	queue, item := independentStartActualPublish(t, db, s, first)
	if err := queue.Cancel(context.Background(), item.ID); err != nil {
		t.Fatal(err)
	}
	release, err := s.PublishPack(context.Background(), other)
	if errors.Is(err, task.ErrCommitNotAuthorized) {
		t.Fatalf("unrelated pack-b request inherited canceled pack-a authority: %v", err)
	}
	if err != nil || release.Status != "succeeded" {
		t.Fatalf("independent synchronous publication = %#v, %v", release, err)
	}
}

func TestTaskCommitViewsDoNotMutateSharedServices(t *testing.T) {
	s := &P7Service{}
	a := s.withFencedCommit(nil, nil, "input-a")
	b := s.withFencedCommit(nil, nil, "input-b")
	if s.commitFn != nil || a == s || b == s || a == b || a.commitFn == nil || b.commitFn == nil {
		t.Fatal("executions must have distinct authority views and leave the shared service unbound")
	}
	api := &API{}
	x := api.withFencedCommit(nil, nil, "install-a")
	y := api.withFencedCommit(nil, nil, "install-b")
	if api.commitFn != nil || x == api || y == api || x == y || x.commitFn == nil || y.commitFn == nil {
		t.Fatal("launcher execution views must leave the shared API unbound")
	}
}
