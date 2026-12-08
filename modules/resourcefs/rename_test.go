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

// renameJournal is the durable rename half of a host journal. Like the write
// journal above it, a failed acknowledgement keeps the persisted intent, because
// losing the reply is not evidence that the intent was never stored.
type renameJournal struct {
	mu                      sync.Mutex
	renames                 map[string]resourcefs.RenameRecord
	failPrepare, failCommit bool
	prepared                int
}

func newRenameJournal() *renameJournal {
	return &renameJournal{renames: map[string]resourcefs.RenameRecord{}}
}

func (j *renameJournal) Rename(ctx context.Context, scope, id string) (resourcefs.RenameRecord, bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	r, ok := j.renames[scope+"/"+id]
	return r, ok, ctx.Err()
}

func (j *renameJournal) PrepareRename(ctx context.Context, scope string, op resourcefs.RenameOperation) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	key := scope + "/" + op.ID
	if r, ok := j.renames[key]; ok {
		if r.Operation.From != op.From || r.Operation.To != op.To || r.Operation.Revision != op.Revision || r.Operation.Size != op.Size {
			return resourcefs.ErrConflict
		}
		return nil
	}
	j.renames[key] = resourcefs.RenameRecord{Operation: op}
	j.prepared++
	if j.failPrepare {
		return errors.New("rename prepare acknowledgement lost")
	}
	return nil
}

func (j *renameJournal) CompleteRename(ctx context.Context, scope string, op resourcefs.RenameOperation, f resourcefs.File) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if j.failCommit {
		return errors.New("rename commit failed")
	}
	key := scope + "/" + op.ID
	r, ok := j.renames[key]
	if !ok || r.Operation.To != f.Path || r.Operation.Revision != f.Revision {
		return resourcefs.ErrConflict
	}
	r.Complete = true
	j.renames[key] = r
	return nil
}

func (j *renameJournal) PendingRenames(ctx context.Context, scope string) ([]resourcefs.RenameOperation, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []resourcefs.RenameOperation
	for key, r := range j.renames {
		if strings.HasPrefix(key, scope+"/") && !r.Complete {
			out = append(out, r.Operation)
		}
	}
	return out, ctx.Err()
}

type fullJournal struct {
	*journal
	*renameJournal
}

func newFullJournal() *fullJournal {
	return &fullJournal{journal: newJournal(), renameJournal: newRenameJournal()}
}

func renamingProject(t *testing.T, j *fullJournal) (*resourcefs.Project, string) {
	t.Helper()
	root, dir := writableRoot(t, 1024)
	p, err := resourcefs.NewProject("example", root, j)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p, dir
}

func seed(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	abs := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(dir, name string) bool {
	_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(name)))
	return err == nil
}

