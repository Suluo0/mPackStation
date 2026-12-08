package resourcefs_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

type journal struct {
	mu                        sync.Mutex
	operations                map[string]resourcefs.OperationRecord
	failPrepare, failComplete bool
	prepared                  int
}

func newJournal() *journal { return &journal{operations: map[string]resourcefs.OperationRecord{}} }
func (j *journal) Operation(ctx context.Context, scope, id string) (resourcefs.OperationRecord, bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	r, ok := j.operations[scope+"/"+id]
	return r, ok, ctx.Err()
}
func (j *journal) Prepare(ctx context.Context, scope string, op resourcefs.WriteOperation) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	key := scope + "/" + op.ID
	if r, ok := j.operations[key]; ok {
		if r.Operation.Path != op.Path || r.Operation.Before != op.Before || r.Operation.After != op.After {
			return resourcefs.ErrConflict
		}
		return nil
	}
	j.operations[key] = resourcefs.OperationRecord{Operation: op}
	j.prepared++
	if j.failPrepare {
		return errors.New("prepare acknowledgement lost")
	}
	return nil
}
func (j *journal) Complete(ctx context.Context, scope string, op resourcefs.WriteOperation, f resourcefs.File) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if j.failComplete {
		return errors.New("commit failed")
	}
	key := scope + "/" + op.ID
	r, ok := j.operations[key]
	if !ok || r.Operation.After != f.Revision {
		return resourcefs.ErrConflict
	}
	r.Complete = true
	j.operations[key] = r
	return nil
}
func (j *journal) Pending(ctx context.Context, scope string) ([]resourcefs.WriteOperation, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []resourcefs.WriteOperation
	for key, r := range j.operations {
		if strings.HasPrefix(key, scope+"/") && !r.Complete {
			out = append(out, r.Operation)
		}
	}
	return out, ctx.Err()
}
func (j *journal) PublishFile(context.Context, string, resourcefs.File, string, []resourcefs.ParsedResource) error {
	return nil
}
func (j *journal) Query(context.Context, string, resourcefs.Query) (resourcefs.Page, error) {
	return resourcefs.Page{}, resourcefs.ErrNotReady
}

func project(t *testing.T, j *journal) (*resourcefs.Project, *resourcefs.Root, string) {
	t.Helper()
	root, dir := writableRoot(t, 1024)
	p, err := resourcefs.NewProject("example", root, j)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p, root, dir
}

func TestSaveIsJournaledIdempotentAndRejectsStaleRevision(t *testing.T) {
	ctx := context.Background()
	j := newJournal()
	p, root, dir := project(t, j)
	f, err := p.Save(ctx, "first", "one.txt", "", []byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Save(ctx, "first", "one.txt", "", []byte("first")); err != nil {
		t.Fatal(err)
	}
	if j.prepared != 1 {
		t.Fatal("retry created a second operation")
	}
	if _, err = p.Save(ctx, "first", "one.txt", "", []byte("different")); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatal(err)
	}
	if _, err = p.Save(ctx, "second", "one.txt", "", []byte("second")); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatal(err)
	}
	if _, err = p.Save(ctx, "second", "one.txt", f.Revision, []byte("second")); err != nil {
		t.Fatal(err)
	}
	entries, err := root.List(ctx, ".")
	if err != nil || len(entries) != 1 {
		t.Fatalf("internal file leaked: %#v %v", entries, err)
	}
	disk, err := os.ReadDir(dir)
	if err != nil || len(disk) != 1 {
		t.Fatalf("completed recovery copies not removed: %#v %v", disk, err)
	}
}

