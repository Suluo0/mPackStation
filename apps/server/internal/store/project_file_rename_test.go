package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// renameEntryFacts reads the single durable location record for a project file.
// A move must preserve everything about the bytes and change only the path.
type renameEntryFacts struct {
	path, fileID, sourceID, revision string
	mode, modifiedAt, updatedAt      int64
}

func renameEntryRow(t *testing.T, db *sql.DB) renameEntryFacts {
	t.Helper()
	var f renameEntryFacts
	err := db.QueryRow(`SELECT e.path,e.file_id,e.source_id,o.sha256,e.mode,e.modified_at,e.updated_at FROM project_file_entries e JOIN file_objects o ON o.id=e.file_id`).Scan(&f.path, &f.fileID, &f.sourceID, &f.revision, &f.mode, &f.modifiedAt, &f.updatedAt)
	if err != nil {
		t.Fatalf("read project file entry: %v", err)
	}
	return f
}

func makeProjectDirectory(t *testing.T, directory, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(directory, filepath.FromSlash(name)), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestProjectFileRenameReKeysEntrySourceAndParseCache(t *testing.T) {
	f, sink, file, resources := newProjectParseFixture(t)
	ctx := context.Background()
	if err := sink.PublishFile(ctx, "instance", file, "test-v1", resources); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "project_file_parses", 1)
	before := renameEntryRow(t, f.db)
	revision, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	makeProjectDirectory(t, f.directory, "moved")
	_, p := f.files(t)
	moved, err := p.Rename(ctx, "move-1", "a.json", "moved/b.json", file.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Path != "moved/b.json" || moved.Revision != file.Revision {
		t.Fatalf("moved file = %+v", moved)
	}
	after := renameEntryRow(t, f.db)
	if after.path != "moved/b.json" {
		t.Fatalf("entry path = %q, want the moved location", after.path)
	}
	if after.fileID != before.fileID || after.sourceID != before.sourceID || after.mode != before.mode || after.modifiedAt != before.modifiedAt || after.revision != before.revision {
		t.Fatalf("move changed content facts: %+v vs %+v", after, before)
	}
	// The old location's accepted parse no longer describes where the file is.
	tableCount(t, f.db, "project_file_parses", 0)
	tableCount(t, f.db, "file_objects", 1)
	tableCount(t, f.db, "pack_content_sources", 1)
	var logical, inputRole string
	var inputNo int
	if err = f.db.QueryRow(`SELECT logical_path,role,input_no FROM source_inputs WHERE pack_id='journal-pack' AND source_id=?`, after.sourceID).Scan(&logical, &inputRole, &inputNo); err != nil {
		t.Fatal(err)
	}
	if logical != "moved/b.json" || inputNo != 0 || inputRole != "primary" {
		t.Fatalf("source input follows the move: %q %d %q", logical, inputNo, inputRole)
	}
	// The move is a configuration change: the published generation must reproject it.
	next, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil || next != revision+1 {
		t.Fatalf("config revision = %d want %d: %v", next, revision+1, err)
	}
	record, found, err := f.journal.Rename(ctx, "instance", "move-1")
	if err != nil || !found || !record.Complete || record.Operation.ID != "move-1" {
		t.Fatalf("rename record %+v/%v/%v", record, found, err)
	}
	var movedEvents int
	if err = f.db.QueryRow(`SELECT count(*) FROM outbox_events WHERE pack_id='journal-pack' AND event_type='project.file.moved'`).Scan(&movedEvents); err != nil || movedEvents != 1 {
		t.Fatalf("moved events = %d: %v", movedEvents, err)
	}
	// A fresh queue execution can then index the file at its new location: nothing
	// about the moved path is left unrepresentable by the existing parse model.
	reopened, err := NewProjectParseStore(f.journal, ProjectParseLease{TaskID: "parse-task", Owner: "owner", Epoch: 1, ConfigRevision: next})
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(f.directory, filepath.FromSlash("moved/b.json")))
	if err != nil {
		t.Fatal(err)
	}
	indexed := []resourcefs.ParsedResource{{Resource: resourcefs.Resource{ID: "demo:a", Kind: "recipe", Registry: "recipe", File: moved}, Definition: body}}
	if err = reopened.PublishFile(ctx, "instance", moved, "test-v1", indexed); err != nil {
		t.Fatalf("moved file could not be indexed: %v", err)
	}
	tableCount(t, f.db, "project_file_parses", 1)
	tableCount(t, f.db, "parse_runs", 2)
	if err = CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}

