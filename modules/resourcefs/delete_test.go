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

// deleteJournal is the durable delete half of a host journal. It keeps the same
// shape as the write and rename halves: a failed acknowledgement still leaves the
// intent persisted, because losing the reply is not evidence that the intent was
// never stored.
type deleteJournal struct {
	mu                      sync.Mutex
	deletes                 map[string]resourcefs.DeleteRecord
	failPrepare, failCommit bool
	prepared                int
}

func newDeleteJournal() *deleteJournal {
	return &deleteJournal{deletes: map[string]resourcefs.DeleteRecord{}}
}

func (j *deleteJournal) Delete(ctx context.Context, scope, id string) (resourcefs.DeleteRecord, bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	r, ok := j.deletes[scope+"/"+id]
	return r, ok, ctx.Err()
}

func (j *deleteJournal) PrepareDelete(ctx context.Context, scope string, op resourcefs.DeleteOperation) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	key := scope + "/" + op.ID
	if r, ok := j.deletes[key]; ok {
		if r.Operation.Path != op.Path || r.Operation.Revision != op.Revision || r.Operation.Size != op.Size || r.Operation.Recovery != op.Recovery {
			return resourcefs.ErrConflict
		}
		return nil
	}
	j.deletes[key] = resourcefs.DeleteRecord{Operation: op}
	j.prepared++
	if j.failPrepare {
		return errors.New("delete prepare acknowledgement lost")
	}
	return nil
}

func (j *deleteJournal) CompleteDelete(ctx context.Context, scope string, op resourcefs.DeleteOperation, f resourcefs.File) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if j.failCommit {
		return errors.New("delete commit failed")
	}
	key := scope + "/" + op.ID
	r, ok := j.deletes[key]
	if !ok || r.Operation.Path != f.Path || r.Operation.Revision != f.Revision || r.Operation.Size != f.Size {
		return resourcefs.ErrConflict
	}
	r.Complete = true
	j.deletes[key] = r
	return nil
}

func (j *deleteJournal) PendingDeletes(ctx context.Context, scope string) ([]resourcefs.DeleteOperation, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []resourcefs.DeleteOperation
	for key, r := range j.deletes {
		if strings.HasPrefix(key, scope+"/") && !r.Complete {
			out = append(out, r.Operation)
		}
	}
	return out, ctx.Err()
}

// deleteJournal pairs every half a host may have, so a test can prove the module
// asks for the delete contract instead of assuming one exists.
type deletingJournal struct {
	*journal
	*renameJournal
	*deleteJournal
}

func newDeletingJournal() *deletingJournal {
	return &deletingJournal{journal: newJournal(), renameJournal: newRenameJournal(), deleteJournal: newDeleteJournal()}
}

func deletingProject(t *testing.T, j *deletingJournal) (*resourcefs.Project, string) {
	t.Helper()
	root, dir := writableRoot(t, 1024)
	p, err := resourcefs.NewProject("example", root, j)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p, dir
}

// recoveryCopy returns the single staged deletion copy under dir, failing when the
// count is not exactly one: a delete that staged two copies, or none, is a different
// operation than the one the intent names.
func recoveryCopy(t *testing.T, dir string) (string, []byte) {
	t.Helper()
	names := internalNames(t, dir)
	if len(names) != 1 {
		t.Fatalf("recovery copies = %v, want exactly one staged deletion", names)
	}
	if !strings.HasSuffix(names[0], ".deleted") {
		t.Fatalf("recovery copy %q is not a deletion copy", names[0])
	}
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(names[0])))
	if err != nil {
		t.Fatal(err)
	}
	return names[0], data
}

