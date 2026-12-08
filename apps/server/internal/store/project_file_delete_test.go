package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// deleteEntryRow reads the single durable location record a removal is supposed to
// retire. A deletion that leaves the entry behind would keep contributing to the
// published generation while the file is gone from disk.
type deleteEntryFacts struct {
	path, fileID, sourceID, revision string
	mode, modifiedAt                 int64
}

func deleteEntryRow(t *testing.T, db *sql.DB) (deleteEntryFacts, bool) {
	t.Helper()
	var f deleteEntryFacts
	err := db.QueryRow(`SELECT e.path,e.file_id,e.source_id,o.sha256,e.mode,e.modified_at FROM project_file_entries e JOIN file_objects o ON o.id=e.file_id`).Scan(&f.path, &f.fileID, &f.sourceID, &f.revision, &f.mode, &f.modifiedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return deleteEntryFacts{}, false
	}
	if err != nil {
		t.Fatalf("read project file entry: %v", err)
	}
	return f, true
}

// stagedFiles lists the internal copies this package keeps outside the file list. They
// are invisible to the project by design, so a test is the only place that counts them.
func stagedFiles(t *testing.T, directory string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(directory, func(name string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.Contains(d.Name(), ".resourcefs-") {
			found = append(found, name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// assertNoStagedFiles checks that no recovery copy survives a completed removal. An
// undeleted copy would be content nobody can reach through the project anymore.
func assertNoStagedFiles(t *testing.T, directory string) {
	t.Helper()
	if found := stagedFiles(t, directory); len(found) != 0 {
		t.Fatalf("recovery copies left behind: %v", found)
	}
}

func deleteRecoveryName(path, token string) string {
	return filepath.ToSlash(filepath.Join(filepath.Dir(filepath.ToSlash(path)), "."+filepath.Base(filepath.ToSlash(path))+".resourcefs-"+token+".deleted"))
}

// seedLegacyProjectFile writes the rows a pre-upgrade binary left behind for one saved
// project file, plus the file itself. An upgrade test cannot use this binary's own journal
// to create that state: every intent admission now counts unfinished work across all three
// intent tables, so a database that has not been migrated yet cannot serve a save at all.
func seedLegacyProjectFile(t *testing.T, db *sql.DB, directory, packID, rootID, name, content string) resourcefs.File {
	t.Helper()
	ctx := context.Background()
	revision := projectFingerprint(content)
	size := int64(len(content))
	at := int64(111)
	fileID := NewScopedID("file", revision, "")
	sourceID := NewScopedID("project-source", packID, rootID+"\x00"+name)
	descriptor, err := json.Marshal(map[string]any{"assembly_asset": true, "required": true, "project_root_id": rootID})
	if err != nil {
		t.Fatal(err)
	}
	intent, err := json.Marshal(resourcefs.WriteOperation{ID: "seeded-save", Path: name, After: revision, Temp: "." + filepath.Base(filepath.ToSlash(name)) + ".resourcefs-" + strings.Repeat("0f", 16) + ".tmp", Size: size, Mode: 0o644})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []struct {
		query string
		Args  []any
	}{
		{`INSERT INTO file_objects(id,sha256,size_bytes,created_at) VALUES(?,?,?,?)`, []any{fileID, revision, size, at}},
		{`INSERT INTO pack_content_sources(pack_id,id,kind,display_name,descriptor,created_at) VALUES(?,?,'document',?,?,?)`, []any{packID, sourceID, filepath.Base(name), string(descriptor), at}},
		{`INSERT INTO source_inputs(pack_id,source_id,input_no,file_id,role,logical_path,provenance) VALUES(?,?,0,?,'primary',?,'{"verified":true}')`, []any{packID, sourceID, fileID, name}},
		{`INSERT INTO project_file_operations(pack_id,root_id,id,path,path_key,intent,status,created_at,completed_at) VALUES(?,?,?,?,?,?,'complete',?,?)`, []any{packID, rootID, "seeded-save", name, strings.ToLower(name), string(intent), at, at}},
		{`INSERT INTO project_file_changes(pack_id,root_id,operation_id,path,before_sha256,file_id,created_at) VALUES(?,?,?,?,?,?,?)`, []any{packID, rootID, "seeded-save", name, "", fileID, at}},
		{`INSERT INTO project_file_entries(pack_id,root_id,path,path_key,file_id,source_id,mode,modified_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`, []any{packID, rootID, name, strings.ToLower(name), fileID, sourceID, 0o644, at, at}},
	} {
		if _, err = db.ExecContext(ctx, statement.query, statement.Args...); err != nil {
			t.Fatalf("seed %s: %v", statement.query, err)
		}
	}
	if err = os.MkdirAll(filepath.Dir(filepath.Join(directory, filepath.FromSlash(name))), 0o755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(directory, filepath.FromSlash(name)), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return resourcefs.File{Path: name, Revision: revision, Size: size, Mode: 0o644, ModifiedAt: time.UnixMilli(at)}
}

func TestProjectFileDeleteRemovesEntryRetiresPendingWorkAndKeepsContent(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	_, p := f.files(t)
	ctx := context.Background()
	body := []byte(`{"type":"minecraft:crafting_shapeless"}`)
	makeProjectDirectory(t, f.directory, "data")
	saved, err := p.Save(ctx, "initial", "data/a.json", "", body)
	if err != nil {
		t.Fatal(err)
	}
	if entry, known := deleteEntryRow(t, f.db); !known || entry.revision != saved.Revision {
		t.Fatalf("save recorded %+v known=%v", entry, known)
	}
	revision, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	removed, err := p.Delete(ctx, "del-1", "data/a.json", saved.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if removed.Path != "data/a.json" || removed.Revision != saved.Revision || removed.Size != saved.Size {
		t.Fatalf("removal report = %+v", removed)
	}
	if _, known := deleteEntryRow(t, f.db); known {
		t.Fatal("the deleted file still has a location record")
	}
	// The bytes stay where they are: content versions are shared and never deleted by a
	// removal, so re-adding the same file reuses the existing object.
	tableCount(t, f.db, "file_objects", 1)
	// The source and its primary input survive as the rebindable record of what the path
	// was. Generation admits a resource only through a live entry row, so retiring the
	// entry is what removes the deleted file's contribution.
	tableCount(t, f.db, "pack_content_sources", 1)
	tableCount(t, f.db, "source_inputs", 1)
	// Queued indexing work for a file that no longer exists must not be dispatched.
	queued, err := f.repo.ListUnparsedProjectChanges(ctx, 0, 60)
	if err != nil || len(queued) != 0 {
		t.Fatalf("deleted file still queued for indexing %+v: %v", queued, err)
	}
	changes, err := f.repo.ListProjectFileChanges(ctx, "journal-pack", 0, 60)
	if err != nil || len(changes) != 1 || changes[0].Status != "superseded" {
		t.Fatalf("change history after deletion %+v: %v", changes, err)
	}
	// A removal is not a new content version, so it appends no change row: the durable
	// record of it is the delete intent itself.
	tableCount(t, f.db, "project_file_changes", 1)
	tableCount(t, f.db, "project_file_deletes", 1)
	record, found, err := f.journal.Delete(ctx, "instance", "del-1")
	if err != nil || !found || !record.Complete || record.Operation.Path != "data/a.json" {
		t.Fatalf("delete record = %+v/%v: %v", record, found, err)
	}
	var events int
	if err = f.db.QueryRow(`SELECT count(*) FROM outbox_events WHERE pack_id='journal-pack' AND event_type='project.file.deleted'`).Scan(&events); err != nil || events != 1 {
		t.Fatalf("deleted events = %d: %v", events, err)
	}
	next, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil || next != revision+1 {
		t.Fatalf("config revision = %d want %d: %v", next, revision+1, err)
	}
	if _, err = os.Stat(filepath.Join(f.directory, "data", "a.json")); !os.IsNotExist(err) {
		t.Fatalf("deleted file still on disk: %v", err)
	}
	assertNoStagedFiles(t, f.directory)
	if err = CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}

// The commit failed after the file had already been relocated to its recovery name: the
// transaction must leave the entry untouched, the intent must stay prepared, and the
// staged bytes must survive until recovery acknowledges them exactly once.
func TestProjectFileDeleteFailedCommitStagesBytesAndRecoversOnce(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	_, p := f.files(t)
	ctx := context.Background()
	saved, err := p.Save(ctx, "initial", "a.json", "", []byte("delete me"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`CREATE TRIGGER reject_delete_event BEFORE INSERT ON outbox_events WHEN NEW.event_type='project.file.deleted' BEGIN SELECT RAISE(ABORT,'injected completion failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Delete(ctx, "del-1", "a.json", saved.Revision); err == nil {
		t.Fatal("completion failure was hidden")
	}
	tableCount(t, f.db, "project_file_entries", 1)
	tableCount(t, f.db, "project_file_deletes", 1)
	tableCount(t, f.db, "outbox_events", 1)
	record, found, err := f.journal.Delete(ctx, "instance", "del-1")
	if err != nil || !found || record.Complete {
		t.Fatalf("failed completion lost the intent: %+v/%v: %v", record, found, err)
	}
	// The bytes are already off the visible path; the database has not retired anything.
	if _, err = os.Stat(filepath.Join(f.directory, "a.json")); !os.IsNotExist(err) {
		t.Fatalf("a rolled-back deletion left the file in place: %v", err)
	}
	staged := stagedFiles(t, f.directory)
	if len(staged) != 1 {
		t.Fatalf("recovery copy not retained alone: %v", staged)
	}
	if content, readErr := os.ReadFile(staged[0]); readErr != nil || string(content) != "delete me" {
		t.Fatalf("recovery copy holds the wrong bytes: %q %v", content, readErr)
	}
	if err = p.Close(); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	if _, err = f.db.Exec(`DROP TRIGGER reject_delete_event`); err != nil {
		t.Fatal(err)
	}
	_, p = f.files(t)
	if err = p.Recover(ctx); err != nil {
		t.Fatalf("recovery: %v", err)
	}
	if err = p.Recover(ctx); err != nil {
		t.Fatalf("second recovery: %v", err)
	}
	tableCount(t, f.db, "project_file_deletes", 1)
	tableCount(t, f.db, "project_file_entries", 0)
	tableCount(t, f.db, "outbox_events", 2)
	assertNoStagedFiles(t, f.directory)
	record, found, err = f.journal.Delete(ctx, "instance", "del-1")
	if err != nil || !found || !record.Complete {
		t.Fatalf("recovered intent = %+v/%v: %v", record, found, err)
	}
}

// An intent written before the disk change is the durable window recovery exists for.
func TestProjectFileDeletePreparedIntentReplaysWithoutCaller(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	saved, err := p.Save(ctx, "initial", "a.json", "", []byte("queued"))
	if err != nil {
		t.Fatal(err)
	}
	op, err := root.PrepareDelete(ctx, "del-1", "a.json", saved.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", op); err != nil {
		t.Fatal(err)
	}
	if entry, known := deleteEntryRow(t, f.db); !known || entry.path != "a.json" {
		t.Fatalf("prepared intent already retired the record: %+v", entry)
	}
	if _, err = os.Stat(filepath.Join(f.directory, "a.json")); err != nil {
		t.Fatalf("the intent moved the file before it was applied: %v", err)
	}
	// Replay is idempotent both as a repeated Prepare and as a repeated Recover.
	if err = f.journal.PrepareDelete(ctx, "instance", op); err != nil {
		t.Fatalf("semantic retry rejected: %v", err)
	}
	forged := op
	forged.ID = "del-2"
	forged.Recovery = deleteRecoveryName(op.Path, strings.Repeat("01", 16))
	if err = f.journal.PrepareDelete(ctx, "instance", forged); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("second unfinished removal of the same path admitted: %v", err)
	}
	ops, err := f.journal.PendingDeletes(ctx, "instance")
	if err != nil || len(ops) != 1 || ops[0].ID != "del-1" {
		t.Fatalf("pending removals = %+v: %v", ops, err)
	}
	if err = p.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if err = p.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "project_file_deletes", 1)
	tableCount(t, f.db, "project_file_entries", 0)
	if _, err = os.Stat(filepath.Join(f.directory, "a.json")); !os.IsNotExist(err) {
		t.Fatalf("replayed removal left the file: %v", err)
	}
	assertNoStagedFiles(t, f.directory)
	ops, err = f.journal.PendingDeletes(ctx, "instance")
	if err != nil || len(ops) != 0 {
		t.Fatalf("replayed intent still pending %+v: %v", ops, err)
	}
}

func TestProjectFileDeleteRejectsConflictsAliasesAndUnfitIntents(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	first, err := p.Save(ctx, "first", "a.json", "", []byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	mk := func(id, name, revision string, size int64) resourcefs.DeleteOperation {
		return resourcefs.DeleteOperation{ID: id, Path: name, Revision: revision, Size: size, Recovery: deleteRecoveryName(name, strings.Repeat("0a", 16))}
	}
	if err = f.journal.PrepareDelete(ctx, "instance", mk("stale", "a.json", projectFingerprint("never existed"), 5)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", mk("absent", "missing.json", first.Revision, 5)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("unjournaled path accepted: %v", err)
	}
	// The entry is the only authority for one spelling per path, so an intent naming a
	// differently cased path is a conflict rather than a second entry.
	if err = f.journal.PrepareDelete(ctx, "instance", mk("alias", "A.JSON", first.Revision, 5)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("case alias accepted: %v", err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", mk("badsize", "a.json", first.Revision, 99)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("wrong size accepted: %v", err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", mk("badpath", "../outside.json", first.Revision, 5)); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("escaping path accepted: %v", err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", resourcefs.DeleteOperation{ID: "elsewhere", Path: "a.json", Revision: first.Revision, Size: 5, Recovery: "other/.a.json.resourcefs-" + strings.Repeat("0a", 16) + ".deleted"}); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("recovery copy outside the directory accepted: %v", err)
	}
	if err = f.journal.PrepareDelete(ctx, "other", mk("scope", "a.json", first.Revision, 5)); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("foreign scope accepted: %v", err)
	}
	if _, _, err = f.journal.Delete(ctx, "other", "first"); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("read leaked across scope: %v", err)
	}
	if err = f.journal.CompleteDelete(ctx, "instance", mk("unprepared", "a.json", first.Revision, 5), resourcefs.File{Path: "a.json", Revision: first.Revision, Size: 5}); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("completion of an unjournaled removal accepted: %v", err)
	}
	tableCount(t, f.db, "project_file_deletes", 0)
	// An unfinished write or move owns the path, so a removal cannot be prepared over it.
	staged, err := root.PrepareWrite(ctx, "pending-write", "a.json", first.Revision, []byte("staged"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.Prepare(ctx, "instance", staged); err != nil {
		t.Fatal(err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", mk("while-staged", "a.json", first.Revision, 5)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("removal of a staged file admitted: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = f.journal.PendingDeletes(canceled, "instance"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel = %v", err)
	}
}

func TestProjectFileDeleteReadOnlyRootRefusesIntent(t *testing.T) {
	f := newProjectJournalFixture(t, false)
	ctx := context.Background()
	op := resourcefs.DeleteOperation{ID: "read-only", Path: "a.json", Revision: projectFingerprint("x"), Size: 1, Recovery: deleteRecoveryName("a.json", strings.Repeat("0b", 16))}
	if err := f.journal.PrepareDelete(ctx, "instance", op); !errors.Is(err, resourcefs.ErrReadOnly) {
		t.Fatalf("read-only intent accepted: %v", err)
	}
	if err := f.journal.CompleteDelete(ctx, "instance", op, resourcefs.File{Path: "a.json", Revision: op.Revision, Size: 1}); !errors.Is(err, resourcefs.ErrReadOnly) {
		t.Fatalf("read-only completion accepted: %v", err)
	}
	if _, found, err := f.journal.Delete(ctx, "instance", "read-only"); err != nil || found {
		t.Fatalf("refused intent was stored: %+v %v", found, err)
	}
}

func TestProjectFileDeletePendingIntentBlocksDeletionAndMutation(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	saved, err := p.Save(ctx, "initial", "a.json", "", []byte("keep"))
	if err != nil {
		t.Fatal(err)
	}
	op, err := root.PrepareDelete(ctx, "del-1", "a.json", saved.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", op); err != nil {
		t.Fatal(err)
	}
	if err = f.repo.WithTx(ctx, func(tx *Repository) error { return tx.DeletePack(ctx, "journal-pack") }); !errors.Is(err, ErrPackHasPendingFileOperations) {
		t.Fatalf("deletion error: %v", err)
	}
	if err = f.repo.SetPackInstanceDir(ctx, "journal-pack", t.TempDir()); !errors.Is(err, ErrPackHasPendingFileOperations) {
		t.Fatalf("rebind lost the recovery root: %v", err)
	}
	for _, q := range []string{
		`DELETE FROM packs WHERE id='journal-pack'`,
		`DELETE FROM project_roots WHERE pack_id='journal-pack'`,
		`UPDATE packs SET instance_dir='elsewhere' WHERE id='journal-pack'`,
		`DELETE FROM project_file_deletes WHERE id='del-1'`,
		`UPDATE project_file_deletes SET intent='{}' WHERE id='del-1'`,
		`UPDATE project_file_deletes SET path='elsewhere.json' WHERE id='del-1'`,
		`UPDATE project_file_deletes SET recovery='elsewhere/.a.json.resourcefs-00000000000000000000000000000000.deleted' WHERE id='del-1'`,
	} {
		if _, err = f.db.Exec(q); err == nil {
			t.Fatalf("delete journal protection absent: %s", q)
		}
	}
	if _, err = p.Delete(ctx, "del-1", "a.json", saved.Revision); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE project_file_deletes SET status='prepared',completed_at=NULL WHERE id='del-1'`,
		`UPDATE project_roots SET writable=0 WHERE pack_id='journal-pack'`,
	} {
		if _, err = f.db.Exec(q); err == nil {
			t.Fatalf("completed deletion mutable: %s", q)
		}
	}
	tableCount(t, f.db, "packs", 1)
	tableCount(t, f.db, "project_file_deletes", 1)
}

// One unfinished operation per path is what makes recovery decidable, so every intent
// kind has to look at all three tables before admitting more work on a path.
func TestProjectFileUnfinishedMutationsBlockEveryIntentOnThePath(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	saved, err := p.Save(ctx, "initial", "a.json", "", []byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	op, err := root.PrepareDelete(ctx, "del-1", "a.json", saved.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", op); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Save(ctx, "while-deleted", "a.json", saved.Revision, []byte("rewritten")); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("write over an unfinished removal admitted: %v", err)
	}
	if _, err = p.Rename(ctx, "while-deleted", "a.json", "b.json", saved.Revision); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("move over an unfinished removal admitted: %v", err)
	}
	if _, err = p.Delete(ctx, "del-2", "a.json", saved.Revision); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("second removal of the same path admitted: %v", err)
	}
	tableCount(t, f.db, "project_file_deletes", 1)
	// The held intent is what releases the path: replaying it moves the bytes and
	// acknowledges the removal, and nothing else may be queued on the path before that.
	if _, err = p.Delete(ctx, "del-1", "a.json", saved.Revision); err != nil {
		t.Fatalf("replaying the held intent did not release the path: %v", err)
	}
	if _, err = p.Save(ctx, "again", "a.json", "", []byte("new content")); err != nil {
		t.Fatalf("save after the removal completed: %v", err)
	}
	tableCount(t, f.db, "project_file_entries", 1)
	tableCount(t, f.db, "pack_content_sources", 1)
	tableCount(t, f.db, "project_file_deletes", 1)
	// The save that the journal refused had already staged its new content and its copy of
	// the old: a refused acknowledgement keeps both instead of deleting bytes the journal
	// might have recorded, and collecting that residue is FS-07's cleanup, not this slice's.
	if residue := stagedFiles(t, f.directory); len(residue) != 2 {
		t.Fatalf("refused save residue = %v", residue)
	}
}

// Recreating a deleted path must not invent a second source for the same file, and a
// caller holding the pre-deletion revision must not be able to write through the tomb.
func TestProjectFileDeleteThenSaveRebindsTheSameSource(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	_, p := f.files(t)
	ctx := context.Background()
	makeProjectDirectory(t, f.directory, "data")
	saved, err := p.Save(ctx, "initial", "data/a.json", "", []byte("old content"))
	if err != nil {
		t.Fatal(err)
	}
	before, known := deleteEntryRow(t, f.db)
	if !known {
		t.Fatal("save recorded nothing")
	}
	if _, err = p.Delete(ctx, "del-1", "data/a.json", saved.Revision); err != nil {
		t.Fatal(err)
	}
	fresh, err := p.Save(ctx, "again", "data/a.json", "", []byte("replacement content"))
	if err != nil {
		t.Fatalf("save after deletion: %v", err)
	}
	after, known := deleteEntryRow(t, f.db)
	if !known || after.path != "data/a.json" {
		t.Fatalf("recreated entry = %+v/%v", after, known)
	}
	if after.revision != fresh.Revision || after.fileID == before.fileID {
		t.Fatalf("recreated entry holds %+v instead of the new version %s", after, fresh.Revision)
	}
	if after.sourceID != before.sourceID {
		t.Fatalf("recreating the path invented a second source: %q then %q", before.sourceID, after.sourceID)
	}
	if _, err = p.Save(ctx, "stale", "data/a.json", saved.Revision, []byte("from a lost editor")); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("write with the deleted revision admitted: %v", err)
	}
	if _, err = p.Delete(ctx, "del-2", "data/a.json", saved.Revision); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("removal with the deleted revision admitted: %v", err)
	}
	tableCount(t, f.db, "pack_content_sources", 1)
	tableCount(t, f.db, "project_file_deletes", 1)
	if err = CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}

// A file the journal never recorded has no location to retire, so a removal of it is
// refused before anything moves and the bytes stay where their owner left them.
func TestProjectFileDeleteOfAnUnjournaledFileStaysOnDisk(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	_, p := f.files(t)
	ctx := context.Background()
	var err error
	if err = os.MkdirAll(filepath.Join(f.directory, "loose"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(f.directory, "loose", "b.json"), []byte("never journaled"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Delete(ctx, "del-1", "loose/b.json", ""); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("unjournaled removal = %v", err)
	}
	content, err := os.ReadFile(filepath.Join(f.directory, "loose", "b.json"))
	if err != nil || string(content) != "never journaled" {
		t.Fatalf("a refused removal disturbed the file: %q %v", content, err)
	}
	assertNoStagedFiles(t, f.directory)
	tableCount(t, f.db, "project_file_deletes", 0)
}

// A parse task that finished after the file was deleted must not be able to put the file
// back. The entry is the only location fact, and publishing requires one.
func TestProjectFileDeleteMakesLateIndexingWorkFailRatherThanReappear(t *testing.T) {
	f, sink, file, resources := newProjectParseFixture(t)
	ctx := context.Background()
	if err := sink.PublishFile(ctx, "instance", file, "test-v1", resources); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "project_file_parses", 1)
	_, p := f.files(t)
	if _, err := p.Delete(ctx, "del-1", file.Path, file.Revision); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "project_file_entries", 0)
	// The accepted parse of the removed file retires with its location: a deleted file
	// must remove its old contribution, not keep publishing definitions from nowhere.
	tableCount(t, f.db, "project_file_parses", 0)
	// A current queue execution, so only the missing location can refuse this publish.
	revision, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	late, err := NewProjectParseStore(f.journal, ProjectParseLease{TaskID: "parse-task", Owner: "owner", Epoch: 1, ConfigRevision: revision})
	if err != nil {
		t.Fatal(err)
	}
	if err = late.PublishFile(ctx, "instance", file, "test-v2", resources); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("late indexing of a deleted file accepted: %v", err)
	}
	if _, known := deleteEntryRow(t, f.db); known {
		t.Fatal("a refused publish re-created the deleted location")
	}
	tableCount(t, f.db, "project_file_parses", 0)
	tableCount(t, f.db, "project_file_deletes", 1)
	if err = CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}

func TestProjectFileDeleteUpgradeFrom40PreservesJournalAndEnablesDeletion(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "upgrade40.db")
	directory := t.TempDir()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if db != nil {
			_ = db.Close()
		}
	}()
	db.SetMaxOpenConns(1)
	if err = configure(db); err != nil {
		t.Fatal(err)
	}
	if err = ensureMigrationTable(db); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.version > 40 {
			break
		}
		if err = applyMigration(db, m); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewRepository(db)
	ctx := context.Background()
	if err = repo.CreatePack(ctx, PackRecord{ID: "older", Name: "Existing", Status: "active", CreatedAt: 1, UpdatedAt: 1, LastEditedAt: 1}, PackVersionRecord{ID: "older-version", PackID: "older", Version: "1.0.0", Channel: "draft", Source: "manual", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	// An older binary set the binding with the pre-0041 pending check, so the test writes
	// the same statement rather than asking this binary to read a table the upgrade has
	// not applied yet.
	if _, err = db.ExecContext(ctx, `UPDATE packs SET instance_dir=? WHERE id=?`, directory, "older"); err != nil {
		t.Fatal(err)
	}
	if err = repo.RegisterProjectRoot(ctx, ProjectRootRecord{PackID: "older", ID: "instance", Directory: directory, Writable: true, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	journal, err := NewProjectFileJournal(repo, "older", "instance", func() time.Time { return time.UnixMilli(111) })
	if err != nil {
		t.Fatal(err)
	}
	root, err := resourcefs.OpenRoot(directory, resourcefs.Options{Writable: true, MaxFileBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	before, err := resourcefs.NewFileProject("instance", root, journal)
	if err != nil {
		t.Fatal(err)
	}
	saved := seedLegacyProjectFile(t, db, directory, "older", "instance", "a.json", "durable")
	if err = before.Close(); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(dbPath)
	if err != nil {
		t.Fatalf("upgrade to %d: %v", CurrentSchemaVersion, err)
	}
	tableCount(t, db, "project_file_deletes", 0)
	tableCount(t, db, "project_file_operations", 1)
	tableCount(t, db, "source_inputs", 1)
	var version int
	if err = db.QueryRow(`SELECT max(version) FROM schema_migrations`).Scan(&version); err != nil || version != CurrentSchemaVersion {
		t.Fatalf("schema version %d: %v", version, err)
	}
	if err = CheckIntegrity(db); err != nil {
		t.Fatal(err)
	}
	// The upgrade must not disable the new capability on existing data.
	repo = NewRepository(db)
	journal, err = NewProjectFileJournal(repo, "older", "instance", func() time.Time { return time.UnixMilli(222) })
	if err != nil {
		t.Fatal(err)
	}
	reopenedRoot, err := resourcefs.OpenRoot(directory, resourcefs.Options{Writable: true, MaxFileBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	after, err := resourcefs.NewFileProject("instance", reopenedRoot, journal)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = after.Close() }()
	if _, err = after.Delete(ctx, "after-upgrade", "a.json", saved.Revision); err != nil {
		t.Fatalf("delete after upgrade: %v", err)
	}
	tableCount(t, db, "project_file_entries", 0)
	tableCount(t, db, "project_file_deletes", 1)
	assertNoStagedFiles(t, directory)
}