func TestPreparedBeforeDiskInterruptionRecoversAfterRootReopen(t *testing.T) {
	ctx := context.Background()
	j := newJournal()
	p, root, dir := project(t, j)
	j.failPrepare = true
	if _, err := p.Save(ctx, "first", "one.txt", "", []byte("first")); err == nil {
		t.Fatal("lost ack accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, "one.txt")); !os.IsNotExist(err) {
		t.Fatal("file applied before journal acknowledgement")
	}
	if err := root.Close(); err != nil {
		t.Fatal(err)
	}
	newRoot, err := resourcefs.OpenRoot(dir, resourcefs.Options{Writable: true, MaxFileBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	newProject, err := resourcefs.NewProject("example", newRoot, j)
	if err != nil {
		t.Fatal(err)
	}
	defer newProject.Close()
	j.failPrepare = false
	if err = newProject.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	_, data, err := newRoot.Read(ctx, "one.txt", "")
	if err != nil || string(data) != "first" {
		t.Fatalf("recovery bytes: %q %v", data, err)
	}
}

func TestDiskAppliedBeforeCommitFailureRecoversWithoutOverwriting(t *testing.T) {
	ctx := context.Background()
	j := newJournal()
	p, root, _ := project(t, j)
	j.failComplete = true
	if _, err := p.Save(ctx, "first", "one.txt", "", []byte("first")); err == nil {
		t.Fatal("failed commit accepted")
	}
	_, data, err := root.Read(ctx, "one.txt", "")
	if err != nil || string(data) != "first" {
		t.Fatalf("missing applied data: %q %v", data, err)
	}
	j.failComplete = false
	if err = p.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	_, found, err := j.Operation(ctx, "example", "first")
	if err != nil || !found {
		t.Fatal(err)
	}
	op, _, _ := j.Operation(ctx, "example", "first")
	if !op.Complete {
		t.Fatal("operation not complete")
	}
}

func TestExternalConflictRetainsTargetAndRecoveryCopies(t *testing.T) {
	ctx := context.Background()
	j := newJournal()
	p, root, dir := project(t, j)
	f, err := p.Save(ctx, "first", "one.txt", "", []byte("old"))
	if err != nil {
		t.Fatal(err)
	}
	j.failPrepare = true
	if _, err = p.Save(ctx, "second", "one.txt", f.Revision, []byte("intended")); err == nil {
		t.Fatal("expected lost ack")
	}
	if err = os.WriteFile(filepath.Join(dir, "one.txt"), []byte("external"), 0o644); err != nil {
		t.Fatal(err)
	}
	j.failPrepare = false
	if err = p.Recover(ctx); !errors.Is(err, resourcefs.ErrRecoveryConflict) {
		t.Fatalf("external conflict lost: %v", err)
	}
	_, body, err := root.Read(ctx, "one.txt", "")
	if err != nil || string(body) != "external" {
		t.Fatalf("external content overwritten: %q %v", body, err)
	}
	r, _, _ := j.Operation(ctx, "example", "second")
	for _, name := range []string{r.Operation.Temp, r.Operation.Backup} {
		if _, err = os.Stat(filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			t.Fatalf("recovery copy lost: %s %v", name, err)
		}
	}
}

func TestTamperedStagedBytesAndForgedPathAreRejected(t *testing.T) {
	ctx := context.Background()
	root, dir := writableRoot(t, 1024)
	op, err := root.PrepareWrite(ctx, "one", "one.txt", "", []byte("expected"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, filepath.FromSlash(op.Temp)), []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = root.ApplyWrite(ctx, op); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatal(err)
	}
	op.Temp = "../outside"
	if _, err = root.ApplyWrite(ctx, op); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatal(err)
	}
}

func TestQueryAndSaveRejectClosedProject(t *testing.T) {
	p, _, _ := project(t, newJournal())
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Query(context.Background(), resourcefs.Query{}); !errors.Is(err, resourcefs.ErrClosed) {
		t.Fatal(err)
	}
	if _, err := p.Save(context.Background(), "one", "one.txt", "", []byte("x")); !errors.Is(err, resourcefs.ErrClosed) {
		t.Fatal(err)
	}
}

func TestAppliedUncommittedWriteRetainsIntendedContentAfterExternalEdit(t *testing.T) {
	ctx := context.Background()
	j := newJournal()
	p, _, dir := project(t, j)
	f, err := p.Save(ctx, "first", "one.txt", "", []byte("old"))
	if err != nil {
		t.Fatal(err)
	}
	j.failComplete = true
	if _, err = p.Save(ctx, "second", "one.txt", f.Revision, []byte("intended")); err == nil {
		t.Fatal("expected failed journal completion")
	}
	if err = os.WriteFile(filepath.Join(dir, "one.txt"), []byte("external"), 0o644); err != nil {
		t.Fatal(err)
	}
	j.failComplete = false
	if err = p.Recover(ctx); !errors.Is(err, resourcefs.ErrRecoveryConflict) {
		t.Fatalf("conflict: %v", err)
	}
	op, _, _ := j.Operation(ctx, "example", "second")
	for name, want := range map[string]string{op.Operation.Temp: "intended", op.Operation.Backup: "old", "one.txt": "external"} {
		body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil || string(body) != want {
			t.Fatalf("%s: %q %v; wanted %q", name, body, err, want)
		}
	}
}
