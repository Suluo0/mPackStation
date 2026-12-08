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

func observation(t *testing.T, f *projectJournalFixture, name string, before string) ProjectObservedEntry {
	t.Helper()
	root, _ := f.files(t)
	file, err := root.Inspect(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	return ProjectObservedEntry{Path: name, File: file, PreviousRevision: before}
}

func TestProjectRegistrationUpgradeFrom47PreservesSequenceAndAcceptedParse(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "upgrade47.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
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
		if m.version > 47 {
			break
		}
		if err = applyMigration(db, m); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewRepository(db)
	if err = repo.CreatePack(ctx, PackRecord{ID: "old47", Name: "Old47", Status: "active", CreatedAt: 1, UpdatedAt: 1, LastEditedAt: 1}, PackVersionRecord{ID: "old-v", PackID: "old47", Version: "1", Channel: "draft", Source: "manual", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE packs SET instance_dir=? WHERE id='old47'`, directory); err != nil {
		t.Fatal(err)
	}
	if err = repo.RegisterProjectRoot(ctx, ProjectRootRecord{PackID: "old47", ID: "instance", Directory: directory, Writable: true, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	file := seedLegacyProjectFile(t, db, directory, "old47", "instance", "a.json", `{}`)
	journal, err := NewProjectFileJournal(repo, "old47", "instance", func() time.Time { return time.UnixMilli(1234) })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO tasks(id,pack_id,kind,title,status,lease_owner,lease_epoch,lease_expires_at,created_at,updated_at) VALUES('old-parse','old47','index','Parse','running','owner',1,9999,1,1)`); err != nil {
		t.Fatal(err)
	}
	revision, err := repo.GetPackConfigRevision(ctx, "old47")
	if err != nil {
		t.Fatal(err)
	}
	sink, err := NewProjectParseStore(journal, ProjectParseLease{TaskID: "old-parse", Owner: "owner", Epoch: 1, ConfigRevision: revision})
	if err != nil {
		t.Fatal(err)
	}
	if err = sink.PublishFile(ctx, "instance", file, "parser-v1", []resourcefs.ParsedResource{{Resource: resourcefs.Resource{ID: "demo:a", Kind: "recipe", Registry: "recipe", File: file}, Definition: []byte(`{}`)}}); err != nil {
		t.Fatal(err)
	}
	snapshotSQL := `SELECT sequence,pack_id,root_id,operation_id,path,before_sha256,file_id,status,created_at,parse_run_id FROM project_file_changes ORDER BY sequence`
	snapshot := dumpTable(t, db, snapshotSQL)
	if _, err = db.Exec(`UPDATE sqlite_sequence SET seq=99 WHERE name='project_file_changes'`); err != nil {
		t.Fatal(err)
	}
	if err = migrate(db); err != nil {
		t.Fatal(err)
	}
	if got := dumpTable(t, db, snapshotSQL); got != snapshot {
		t.Fatal("migration changed accepted event", snapshot, got)
	}
	if err = CheckIntegrity(db); err != nil {
		t.Fatal(err)
	}
	if err = migrate(db); err != nil {
		t.Fatal("repeat migration", err)
	}
	root, err := resourcefs.OpenRoot(directory, resourcefs.Options{MaxFileBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	observed, err := root.Inspect(ctx, "a.json", "")
	if err != nil {
		t.Fatal(err)
	}
	registered, _, err := journal.RegisterObservedEntries(ctx, "instance", "legacy-id", projectFingerprint("legacy"), []ProjectObservedEntry{{Path: "a.json", File: observed, PreviousRevision: observed.Revision}})
	if err != nil || registered.Files[0].EntryID == "" {
		t.Fatal(registered, err)
	}
	tableCount(t, db, "project_file_changes", 1)
	tableCount(t, db, "project_file_observations", 0)
	os.WriteFile(filepath.Join(directory, "new.txt"), []byte("new"), 0600)
	next, err := root.Inspect(ctx, "new.txt", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = journal.RegisterObservedEntries(ctx, "instance", "new-id", projectFingerprint("new"), []ProjectObservedEntry{{Path: "new.txt", File: next}}); err != nil {
		t.Fatal(err)
	}
	var sequence int64
	if err = db.QueryRow(`SELECT sequence FROM project_file_changes WHERE observation_id IS NOT NULL`).Scan(&sequence); err != nil || sequence != 100 {
		t.Fatal(sequence, err)
	}
	if _, err = db.Exec(`UPDATE project_file_changes SET parse_run_id='forged' WHERE sequence=100`); err == nil {
		t.Fatal("parse guard lost during migration")
	}
	if _, err = db.Exec(`DELETE FROM content_definitions`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`DELETE FROM parse_runs`); err != nil {
		t.Fatal(err)
	}
	var runs int
	if err = db.QueryRow(`SELECT count(*) FROM project_file_changes WHERE parse_run_id IS NOT NULL`).Scan(&runs); err != nil || runs != 0 {
		t.Fatal("run-delete trigger lost", runs, err)
	}
	if err = CheckIntegrity(db); err != nil {
		t.Fatal(err)
	}
}

func TestProjectRegistrationPreservesIdentityAndQueuesObservedVersions(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	name := filepath.Join(f.directory, "a.txt")
	os.WriteFile(name, []byte("old"), 0600)
	before, _ := os.Stat(name)
	e := observation(t, f, "a.txt", "")
	receipt, reused, err := f.journal.RegisterObservedEntries(ctx, "instance", "observe-1", projectFingerprint("request-1"), []ProjectObservedEntry{e})
	if err != nil || reused || len(receipt.Files) != 1 || receipt.Files[0].EntryID == "" {
		t.Fatal(receipt, reused, err)
	}
	first := receipt.Files[0]
	tableCount(t, f.db, "project_file_operations", 0)
	tableCount(t, f.db, "project_file_observations", 1)
	tableCount(t, f.db, "project_file_changes", 1)
	pending, err := f.repo.ListUnparsedProjectChanges(ctx, 0, 20)
	if err != nil || len(pending) != 1 || pending[0].Revision != e.File.Revision {
		t.Fatal(pending, err)
	}
	changes, err := f.repo.ListProjectFileChanges(ctx, "journal-pack", 0, 20)
	if err != nil || len(changes) != 1 || changes[0].OperationID == "" {
		t.Fatal(changes, err)
	}
	e.PreviousRevision = e.File.Revision
	_, _, err = f.journal.RegisterObservedEntries(ctx, "instance", "observe-again", projectFingerprint("same-content"), []ProjectObservedEntry{e})
	if err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "project_file_observations", 1)
	tableCount(t, f.db, "project_file_changes", 1)
	after, _ := os.Stat(name)
	if !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("modified user file")
	}
	os.WriteFile(name, []byte("new"), 0600)
	changed := observation(t, f, "a.txt", first.Revision)
	next, _, err := f.journal.RegisterObservedEntries(ctx, "instance", "observe-2", projectFingerprint("request-2"), []ProjectObservedEntry{changed})
	if err != nil {
		t.Fatal(err)
	}
	if next.Files[0].EntryID != first.EntryID || next.Files[0].Revision == first.Revision {
		t.Fatal(next)
	}
	pending, err = f.repo.ListUnparsedProjectChanges(ctx, 0, 20)
	if err != nil || len(pending) != 1 || pending[0].Revision != changed.File.Revision {
		t.Fatal(pending, err)
	}
	f.reopen(t)
	replay, reused, err := f.journal.RegistrationReceipt(ctx, "instance", "observe-1", projectFingerprint("request-1"))
	if err != nil || !reused || replay.Files[0].Revision != first.Revision {
		t.Fatal(replay, reused, err)
	}
	if _, _, err = f.journal.RegistrationReceipt(ctx, "instance", "observe-1", projectFingerprint("different")); !errors.Is(err, ErrProjectFileRegistrationKeyConflict) {
		t.Fatal(err)
	}
}

func TestProjectRegistrationBatchRollbackAndCapturedVersionFence(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	os.WriteFile(filepath.Join(f.directory, "a.txt"), []byte("a"), 0600)
	os.WriteFile(filepath.Join(f.directory, "b.txt"), []byte("b"), 0600)
	a, b := observation(t, f, "a.txt", ""), observation(t, f, "b.txt", projectFingerprint("unexpected prior"))
	if _, _, err := f.journal.RegisterObservedEntries(ctx, "instance", "batch", projectFingerprint("batch"), []ProjectObservedEntry{a, b}); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatal(err)
	}
	for _, table := range []string{"project_file_entries", "file_objects", "project_file_observations", "project_file_registration_batches", "project_file_changes", "outbox_events"} {
		tableCount(t, f.db, table, 0)
	}
	_, p := f.files(t)
	saved, err := p.Save(ctx, "concurrent-save", "a.txt", a.File.Revision, []byte("newer"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = f.journal.RegisterObservedEntries(ctx, "instance", "late-observe", projectFingerprint("late"), []ProjectObservedEntry{a}); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatal(err)
	}
	rows, _, err := f.repo.ProjectFileIdentitiesByPaths(ctx, "journal-pack", "instance", []string{"a.txt"})
	if err != nil || rows["a.txt"].Revision != saved.Revision {
		t.Fatal(rows, err)
	}
}

func TestProjectRegistrationRejectsUnfinishedDiskOperation(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	os.WriteFile(filepath.Join(f.directory, "a.txt"), []byte("a"), 0600)
	e := observation(t, f, "a.txt", "")
	root, _ := f.files(t)
	op, err := root.PrepareWrite(ctx, "pending", "a.txt", e.File.Revision, []byte("next"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.Prepare(ctx, "instance", op); err != nil {
		t.Fatal(err)
	}
	if _, _, err = f.journal.RegisterObservedEntries(ctx, "instance", "observe", projectFingerprint("request"), []ProjectObservedEntry{e}); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatal(err)
	}
	tableCount(t, f.db, "project_file_entries", 0)
	tableCount(t, f.db, "project_file_observations", 0)
}