func internalNames(t *testing.T, dir string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() != "." && strings.Contains(d.Name(), ".resourcefs-") {
			rel, relErr := filepath.Rel(dir, p)
			if relErr != nil {
				return relErr
			}
			found = append(found, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestRenameMovesTheFileAndKeepsItsContentVersion(t *testing.T) {
	j := newFullJournal()
	p, dir := renamingProject(t, j)
	ctx := context.Background()
	seed(t, dir, "data/keep.json", []byte(`{"a":1}`))
	seed(t, dir, "moved/other.json", []byte("not the moved file"))
	source, err := p.Inspect(ctx, "data/keep.json", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Rename(ctx, "rename-1", "data/keep.json", "moved/keep.json", source.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != "moved/keep.json" || got.Revision != source.Revision || got.Size != source.Size {
		t.Fatalf("renamed file = %+v, want same content version at moved/keep.json", got)
	}
	if exists(dir, "data/keep.json") {
		t.Fatal("the source path still exists after a completed rename")
	}
	body, err := os.ReadFile(filepath.Join(dir, "moved", "keep.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"a":1}` {
		t.Fatalf("moved bytes = %q", body)
	}
	if names := internalNames(t, dir); len(names) != 0 {
		t.Fatalf("a rename must stage no bytes, found %v", names)
	}
	record, found, err := j.renameJournal.Rename(ctx, "example", "rename-1")
	if err != nil || !found || !record.Complete {
		t.Fatalf("rename intent = %+v found=%v err=%v, want a completed record", record, found, err)
	}
	if record.Operation.From != "data/keep.json" || record.Operation.To != "moved/keep.json" || record.Operation.Revision != source.Revision || record.Operation.Size != source.Size {
		t.Fatalf("persisted intent = %+v", record.Operation)
	}
}

func TestRenameIsIdempotentAndRejectsAChangedIntent(t *testing.T) {
	j := newFullJournal()
	p, dir := renamingProject(t, j)
	ctx := context.Background()
	seed(t, dir, "one.json", []byte("same"))
	first, err := p.Rename(ctx, "rename-1", "one.json", "two.json", "")
	if err != nil {
		t.Fatal(err)
	}
	again, err := p.Rename(ctx, "rename-1", "one.json", "two.json", "")
	if err != nil {
		t.Fatalf("replaying a completed rename: %v", err)
	}
	if again.Path != first.Path || again.Revision != first.Revision {
		t.Fatalf("replay = %+v, want %+v", again, first)
	}
	if j.renameJournal.prepared != 1 {
		t.Fatalf("prepared renames = %d, want the original intent reused", j.renameJournal.prepared)
	}
	if _, err = p.Rename(ctx, "rename-1", "one.json", "third.json", ""); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("same id with a different target = %v, want ErrConflict", err)
	}
	if exists(dir, "third.json") {
		t.Fatal("a rejected intent still moved the file")
	}
}

func TestRenameRejectsStaleExpectedRevisionAndMissingSource(t *testing.T) {
	j := newFullJournal()
	p, dir := renamingProject(t, j)
	ctx := context.Background()
	seed(t, dir, "live.json", []byte("current"))
	if _, err := p.Rename(ctx, "r", "live.json", "moved.json", strings.Repeat("0", 64)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("stale expected revision = %v, want ErrConflict", err)
	}
	if _, err := p.Rename(ctx, "r", "absent.json", "moved.json", ""); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing source = %v, want the OS not-exist fact", err)
	}
	if exists(dir, "moved.json") {
		t.Fatal("a rejected rename created a file at the target")
	}
	if j.renameJournal.prepared != 0 {
		t.Fatalf("prepared renames = %d, want no intent for a rejected rename", j.renameJournal.prepared)
	}
}

func TestRenameTargetConflictAndSelfRenameAreRejected(t *testing.T) {
	j := newFullJournal()
	p, dir := renamingProject(t, j)
	ctx := context.Background()
	var err error
	seed(t, dir, "source.json", []byte("source bytes"))
	seed(t, dir, "taken.json", []byte("other bytes"))
	if _, err := p.Rename(ctx, "r", "source.json", "taken.json", ""); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("occupied target = %v, want ErrConflict", err)
	}
	if !exists(dir, "source.json") || !exists(dir, "taken.json") {
		t.Fatal("a target conflict must leave both files where they are")
	}
	if _, err = p.Rename(ctx, "r", "source.json", "source.json", ""); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("renaming a path onto itself = %v, want ErrPath", err)
	}
	if _, err = p.Rename(ctx, "r", "source.json", "../outside.json", ""); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("target outside the root = %v, want ErrPath", err)
	}
	if _, err = p.Rename(ctx, "r", "source.json", "nested/ok.json", ""); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rename into a missing directory = %v, want the OS not-exist fact", err)
	}
	if exists(dir, "nested") {
		t.Fatal("a rename must not create a directory that did not exist")
	}
	if !exists(dir, "source.json") {
		t.Fatal("a rejected rename moved the source anyway")
	}
	if j.renameJournal.prepared != 0 {
		t.Fatalf("prepared renames = %d, want no intent for any rejected rename", j.renameJournal.prepared)
	}
}