// The commit failed after the physical move: the transaction must leave no partial
// re-key, the intent must stay prepared, and recovery must finish the job once.
func TestProjectFileRenameFailedCommitRollsBackAndRecoversOnce(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	_, p := f.files(t)
	ctx := context.Background()
	saved, err := p.Save(ctx, "initial", "a.json", "", []byte("moved content"))
	if err != nil {
		t.Fatal(err)
	}
	makeProjectDirectory(t, f.directory, "moved")
	if _, err = f.db.Exec(`CREATE TRIGGER reject_move_event BEFORE INSERT ON outbox_events WHEN NEW.event_type='project.file.moved' BEGIN SELECT RAISE(ABORT,'injected completion failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Rename(ctx, "move-1", "a.json", "moved/b.json", saved.Revision); err == nil {
		t.Fatal("completion failure was hidden")
	}
	// Only the save's own records survive; the move left no partial re-key behind.
	tableCount(t, f.db, "project_file_entries", 1)
	tableCount(t, f.db, "project_file_renames", 1)
	tableCount(t, f.db, "outbox_events", 1)
	if entry := renameEntryRow(t, f.db); entry.path != "a.json" {
		t.Fatalf("rolled-back move left the record at %q", entry.path)
	}
	ops, err := f.journal.PendingRenames(ctx, "instance")
	if err != nil || len(ops) != 1 || ops[0].To != "moved/b.json" {
		t.Fatalf("intent not retained %+v %v", ops, err)
	}
	// The bytes are already at the destination; the database has not moved them.
	if _, err = os.Stat(filepath.Join(f.directory, "moved", "b.json")); err != nil {
		t.Fatalf("physical move rolled back by a database failure: %v", err)
	}
	if err = p.Close(); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	if _, err = f.db.Exec(`DROP TRIGGER reject_move_event`); err != nil {
		t.Fatal(err)
	}
	_, p = f.files(t)
	if err = p.Recover(ctx); err != nil {
		t.Fatalf("recovery: %v", err)
	}
	if err = p.Recover(ctx); err != nil {
		t.Fatalf("second recovery: %v", err)
	}
	tableCount(t, f.db, "project_file_renames", 1)
	tableCount(t, f.db, "outbox_events", 2)
	if entry := renameEntryRow(t, f.db); entry.path != "moved/b.json" || entry.revision != saved.Revision {
		t.Fatalf("recovered entry = %+v", entry)
	}
}

// An intent written before the disk change is the durable window recovery exists for.
func TestProjectFileRenamePreparedIntentReplaysWithoutCaller(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	saved, err := p.Save(ctx, "initial", "a.json", "", []byte("later"))
	if err != nil {
		t.Fatal(err)
	}
	makeProjectDirectory(t, f.directory, "kept")
	op, err := root.PrepareRename(ctx, "move-1", "a.json", "kept/a.json", saved.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.PrepareRename(ctx, "instance", op); err != nil {
		t.Fatal(err)
	}
	if entry := renameEntryRow(t, f.db); entry.path != "a.json" {
		t.Fatalf("prepared intent already moved the record: %+v", entry)
	}
	if _, err = os.Stat(filepath.Join(f.directory, "kept", "a.json")); !os.IsNotExist(err) {
		t.Fatal("the intent moved the file before it was applied", err)
	}
	// Replay is idempotent both as a repeated Prepare and as a repeated Recover.
	if err = f.journal.PrepareRename(ctx, "instance", op); err != nil {
		t.Fatalf("semantic retry rejected: %v", err)
	}
	forged := op
	forged.To = "kept/other.json"
	forged.ID = "move-2"
	if err = f.journal.PrepareRename(ctx, "instance", forged); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("second unfinished move at the same source admitted: %v", err)
	}
	if err = p.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if err = p.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "project_file_renames", 1)
	if entry := renameEntryRow(t, f.db); entry.path != "kept/a.json" {
		t.Fatalf("entry after replay = %+v", entry)
	}
	ops, err := f.journal.PendingRenames(ctx, "instance")
	if err != nil || len(ops) != 0 {
		t.Fatalf("replayed intent still pending %+v %v", ops, err)
	}
}

func TestProjectFileRenameRejectsConflictsAliasesAndUnfinishedWrites(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	first, err := p.Save(ctx, "first", "a.json", "", []byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Save(ctx, "second", "taken.json", "", []byte("taken")); err != nil {
		t.Fatal(err)
	}
	mk := func(id, from, to, revision string, size int64) resourcefs.RenameOperation {
		return resourcefs.RenameOperation{ID: id, From: from, To: to, Revision: revision, Size: size}
	}
	if err = f.journal.PrepareRename(ctx, "instance", mk("stale", "a.json", "kept.json", projectFingerprint("never existed"), 5)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	if err = f.journal.PrepareRename(ctx, "instance", mk("absent", "missing.json", "kept.json", first.Revision, 5)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("unjournaled source accepted: %v", err)
	}
	if err = f.journal.PrepareRename(ctx, "instance", mk("occupied", "a.json", "taken.json", first.Revision, 5)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("occupied target accepted: %v", err)
	}
	// The entry is the only authority for one spelling per path, so an intent that
	// names a differently cased source is a conflict, not a second entry.
	if err = f.journal.PrepareRename(ctx, "instance", mk("alias", "A.JSON", "kept.json", first.Revision, 5)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("case alias source accepted: %v", err)
	}
	if err = f.journal.PrepareRename(ctx, "instance", mk("badsize", "a.json", "kept.json", first.Revision, 99)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("wrong size accepted: %v", err)
	}
	if err = f.journal.PrepareRename(ctx, "instance", mk("badpath", "a.json", "../outside.json", first.Revision, 5)); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("escaping target accepted: %v", err)
	}
	if err = f.journal.PrepareRename(ctx, "other", mk("scope", "a.json", "kept.json", first.Revision, 5)); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("foreign scope accepted: %v", err)
	}
	if _, _, err = f.journal.Rename(ctx, "other", "first"); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("read leaked across scope: %v", err)
	}
	if err = f.journal.PrepareRename(ctx, "instance", mk("self", "a.json", "a.json", first.Revision, 5)); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("self move accepted: %v", err)
	}
	if err = f.journal.CompleteRename(ctx, "instance", mk("unprepared", "a.json", "kept.json", first.Revision, 5), resourcefs.File{Path: "kept.json", Revision: first.Revision, Size: 5}); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("completion of an unjournaled move accepted: %v", err)
	}
	tableCount(t, f.db, "project_file_renames", 0)
	// An unfinished write owns its path at both ends of a prospective move.
	staged, err := root.PrepareWrite(ctx, "pending-write", "a.json", first.Revision, []byte("staged"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.Prepare(ctx, "instance", staged); err != nil {
		t.Fatal(err)
	}
	if err = f.journal.PrepareRename(ctx, "instance", mk("while-staged", "a.json", "kept.json", first.Revision, 5)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("move of a staged file admitted: %v", err)
	}
	if err = f.journal.PrepareRename(ctx, "instance", mk("onto-staged", "taken.json", "a.json", projectFingerprint("taken"), 5)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("move onto a staged path admitted: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = f.journal.PendingRenames(canceled, "instance"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel = %v", err)
	}
}

func TestProjectFileRenameReadOnlyRootRefusesIntent(t *testing.T) {
	f := newProjectJournalFixture(t, false)
	ctx := context.Background()
	op := resourcefs.RenameOperation{ID: "read-only", From: "a.json", To: "b.json", Revision: projectFingerprint("x"), Size: 1}
	if err := f.journal.PrepareRename(ctx, "instance", op); !errors.Is(err, resourcefs.ErrReadOnly) {
		t.Fatalf("read-only intent accepted: %v", err)
	}
	if err := f.journal.CompleteRename(ctx, "instance", op, resourcefs.File{Path: "b.json", Revision: op.Revision, Size: 1}); !errors.Is(err, resourcefs.ErrReadOnly) {
		t.Fatalf("read-only completion accepted: %v", err)
	}
	if _, found, err := f.journal.Rename(ctx, "instance", "read-only"); err != nil || found {
		t.Fatalf("refused intent was stored: %+v %v", found, err)
	}
}

// Retire the old task identity and admit a new observation for the new path.
func TestProjectFileRenameRePointsPendingIndexingWork(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	_, p := f.files(t)
	ctx := context.Background()
	makeProjectDirectory(t, f.directory, "data")
	saved, err := p.Save(ctx, "initial", "data/a.json", "", []byte("queued"))
	if err != nil {
		t.Fatal(err)
	}
	makeProjectDirectory(t, f.directory, "moved")
	if _, err = p.Rename(ctx, "move-1", "data/a.json", "moved/a.json", saved.Revision); err != nil {
		t.Fatal(err)
	}
	events, err := f.repo.ListUnparsedProjectChanges(ctx, 0, 60)
	if err != nil || len(events) != 1 {
		t.Fatalf("queued work %+v %v", events, err)
	}
	if events[0].Path != "moved/a.json" || events[0].Revision != saved.Revision {
		t.Fatalf("queued work did not follow the move: %+v", events[0])
	}
	changes, err := f.repo.ListProjectFileChanges(ctx, "journal-pack", 0, 60)
	if err != nil || len(changes) != 2 || changes[0].Status != "superseded" || changes[0].Path != "data/a.json" || changes[1].Status != "pending" || changes[1].Path != "moved/a.json" || changes[1].Sequence <= changes[0].Sequence {
		t.Fatalf("change history %+v %v", changes, err)
	}
	// Bytes are unchanged, but the resource identity/path must be parsed again.
	tableCount(t, f.db, "project_file_changes", 2)
	tableCount(t, f.db, "project_file_observations", 1)
	tableCount(t, f.db, "project_file_operations", 1)
	tableCount(t, f.db, "project_file_renames", 1)
	if err = CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}

func TestProjectFileRenamePendingIntentBlocksDeletionAndMutation(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	saved, err := p.Save(ctx, "initial", "a.json", "", []byte("keep"))
	if err != nil {
		t.Fatal(err)
	}
	op, err := root.PrepareRename(ctx, "move-1", "a.json", "b.json", saved.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.PrepareRename(ctx, "instance", op); err != nil {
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
		`UPDATE project_file_renames SET intent='{}' WHERE id='move-1'`,
		`UPDATE project_file_renames SET to_path='elsewhere.json' WHERE id='move-1'`,
	} {
		if _, err = f.db.Exec(q); err == nil {
			t.Fatalf("rename journal protection absent: %s", q)
		}
	}
	if _, err = p.Rename(ctx, "move-1", "a.json", "b.json", saved.Revision); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE project_file_renames SET status='prepared',completed_at=NULL WHERE id='move-1'`,
		`UPDATE project_roots SET writable=0 WHERE pack_id='journal-pack'`,
	} {
		if _, err = f.db.Exec(q); err == nil {
			t.Fatalf("completed rename mutable: %s", q)
		}
	}
	tableCount(t, f.db, "packs", 1)
	tableCount(t, f.db, "project_file_renames", 1)
}