func TestDeleteRemovesThePathAndAcknowledgesOnce(t *testing.T) {
	j := newDeletingJournal()
	p, dir := deletingProject(t, j)
	ctx := context.Background()
	content := []byte(`{"keep":"me"}`)
	seed(t, dir, "data/gone.json", content)
	source, err := p.Inspect(ctx, "data/gone.json", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Delete(ctx, "delete-1", "data/gone.json", source.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != "data/gone.json" || got.Revision != source.Revision || got.Size != source.Size {
		t.Fatalf("deleted file facts = %+v, source = %+v", got, source)
	}
	if exists(dir, "data/gone.json") {
		t.Fatal("the acknowledged delete left the file at its path")
	}
	if _, _, err := p.Read(ctx, "data/gone.json", ""); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read after delete = %v, want os.ErrNotExist", err)
	}
	// The recovery copy exists only while the operation is unfinished: an acknowledged
	// delete is final, and nothing here keeps a second copy of the content.
	if names := internalNames(t, dir); len(names) != 0 {
		t.Fatalf("acknowledged delete left %v", names)
	}
	record, found, err := j.deleteJournal.Delete(ctx, "example", "delete-1")
	if err != nil || !found || !record.Complete {
		t.Fatalf("delete record = %+v found=%v err=%v", record, found, err)
	}
	if j.deleteJournal.prepared != 1 {
		t.Fatalf("prepared deletes = %d, want one intent", j.deleteJournal.prepared)
	}
}

func TestFailedDeleteAcknowledgementKeepsTheRecoveryBytes(t *testing.T) {
	j := newDeletingJournal()
	p, dir := deletingProject(t, j)
	ctx := context.Background()
	content := []byte("the only copy of these bytes")
	seed(t, dir, "keep/source.json", content)
	source, err := p.Inspect(ctx, "keep/source.json", "")
	if err != nil {
		t.Fatal(err)
	}
	j.deleteJournal.failCommit = true
	if _, err := p.Delete(ctx, "delete-1", "keep/source.json", source.Revision); err == nil {
		t.Fatal("a lost commit acknowledgement must not report success")
	}
	if exists(dir, "keep/source.json") {
		t.Fatal("the bytes were removed from the path but the operation is unacknowledged")
	}
	name, staged := recoveryCopy(t, dir)
	if string(staged) != string(content) {
		t.Fatalf("recovery copy %q holds %q, want the deleted content", name, staged)
	}
	record, found, err := j.deleteJournal.Delete(ctx, "example", "delete-1")
	if err != nil || !found || record.Complete {
		t.Fatalf("intent after a lost commit = %+v found=%v err=%v", record, found, err)
	}
	// The same caller request now completes from the staged copy rather than
	// re-reading a path that no longer holds anything.
	j.deleteJournal.failCommit = false
	got, err := p.Delete(ctx, "delete-1", "keep/source.json", source.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != "keep/source.json" || got.Revision != source.Revision {
		t.Fatalf("retry result = %+v", got)
	}
	if names := internalNames(t, dir); len(names) != 0 {
		t.Fatalf("completed delete left %v", names)
	}
}

// The delete contract is optional: a host journal that only records writes must be
// refused, not given a best-effort removal it could never recover.
func TestDeleteWithoutDeleteJournalIsUnsupported(t *testing.T) {
	j := newFullJournal()
	root, dir := writableRoot(t, 1024)
	p, err := resourcefs.NewProject("example", root, j)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx := context.Background()
	seed(t, dir, "only/file.json", []byte("stays put"))
	if _, err := p.Delete(ctx, "delete-1", "only/file.json", ""); !errors.Is(err, resourcefs.ErrUnsupported) {
		t.Fatalf("delete without the delete half = %v, want ErrUnsupported", err)
	}
	if !exists(dir, "only/file.json") {
		t.Fatal("an unsupported delete touched the disk")
	}
}

func TestDeleteRequiresTheObservedRevision(t *testing.T) {
	j := newDeletingJournal()
	p, dir := deletingProject(t, j)
	ctx := context.Background()
	seed(t, dir, "cas/live.json", []byte("current content"))
	if _, err := p.Delete(ctx, "delete-1", "cas/live.json", strings.Repeat("0", 64)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("delete with a stale expectation = %v, want ErrConflict", err)
	}
	if !exists(dir, "cas/live.json") {
		t.Fatal("a refused delete removed the file")
	}
	if j.deleteJournal.prepared != 0 {
		t.Fatalf("prepared deletes = %d, want no intent for a rejected delete", j.deleteJournal.prepared)
	}
}

func TestDeleteOfAbsentFileReportsTheOperatingSystemsFact(t *testing.T) {
	j := newDeletingJournal()
	p, _ := deletingProject(t, j)
	if _, err := p.Delete(context.Background(), "delete-1", "absent/file.json", ""); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("delete of an absent file = %v, want os.ErrNotExist", err)
	}
	if j.deleteJournal.prepared != 0 {
		t.Fatalf("prepared deletes = %d, want none", j.deleteJournal.prepared)
	}
}

// A directory is not a file: this slice removes one journaled regular file, and the
// recursion questions (how many bytes, which order, what happens halfways) are the
// next slice's, so a directory must be refused rather than half-emptied.
func TestDeleteOfADirectoryIsRefused(t *testing.T) {
	j := newDeletingJournal()
	p, dir := deletingProject(t, j)
	ctx := context.Background()
	seed(t, dir, "nest/inner.json", []byte("not the directory itself"))
	if _, err := p.Delete(ctx, "delete-1", "nest", ""); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("delete of a directory = %v, want ErrPath", err)
	}
	if !exists(dir, "nest/inner.json") {
		t.Fatal("a refused directory delete emptied it")
	}
}