// A destination directory that vanished after the intent is durable is the second
// unperformable window. Recovery must refuse and report a conflict, because replaying
// the operating system's error would leave the journal unfinished forever.
func TestRenameRecoveryRefusesADestinationDirectoryThatVanished(t *testing.T) {
	j := newFullJournal()
	root, dir := writableRoot(t, 1024)
	p, err := resourcefs.NewProject("example", root, j)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx := context.Background()
	seed(t, dir, "gone/a.json", []byte("still here"))
	seed(t, dir, "here/x.json", []byte("the directory exists"))
	op, err := root.PrepareRename(ctx, "rename-1", "gone/a.json", "here/a.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = j.renameJournal.PrepareRename(ctx, "example", op); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "here")); err != nil {
		t.Fatal(err)
	}
	if err = p.Recover(ctx); !errors.Is(err, resourcefs.ErrRecoveryConflict) {
		t.Fatalf("recovery without a destination directory = %v, want ErrRecoveryConflict", err)
	}
	if !exists(dir, "gone/a.json") {
		t.Fatal("a refused recovery must keep the source file")
	}
	record, found, err := j.renameJournal.Rename(ctx, "example", "rename-1")
	if err != nil || !found || record.Complete {
		t.Fatalf("refused recovery changed the intent record: %+v found=%v err=%v", record, found, err)
	}
}