func TestProjectFileRenameUpgradeFrom39PreservesJournalAndEnablesMoves(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "upgrade39.db")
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
		if m.version > 39 {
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
	// An older binary set the binding with the pre-0040 pending check, so the test
	// writes the same statement rather than asking this binary to read a table that
	// the upgrade has not applied yet.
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
	// The journaled file is seeded for the same reason: this binary's write guard counts
	// unfinished work in every intent table, so it cannot save onto a schema the upgrade
	// has not applied yet.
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
	tableCount(t, db, "project_file_renames", 0)
	tableCount(t, db, "source_inputs", 1)
	tableCount(t, db, "project_file_operations", 1)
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
	defer reopenedRoot.Close()
	after, err := resourcefs.NewFileProject("instance", reopenedRoot, journal)
	if err != nil {
		t.Fatal(err)
	}
	defer after.Close()
	if _, err = after.Rename(ctx, "after-upgrade", "a.json", "b.json", saved.Revision); err != nil {
		t.Fatalf("move on upgraded data: %v", err)
	}
	if entry := renameEntryRow(t, db); entry.path != "b.json" {
		t.Fatalf("upgraded entry = %+v", entry)
	}
	tableCount(t, db, "project_file_renames", 1)
	if err = CheckIntegrity(db); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
}