func TestDeleteRetryAppliesOnceAndRejectsADifferentPath(t *testing.T) {
	j := newDeletingJournal()
	p, dir := deletingProject(t, j)
	ctx := context.Background()
	seed(t, dir, "twice/a.json", []byte("one removal"))
	source, err := p.Inspect(ctx, "twice/a.json", "")
	if err != nil {
		t.Fatal(err)
	}
	first, err := p.Delete(ctx, "delete-1", "twice/a.json", source.Revision)
	if err != nil {
		t.Fatal(err)
	}
	second, err := p.Delete(ctx, "delete-1", "twice/a.json", source.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if second.Path != first.Path || second.Revision != first.Revision {
		t.Fatalf("retry = %+v, first = %+v", second, first)
	}
	if j.deleteJournal.prepared != 1 {
		t.Fatalf("prepared deletes = %d, want the same id to reuse one intent", j.deleteJournal.prepared)
	}
	seed(t, dir, "twice/b.json", []byte("a different file"))
	if _, err := p.Delete(ctx, "delete-1", "twice/b.json", ""); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("reusing an id for another path = %v, want ErrConflict", err)
	}
	if !exists(dir, "twice/b.json") {
		t.Fatal("a conflicting reuse deleted the second file")
	}
}

// Crash window one: the intent is durable and nothing has been touched. Recovery
// completes it after a reopen, with no caller involved.
func TestPreparedDeleteBeforeDiskChangeCompletesOnReopen(t *testing.T) {
	j := newDeletingJournal()
	root, dir := writableRoot(t, 1024)
	p, err := resourcefs.NewProject("example", root, j)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	content := []byte("content that will be staged")
	seed(t, dir, "window/a.json", content)
	source, err := p.Inspect(ctx, "window/a.json", "")
	if err != nil {
		t.Fatal(err)
	}
	op, err := root.PrepareDelete(ctx, "delete-1", "window/a.json", source.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = j.deleteJournal.PrepareDelete(ctx, "example", op); err != nil {
		t.Fatal(err)
	}
	if !exists(dir, "window/a.json") {
		t.Fatal("PrepareDelete must not touch the disk")
	}
	if names := internalNames(t, dir); len(names) != 0 {
		t.Fatalf("PrepareDelete staged %v before any removal", names)
	}
	_ = p.Close()
	reopened, err := resourcefs.OpenRoot(dir, resourcefs.Options{Writable: true, MaxFileBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	project2, err := resourcefs.NewProject("example", reopened, j)
	if err != nil {
		t.Fatal(err)
	}
	defer project2.Close()
	if err = project2.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}
	if exists(dir, "window/a.json") {
		t.Fatal("recovery did not remove the prepared delete's file")
	}
	record, found, err := j.deleteJournal.Delete(ctx, "example", "delete-1")
	if err != nil || !found || !record.Complete {
		t.Fatalf("recovered intent = %+v found=%v err=%v", record, found, err)
	}
	if names := internalNames(t, dir); len(names) != 0 {
		t.Fatalf("recovered delete left %v", names)
	}
}

// Crash window two: the bytes are staged at the recovery name and the path is empty,
// but the acknowledgement was lost. Replay must recognize the staged copy as the
// completed removal instead of failing on a path that no longer has anything.
func TestDiskDeletedBeforeCommitRecoveryCompletesWithoutSecondRemoval(t *testing.T) {
	j := newDeletingJournal()
	root, dir := writableRoot(t, 1024)
	p, err := resourcefs.NewProject("example", root, j)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	content := []byte("staged and then lost the reply")
	seed(t, dir, "lost/a.json", content)
	source, err := p.Inspect(ctx, "lost/a.json", "")
	if err != nil {
		t.Fatal(err)
	}
	op, err := root.PrepareDelete(ctx, "delete-1", "lost/a.json", source.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = j.deleteJournal.PrepareDelete(ctx, "example", op); err != nil {
		t.Fatal(err)
	}
	if _, err = root.ApplyDelete(ctx, op); err != nil {
		t.Fatal(err)
	}
	if exists(dir, "lost/a.json") {
		t.Fatal("ApplyDelete did not remove the path")
	}
	name, staged := recoveryCopy(t, dir)
	if string(staged) != string(content) {
		t.Fatalf("recovery copy %q holds %q", name, staged)
	}
	_ = p.Close()
	reopened, err := resourcefs.OpenRoot(dir, resourcefs.Options{Writable: true, MaxFileBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	project2, err := resourcefs.NewProject("example", reopened, j)
	if err != nil {
		t.Fatal(err)
	}
	defer project2.Close()
	if err = project2.Recover(ctx); err != nil {
		t.Fatalf("recovery of an applied delete: %v", err)
	}
	record, found, err := j.deleteJournal.Delete(ctx, "example", "delete-1")
	if err != nil || !found || !record.Complete {
		t.Fatalf("intent after recovery = %+v found=%v err=%v", record, found, err)
	}
	if names := internalNames(t, dir); len(names) != 0 {
		t.Fatalf("recovery left %v instead of collecting the staged copy", names)
	}
}

func TestDeleteRecoveryRefusesWhenTheContentIsGoneFromBothPaths(t *testing.T) {
	j := newDeletingJournal()
	root, dir := writableRoot(t, 1024)
	p, err := resourcefs.NewProject("example", root, j)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	seed(t, dir, "vanished/a.json", []byte("this content is gone"))
	source, err := p.Inspect(ctx, "vanished/a.json", "")
	if err != nil {
		t.Fatal(err)
	}
	op, err := root.PrepareDelete(ctx, "delete-1", "vanished/a.json", source.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = j.deleteJournal.PrepareDelete(ctx, "example", op); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(dir, "vanished/a.json")); err != nil {
		t.Fatal(err)
	}
	if err = p.Recover(ctx); !errors.Is(err, resourcefs.ErrRecoveryConflict) {
		t.Fatalf("recovery with both paths empty = %v, want ErrRecoveryConflict", err)
	}
	record, found, err := j.deleteJournal.Delete(ctx, "example", "delete-1")
	if err != nil || !found || record.Complete {
		t.Fatalf("a refused recovery altered the intent: %+v found=%v err=%v", record, found, err)
	}
	_ = p.Close()
}

func TestDeleteRecoveryRefusesWhenBothPathsAreOccupied(t *testing.T) {
	j := newDeletingJournal()
	root, dir := writableRoot(t, 1024)
	p, err := resourcefs.NewProject("example", root, j)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	seed(t, dir, "clash/a.json", []byte("the journaled content"))
	source, err := p.Inspect(ctx, "clash/a.json", "")
	if err != nil {
		t.Fatal(err)
	}
	op, err := root.PrepareDelete(ctx, "delete-1", "clash/a.json", source.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = j.deleteJournal.PrepareDelete(ctx, "example", op); err != nil {
		t.Fatal(err)
	}
	if _, err = root.ApplyDelete(ctx, op); err != nil {
		t.Fatal(err)
	}
	// An external process wrote something at the path again while the staged copy of
	// the removal is still there: choosing either one would destroy content the intent
	// never named, so recovery keeps both and reports the conflict.
	seed(t, dir, "clash/a.json", []byte("content restored from elsewhere"))
	if err = p.Recover(ctx); !errors.Is(err, resourcefs.ErrRecoveryConflict) {
		t.Fatalf("recovery with both paths occupied = %v, want ErrRecoveryConflict", err)
	}
	if !exists(dir, "clash/a.json") {
		t.Fatal("a refused recovery removed the restored file")
	}
	name, staged := recoveryCopy(t, dir)
	if string(staged) != "the journaled content" {
		t.Fatalf("a refused recovery touched %q", name)
	}
	_ = p.Close()
}

func TestValidateDeleteOperationRejectsForgedIntents(t *testing.T) {
	valid := resourcefs.DeleteOperation{ID: "d", Path: "a/b.json", Revision: strings.Repeat("ab", 32), Size: 3, Recovery: "a/.b.json.resourcefs-" + strings.Repeat("cd", 16) + ".deleted"}
	if err := resourcefs.ValidateDeleteOperation(valid); err != nil {
		t.Fatalf("valid delete intent rejected: %v", err)
	}
	cases := []struct {
		name string
		op   resourcefs.DeleteOperation
	}{
		{"empty id", resourcefs.DeleteOperation{ID: "", Path: "a", Revision: valid.Revision, Size: 1, Recovery: ".a.resourcefs-" + strings.Repeat("cd", 16) + ".deleted"}},
		{"long id", resourcefs.DeleteOperation{ID: strings.Repeat("x", 129), Path: "a", Revision: valid.Revision, Size: 1, Recovery: ".a.resourcefs-" + strings.Repeat("cd", 16) + ".deleted"}},
		{"absolute path", resourcefs.DeleteOperation{ID: "d", Path: "/a", Revision: valid.Revision, Size: 1, Recovery: ".a.resourcefs-" + strings.Repeat("cd", 16) + ".deleted"}},
		{"escaping path", resourcefs.DeleteOperation{ID: "d", Path: "../a", Revision: valid.Revision, Size: 1, Recovery: ".a.resourcefs-" + strings.Repeat("cd", 16) + ".deleted"}},
		{"missing revision", resourcefs.DeleteOperation{ID: "d", Path: "a", Revision: "", Size: 1, Recovery: ".a.resourcefs-" + strings.Repeat("cd", 16) + ".deleted"}},
		{"uppercase revision", resourcefs.DeleteOperation{ID: "d", Path: "a", Revision: strings.Repeat("AB", 32), Size: 1, Recovery: ".a.resourcefs-" + strings.Repeat("cd", 16) + ".deleted"}},
		{"negative size", resourcefs.DeleteOperation{ID: "d", Path: "a", Revision: valid.Revision, Size: -1, Recovery: ".a.resourcefs-" + strings.Repeat("cd", 16) + ".deleted"}},
		{"empty recovery", resourcefs.DeleteOperation{ID: "d", Path: "a", Revision: valid.Revision, Size: 1, Recovery: ""}},
		{"recovery outside the directory", resourcefs.DeleteOperation{ID: "d", Path: "a/b.json", Revision: valid.Revision, Size: 1, Recovery: "a/.b.json.resourcefs-" + strings.Repeat("cd", 16) + ".bak"}},
		{"recovery in another directory", resourcefs.DeleteOperation{ID: "d", Path: "a/b.json", Revision: valid.Revision, Size: 1, Recovery: "other/.b.json.resourcefs-" + strings.Repeat("cd", 16) + ".deleted"}},
		{"recovery naming another file", resourcefs.DeleteOperation{ID: "d", Path: "a/b.json", Revision: valid.Revision, Size: 1, Recovery: ".c.json.resourcefs-" + strings.Repeat("cd", 16) + ".deleted"}},
		{"recovery token not hexadecimal", resourcefs.DeleteOperation{ID: "d", Path: "a/b.json", Revision: valid.Revision, Size: 1, Recovery: ".b.json.resourcefs-" + strings.Repeat("zz", 16) + ".deleted"}},
		{"recovery token wrong length", resourcefs.DeleteOperation{ID: "d", Path: "a/b.json", Revision: valid.Revision, Size: 1, Recovery: ".b.json.resourcefs-" + strings.Repeat("cd", 15) + ".deleted"}},
		{"recovery is the path itself", resourcefs.DeleteOperation{ID: "d", Path: "a/b.json", Revision: valid.Revision, Size: 1, Recovery: "a/b.json"}},
	}
	for _, c := range cases {
		if err := resourcefs.ValidateDeleteOperation(c.op); !errors.Is(err, resourcefs.ErrPath) {
			t.Errorf("%s: ValidateDeleteOperation = %v, want ErrPath", c.name, err)
		}
	}
}

func TestDeleteInReadOnlyRootIsRefusedBeforeAnyIntent(t *testing.T) {
	dir := t.TempDir()
	root, err := resourcefs.OpenRoot(dir, resourcefs.Options{Writable: false, MaxFileBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	j := newDeletingJournal()
	p, err := resourcefs.NewProject("example", root, j)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	seed(t, dir, "ro/a.json", []byte("read only"))
	if _, err := p.Delete(context.Background(), "delete-1", "ro/a.json", ""); !errors.Is(err, resourcefs.ErrReadOnly) {
		t.Fatalf("delete in a read-only root = %v, want ErrReadOnly", err)
	}
	if j.deleteJournal.prepared != 0 {
		t.Fatalf("prepared deletes = %d, want the refusal to happen before any intent", j.deleteJournal.prepared)
	}
	if !exists(dir, "ro/a.json") {
		t.Fatal("a read-only refusal removed a file")
	}
}

func TestDeleteRejectsClosedProjectsAndMalformedArguments(t *testing.T) {
	j := newDeletingJournal()
	p, dir := deletingProject(t, j)
	ctx := context.Background()
	seed(t, dir, "arg/a.json", []byte("arguments matter"))
	if _, err := p.Delete(ctx, "", "arg/a.json", ""); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("empty id = %v, want ErrPath", err)
	}
	if _, err := p.Delete(ctx, "d", "arg/a.json", "not-a-revision"); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("malformed revision = %v, want ErrPath", err)
	}
	if _, err := p.Delete(ctx, "d", "../arg/a.json", ""); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("escaping path = %v, want ErrPath", err)
	}
	_ = p.Close()
	if _, err := p.Delete(ctx, "d", "arg/a.json", ""); !errors.Is(err, resourcefs.ErrClosed) {
		t.Fatalf("delete on a closed project = %v, want ErrClosed", err)
	}
	if !exists(dir, "arg/a.json") {
		t.Fatal("a rejected delete touched the file")
	}
}

// An intent whose prepare acknowledgement was lost is still an intent: the caller must
// be able to finish the removal it asked for, and a forged staged name in the persisted
// intent must never become a path the module is willing to delete.
func TestDeletePrepareAcknowledgementLossStillRecovers(t *testing.T) {
	j := newDeletingJournal()
	p, dir := deletingProject(t, j)
	ctx := context.Background()
	seed(t, dir, "ack/a.json", []byte("removal survives a lost reply"))
	source, err := p.Inspect(ctx, "ack/a.json", "")
	if err != nil {
		t.Fatal(err)
	}
	j.deleteJournal.failPrepare = true
	if _, err := p.Delete(ctx, "delete-1", "ack/a.json", source.Revision); err == nil {
		t.Fatal("a lost prepare acknowledgement must not report success")
	}
	if !exists(dir, "ack/a.json") {
		t.Fatal("a lost acknowledgement must not have removed the file either")
	}
	record, found, err := j.deleteJournal.Delete(ctx, "example", "delete-1")
	if err != nil || !found || record.Complete {
		t.Fatalf("intent after a lost prepare = %+v found=%v err=%v", record, found, err)
	}
	j.deleteJournal.failPrepare = false
	got, err := p.Delete(ctx, "delete-1", "ack/a.json", source.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != source.Revision || exists(dir, "ack/a.json") {
		t.Fatalf("retry after lost prepare = %+v, file still present=%v", got, exists(dir, "ack/a.json"))
	}
}