// A prepared intent with an untouched source is the first crash window: the host
// reopens, replays the durable intent, and the move completes without a caller.
func TestPreparedRenameBeforeDiskChangeRecoversAfterRootReopen(t *testing.T) {
	j := newFullJournal()
	root, dir := writableRoot(t, 1024)
	p, err := resourcefs.NewProject("example", root, j)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, dir, "window/a.json", []byte("moved content"))
	source, err := p.Inspect(context.Background(), "window/a.json", "")
	if err != nil {
		t.Fatal(err)
	}
	op, err := root.PrepareRename(context.Background(), "rename-1", "window/a.json", "window/b.json", source.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = j.renameJournal.PrepareRename(context.Background(), "example", op); err != nil {
		t.Fatal(err)
	}
	if !exists(dir, "window/a.json") || exists(dir, "window/b.json") {
		t.Fatal("PrepareRename must not touch the disk")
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
	if err = project2.Recover(context.Background()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	if exists(dir, "window/a.json") || !exists(dir, "window/b.json") {
		t.Fatal("recovery did not complete the prepared move")
	}
	record, found, err := j.renameJournal.Rename(context.Background(), "example", "rename-1")
	if err != nil || !found || !record.Complete {
		t.Fatalf("recovered intent = %+v found=%v err=%v", record, found, err)
	}
}

// The disk rename succeeded and the commit acknowledgement was lost: replay must
// recognize the moved file rather than fail, and must not rename anything twice.
func TestDiskRenamedBeforeCommitRecoveryCompletesWithoutSecondMove(t *testing.T) {
	j := newFullJournal()
	p, dir := renamingProject(t, j)
	ctx := context.Background()
	seed(t, dir, "after/a.json", []byte("content after the move"))
	op, err := p.Rename(ctx, "rename-1", "after/a.json", "after/b.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if op.Path != "after/b.json" {
		t.Fatalf("rename landed at %q", op.Path)
	}
	// Simulate the lost acknowledgement by marking the durable intent prepared
	// again, after the physical move already happened.
	rj := j.renameJournal
	rj.mu.Lock()
	for key, record := range rj.renames {
		record.Complete = false
		rj.renames[key] = record
	}
	rj.mu.Unlock()
	if err = p.Recover(ctx); err != nil {
		t.Fatalf("replay of an applied rename: %v", err)
	}
	if exists(dir, "after/a.json") || !exists(dir, "after/b.json") {
		t.Fatal("replay moved or duplicated the file instead of completing the intent")
	}
	body, err := os.ReadFile(filepath.Join(dir, "after", "b.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "content after the move" {
		t.Fatalf("content after replay = %q", body)
	}
}

// An external file appearing at the target after the intent is the case recovery
// must refuse: neither copy may be destroyed.
func TestRenameRecoveryRefusesAnExternallyOccupiedTarget(t *testing.T) {
	j := newFullJournal()
	root, dir := writableRoot(t, 1024)
	p, err := resourcefs.NewProject("example", root, j)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	seed(t, dir, "clash/a.json", []byte("the moved file"))
	source, err := p.Inspect(ctx, "clash/a.json", "")
	if err != nil {
		t.Fatal(err)
	}
	op, err := root.PrepareRename(ctx, "rename-1", "clash/a.json", "clash/b.json", source.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = j.renameJournal.PrepareRename(ctx, "example", op); err != nil {
		t.Fatal(err)
	}
	seed(t, dir, "clash/b.json", []byte("someone else's file"))
	if err = p.Recover(ctx); !errors.Is(err, resourcefs.ErrRecoveryConflict) {
		t.Fatalf("recovery over an occupied target = %v, want ErrRecoveryConflict", err)
	}
	if !exists(dir, "clash/a.json") || !exists(dir, "clash/b.json") {
		t.Fatal("refused recovery must retain both the source and the external target")
	}
	body, err := os.ReadFile(filepath.Join(dir, "clash", "b.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "someone else's file" {
		t.Fatalf("recovery overwrote the external file with %q", body)
	}
	record, found, err := j.renameJournal.Rename(ctx, "example", "rename-1")
	if err != nil || !found || record.Complete {
		t.Fatalf("refused recovery changed the intent record: %+v found=%v err=%v", record, found, err)
	}
}

// A lost prepare acknowledgement must keep the intent: the caller retries and the
// durable record is the one that gets applied.
func TestRenamePrepareAcknowledgementLossKeepsIntent(t *testing.T) {
	j := newFullJournal()
	j.renameJournal.failPrepare = true
	p, dir := renamingProject(t, j)
	ctx := context.Background()
	seed(t, dir, "ack/a.json", []byte("acknowledgement lost"))
	if _, err := p.Rename(ctx, "rename-1", "ack/a.json", "ack/b.json", ""); err == nil {
		t.Fatal("a lost acknowledgement must fail the call")
	}
	if !exists(dir, "ack/a.json") || exists(dir, "ack/b.json") {
		t.Fatal("a lost acknowledgement must not have moved the file")
	}
	record, found, err := j.renameJournal.Rename(ctx, "example", "rename-1")
	if err != nil || !found || record.Complete {
		t.Fatalf("intent after lost acknowledgement = %+v found=%v err=%v, want it retained prepared", record, found, err)
	}
	j.renameJournal.failPrepare = false
	got, err := p.Rename(ctx, "rename-1", "ack/a.json", "ack/b.json", "")
	if err != nil {
		t.Fatalf("retry after lost acknowledgement: %v", err)
	}
	if got.Path != "ack/b.json" {
		t.Fatalf("retry landed at %q", got.Path)
	}
	if exists(dir, "ack/a.json") {
		t.Fatal("retry left the source behind")
	}
}

// A commit failure after the physical move must keep the intent prepared so a
// later recovery can finish it, exactly like a failed write commit.
func TestRenameCommitFailureKeepsTheAppliedMoveRecoverable(t *testing.T) {
	j := newFullJournal()
	p, dir := renamingProject(t, j)
	ctx := context.Background()
	seed(t, dir, "late/a.json", []byte("committed later"))
	j.renameJournal.failCommit = true
	if _, err := p.Rename(ctx, "rename-1", "late/a.json", "late/b.json", ""); err == nil {
		t.Fatal("a failed commit must fail the call")
	}
	if !exists(dir, "late/b.json") || exists(dir, "late/a.json") {
		t.Fatal("the physical move happened before the commit, so the file must already be at the target")
	}
	j.renameJournal.failCommit = false
	if err := p.Recover(ctx); err != nil {
		t.Fatalf("recovery after a failed commit: %v", err)
	}
	record, found, err := j.renameJournal.Rename(ctx, "example", "rename-1")
	if err != nil || !found || !record.Complete {
		t.Fatalf("recovered intent = %+v found=%v err=%v", record, found, err)
	}
}

func TestRenameHonorsReadOnlyRootAndWritePolicy(t *testing.T) {
	dir := t.TempDir()
	seed(t, dir, "in/a.json", []byte("read only"))
	seed(t, dir, "kept/x.txt", []byte("the allowed directory exists"))
	root, err := resourcefs.OpenRoot(dir, resourcefs.Options{MaxFileBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	j := newFullJournal()
	p, err := resourcefs.NewProject("example", root, j)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Rename(context.Background(), "r", "in/a.json", "out/a.json", ""); !errors.Is(err, resourcefs.ErrReadOnly) {
		t.Fatalf("read-only rename = %v, want ErrReadOnly", err)
	}
	_ = p.Close()

	limited, err := resourcefs.OpenRoot(dir, resourcefs.Options{Writable: true, MaxFileBytes: 1024, WriteAllowed: func(name string) bool {
		return !strings.HasPrefix(name, "out/")
	}})
	if err != nil {
		t.Fatal(err)
	}
	project2, err := resourcefs.NewProject("example", limited, j)
	if err != nil {
		t.Fatal(err)
	}
	defer project2.Close()
	if _, err = project2.Rename(context.Background(), "r", "in/a.json", "out/a.json", ""); !errors.Is(err, resourcefs.ErrReadOnly) {
		t.Fatalf("rename into a denied area = %v, want ErrReadOnly", err)
	}
	if _, err = project2.Rename(context.Background(), "r", "in/a.json", "kept/b.json", ""); err != nil {
		t.Fatalf("rename inside an allowed area: %v", err)
	}
}

// A journal without the rename half must say so instead of pretending the move
// was durable: no disk change and no silent in-memory fallback.
func TestRenameWithoutRenameJournalIsUnsupported(t *testing.T) {
	j := newJournal()
	root, dir := writableRoot(t, 1024)
	p, err := resourcefs.NewProject("example", root, j)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	seed(t, dir, "plain.json", []byte("no rename journal"))
	if _, err = p.Rename(context.Background(), "r", "plain.json", "moved.json", ""); !errors.Is(err, resourcefs.ErrUnsupported) {
		t.Fatalf("rename without a rename journal = %v, want ErrUnsupported", err)
	}
	if !exists(dir, "plain.json") || exists(dir, "moved.json") {
		t.Fatal("an unsupported rename must leave the file untouched")
	}
}

func TestClosedProjectAndBadArgumentsRejectRename(t *testing.T) {
	j := newFullJournal()
	p, dir := renamingProject(t, j)
	ctx := context.Background()
	seed(t, dir, "arg.json", []byte("arguments"))
	if _, err := p.Rename(ctx, "", "arg.json", "moved.json", ""); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("empty operation id = %v, want ErrPath", err)
	}
	if _, err := p.Rename(ctx, "r", "arg.json", "moved.json", "not-a-revision"); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("malformed expected revision = %v, want ErrPath", err)
	}
	if _, err := p.Rename(ctx, "r", "arg.json", "sub/../moved.json", ""); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("non-normalized target = %v, want ErrPath", err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Rename(ctx, "r", "arg.json", "moved.json", ""); !errors.Is(err, resourcefs.ErrClosed) {
		t.Fatalf("rename on a closed project = %v, want ErrClosed", err)
	}
}

func TestValidateRenameOperationRejectsForgedIntents(t *testing.T) {
	valid := resourcefs.RenameOperation{ID: "r", From: "a/b.json", To: "c/d.json", Revision: strings.Repeat("ab", 32), Size: 3}
	if err := resourcefs.ValidateRenameOperation(valid); err != nil {
		t.Fatalf("valid operation rejected: %v", err)
	}
	for _, bad := range []struct {
		name string
		op   resourcefs.RenameOperation
	}{
		{"empty id", resourcefs.RenameOperation{ID: "", From: "a", To: "b", Revision: valid.Revision}},
		{"long id", resourcefs.RenameOperation{ID: strings.Repeat("x", 129), From: "a", To: "b", Revision: valid.Revision}},
		{"absolute source", resourcefs.RenameOperation{ID: "r", From: "/a", To: "b", Revision: valid.Revision}},
		{"escaping target", resourcefs.RenameOperation{ID: "r", From: "a", To: "../b", Revision: valid.Revision}},
		{"same path", resourcefs.RenameOperation{ID: "r", From: "a", To: "a", Revision: valid.Revision}},
		{"missing revision", resourcefs.RenameOperation{ID: "r", From: "a", To: "b", Revision: ""}},
		{"uppercase revision", resourcefs.RenameOperation{ID: "r", From: "a", To: "b", Revision: strings.Repeat("AB", 32)}},
		{"negative size", resourcefs.RenameOperation{ID: "r", From: "a", To: "b", Revision: valid.Revision, Size: -1}},
	} {
		if err := resourcefs.ValidateRenameOperation(bad.op); err == nil {
			t.Fatalf("%s was accepted", bad.name)
		}
	}
	if _, err := (&resourcefs.Root{}).ApplyRename(context.Background(), valid); !errors.Is(err, resourcefs.ErrClosed) {
		t.Fatalf("apply on an unopened root = %v, want ErrClosed", err)
	}
}
