package store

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

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

type projectJournalFixture struct {
	db                *sql.DB
	repo              *Repository
	journal           *ProjectFileJournal
	dbPath, directory string
}

func newProjectJournalFixture(t *testing.T, writable bool) *projectJournalFixture {
	t.Helper()
	f := &projectJournalFixture{dbPath: filepath.Join(t.TempDir(), "journal.db"), directory: t.TempDir()}
	var err error
	f.db, err = Open(f.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if f.db != nil {
			_ = f.db.Close()
		}
	})
	f.repo = NewRepository(f.db)
	ctx := context.Background()
	if err = f.repo.CreatePack(ctx, PackRecord{ID: "journal-pack", Name: "Journal", Status: "active", CreatedAt: 1, UpdatedAt: 1, LastEditedAt: 1}, PackVersionRecord{ID: "journal-version", PackID: "journal-pack", Version: "1.0.0", Channel: "draft", Source: "manual", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err = f.repo.SetPackInstanceDir(ctx, "journal-pack", f.directory); err != nil {
		t.Fatal(err)
	}
	if err = f.repo.RegisterProjectRoot(ctx, ProjectRootRecord{PackID: "journal-pack", ID: "instance", Directory: f.directory, Writable: writable, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	f.journal, err = NewProjectFileJournal(f.repo, "journal-pack", "instance", func() time.Time { return time.UnixMilli(1234) })
	if err != nil {
		t.Fatal(err)
	}
	return f
}
func (f *projectJournalFixture) reopen(t *testing.T) {
	t.Helper()
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	f.db = nil
	var err error
	f.db, err = Open(f.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	f.repo = NewRepository(f.db)
	f.journal, err = NewProjectFileJournal(f.repo, "journal-pack", "instance", func() time.Time { return time.UnixMilli(2345) })
	if err != nil {
		t.Fatal(err)
	}
}
func (f *projectJournalFixture) files(t *testing.T) (*resourcefs.Root, *resourcefs.Project) {
	t.Helper()
	root, err := resourcefs.OpenRoot(f.directory, resourcefs.Options{Writable: true, MaxFileBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	p, err := resourcefs.NewFileProject("instance", root, f.journal)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return root, p
}
func projectFingerprint(data string) string {
	h := sha256.Sum256([]byte(data))
	return hex.EncodeToString(h[:])
}
func tableCount(t *testing.T, db *sql.DB, table string, want int) {
	t.Helper()
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&count); err != nil || count != want {
		t.Fatalf("%s count=%d want=%d: %v", table, count, want, err)
	}
}

func TestProjectFileJournalPersistsPreparedIntentAndRecoversAfterReopen(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	op, err := root.PrepareWrite(ctx, "save-a", "a.json", "", []byte(`{"name":"first"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.Prepare(ctx, "instance", op); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(f.directory, "a.json")); !os.IsNotExist(err) {
		t.Fatal("replaced before intent was durable", err)
	}
	if err = p.Close(); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	_, p = f.files(t)
	if err = p.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(f.directory, "a.json"))
	if err != nil || string(body) != `{"name":"first"}` {
		t.Fatalf("recovered bytes %s: %v", body, err)
	}
	record, found, err := f.journal.Operation(ctx, "instance", op.ID)
	if err != nil || !found || !record.Complete || record.Operation != op {
		t.Fatalf("record %+v/%v/%v", record, found, err)
	}
	changes, err := f.repo.ListProjectFileChanges(ctx, "journal-pack", 0, 60)
	if err != nil || len(changes) != 1 || changes[0].Revision != op.After || changes[0].Status != "pending" {
		t.Fatalf("changes %+v %v", changes, err)
	}
	for _, name := range []string{op.Temp, op.Backup} {
		if name != "" {
			if _, err = os.Stat(filepath.Join(f.directory, filepath.FromSlash(name))); !os.IsNotExist(err) {
				t.Fatalf("staging remains %s %v", name, err)
			}
		}
	}
	for _, table := range []string{"project_file_entries", "file_objects", "pack_content_sources", "source_inputs", "project_file_changes", "outbox_events"} {
		tableCount(t, f.db, table, 1)
	}
	// Recovery and a replay cannot append another event or source.
	if err = p.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Save(ctx, op.ID, op.Path, op.Before, body); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "project_file_changes", 1)
	tableCount(t, f.db, "outbox_events", 1)
	assets, err := f.repo.ListPackAssets(ctx, "journal-pack")
	if err != nil || len(assets) != 1 || assets[0].LogicalPath != op.Path || assets[0].File.SHA256 != op.After {
		t.Fatalf("assembly source %+v %v", assets, err)
	}
	if err = CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}

func TestProjectFileJournalAtomicFailurePreservesAppliedBytesAndRecovers(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	_, p := f.files(t)
	ctx := context.Background()
	if _, err := f.db.Exec(`CREATE TRIGGER reject_project_outbox BEFORE INSERT ON outbox_events WHEN NEW.event_type='project.file.changed' BEGIN SELECT RAISE(ABORT,'injected completion failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Save(ctx, "failed-commit", "a.json", "", []byte("intended")); err == nil {
		t.Fatal("completion failure was hidden")
	}
	body, err := os.ReadFile(filepath.Join(f.directory, "a.json"))
	if err != nil || string(body) != "intended" {
		t.Fatalf("replacement missing %s %v", body, err)
	}
	for _, table := range []string{"project_file_entries", "file_objects", "pack_content_sources", "source_inputs", "project_file_changes", "outbox_events"} {
		tableCount(t, f.db, table, 0)
	}
	ops, err := f.journal.Pending(ctx, "instance")
	if err != nil || len(ops) != 1 {
		t.Fatalf("intent not retained %+v %v", ops, err)
	}
	if staged, err := os.ReadFile(filepath.Join(f.directory, ops[0].Temp)); err != nil || string(staged) != "intended" {
		t.Fatalf("staged content lost %s %v", staged, err)
	}
	if err = p.Close(); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	if _, err = f.db.Exec(`DROP TRIGGER reject_project_outbox`); err != nil {
		t.Fatal(err)
	}
	_, p = f.files(t)
	if err = p.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "project_file_entries", 1)
	tableCount(t, f.db, "project_file_changes", 1)
	tableCount(t, f.db, "outbox_events", 1)
}

func TestProjectFileJournalExternalConflictRetainsRecoveryAndBlocksDeletion(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	old, err := p.Save(ctx, "initial", "a.json", "", []byte("old"))
	if err != nil {
		t.Fatal(err)
	}
	op, err := root.PrepareWrite(ctx, "pending", "a.json", old.Revision, []byte("intended"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.Prepare(ctx, "instance", op); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(f.directory, "a.json"), []byte("external"), 0644); err != nil {
		t.Fatal(err)
	}
	if err = p.Recover(ctx); !errors.Is(err, resourcefs.ErrRecoveryConflict) {
		t.Fatalf("recovery overwrote external file: %v", err)
	}
	for name, want := range map[string]string{"a.json": "external", op.Temp: "intended", op.Backup: "old"} {
		got, err := os.ReadFile(filepath.Join(f.directory, filepath.FromSlash(name)))
		if err != nil || string(got) != want {
			t.Fatalf("%s=%s %v", name, got, err)
		}
	}
	if err = f.repo.WithTx(ctx, func(tx *Repository) error { return tx.DeletePack(ctx, "journal-pack") }); !errors.Is(err, ErrPackHasPendingFileOperations) {
		t.Fatalf("deletion error: %v", err)
	}
	if err = f.repo.SetPackInstanceDir(ctx, "journal-pack", t.TempDir()); !errors.Is(err, ErrPackHasPendingFileOperations) {
		t.Fatalf("rebind lost recovery root: %v", err)
	}
	for _, q := range []string{`DELETE FROM packs WHERE id='journal-pack'`, `DELETE FROM project_roots WHERE pack_id='journal-pack'`, `UPDATE packs SET instance_dir='elsewhere' WHERE id='journal-pack'`} {
		if _, err = f.db.Exec(q); err == nil {
			t.Fatalf("pending journal protection absent: %s", q)
		}
	}
	tableCount(t, f.db, "packs", 1)
	tableCount(t, f.db, "project_file_changes", 1)
}

func TestProjectFileJournalIdempotencyAndSameContentAvoidReindexing(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	first, err := p.Save(ctx, "one", "a.json", "", []byte("same"))
	if err != nil {
		t.Fatal(err)
	}
	revision, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Save(ctx, "one", "a.json", "", []byte("same")); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Save(ctx, "one", "a.json", "", []byte("other")); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("id reused: %v", err)
	}
	if _, err = p.Save(ctx, "two", "a.json", first.Revision, []byte("same")); err != nil {
		t.Fatal(err)
	}
	after, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil || after != revision {
		t.Fatalf("same content invalidated index %d/%d %v", after, revision, err)
	}
	tableCount(t, f.db, "project_file_operations", 2)
	tableCount(t, f.db, "project_file_changes", 1)
	tableCount(t, f.db, "outbox_events", 1)
	op, err := root.PrepareWrite(ctx, "three", "a.json", first.Revision, []byte("next"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.Prepare(ctx, "instance", op); err != nil {
		t.Fatal(err)
	}
	duplicate := op
	duplicate.Temp = ".a.json.resourcefs-00000000000000000000000000000000.tmp"
	duplicate.Backup = ".a.json.resourcefs-00000000000000000000000000000000.bak"
	if err = f.journal.Prepare(ctx, "instance", duplicate); err != nil {
		t.Fatal("semantic retry rejected", err)
	}
	if err = f.journal.Complete(ctx, "instance", duplicate, resourcefs.File{Path: op.Path, Revision: op.After, Size: op.Size}); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("completed unjournaled intent %v", err)
	}
	rival := op
	rival.ID = "rival"
	if err = f.journal.Prepare(ctx, "instance", rival); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("parallel intent admitted %v", err)
	}
	if _, err = f.db.Exec(`UPDATE project_file_operations SET intent='{}' WHERE id='three'`); err == nil {
		t.Fatal("intent mutable")
	}
	if _, err = f.db.Exec(`UPDATE project_file_operations SET status='prepared',completed_at=NULL WHERE id='one'`); err == nil {
		t.Fatal("complete reopened")
	}
}

func TestProjectFileJournalRejectsWrongScopeReadOnlyAndForgedRecords(t *testing.T) {
	f := newProjectJournalFixture(t, false)
	root, _ := f.files(t)
	ctx := context.Background()
	op, err := root.PrepareWrite(ctx, "read-only", "a.json", "", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.Prepare(ctx, "instance", op); !errors.Is(err, resourcefs.ErrReadOnly) {
		t.Fatalf("readonly=%v", err)
	}
	if err = f.journal.Prepare(ctx, "other", op); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("scope=%v", err)
	}
	if _, _, err = f.journal.Operation(ctx, "other", op.ID); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("read leaked=%v", err)
	}
	if err = f.repo.RegisterProjectRoot(ctx, ProjectRootRecord{PackID: "journal-pack", ID: "instance", Directory: f.directory, Writable: true}); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("root silently rewritable=%v", err)
	}
	bad := op
	bad.Temp = "a.json"
	if err = f.journal.Prepare(ctx, "instance", bad); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("bad staging=%v", err)
	}
	tableCount(t, f.db, "project_file_operations", 0)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = f.journal.Pending(canceled, "instance"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel=%v", err)
	}
}

func TestProjectFileJournalReusesImportedSourceAndImmutableFileObject(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	_, p := f.files(t)
	ctx := context.Background()
	var err error
	if err = os.WriteFile(filepath.Join(f.directory, "a.json"), []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	asset := PackAssetRecord{ID: "imported-source", PackID: "journal-pack", Kind: "runtime", Name: "Imported", LogicalPath: "a.json", DownloadURL: "https://example.invalid/old.json", Required: true, Descriptor: []byte(`{"origin":"import"}`), File: PackScopedFile{ID: "import-file", SHA256: projectFingerprint("old"), SHA512: "old-fingerprint", SizeBytes: 3, Verified: true}, CreatedAt: 1}
	if err = f.repo.RegisterPackAsset(ctx, asset); err != nil {
		t.Fatal(err)
	}
	// Another authority already knows identical new bytes; reuse its file ID.
	if _, err = f.db.Exec(`INSERT INTO file_objects(id,sha256,size_bytes,created_at) VALUES('shared-new',?,3,1)`, projectFingerprint("new")); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Save(ctx, "edit-imported", "a.json", projectFingerprint("old"), []byte("new")); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "pack_content_sources", 1)
	tableCount(t, f.db, "file_objects", 2)
	var sourceID, fileID string
	if err = f.db.QueryRow(`SELECT source_id,file_id FROM project_file_entries`).Scan(&sourceID, &fileID); err != nil || sourceID != "imported-source" || fileID != "shared-new" {
		t.Fatalf("parallel authority %s/%s %v", sourceID, fileID, err)
	}
	assets, err := f.repo.ListPackAssets(ctx, "journal-pack")
	if err != nil || len(assets) != 1 || assets[0].File.SHA256 != projectFingerprint("new") {
		t.Fatalf("stale assembly %+v %v", assets, err)
	}
	if assets[0].DownloadURL != "" || assets[0].File.SHA512 != "" {
		t.Fatal("modified file kept acquisition metadata for old bytes", assets[0])
	}
	if _, err = p.Query(ctx, resourcefs.Query{}); !errors.Is(err, resourcefs.ErrNotReady) {
		t.Fatalf("claimed ready without index: %v", err)
	}
	if err = p.IndexFile(ctx, "a.json"); !errors.Is(err, resourcefs.ErrNotReady) {
		t.Fatalf("claimed index adapter: %v", err)
	}
	if err = f.repo.WithTx(ctx, func(tx *Repository) error { return tx.DeletePack(ctx, "journal-pack") }); err != nil {
		t.Fatal("completed journal blocked deletion", err)
	}
	tableCount(t, f.db, "project_roots", 0)
	tableCount(t, f.db, "project_file_operations", 0)
	if err = CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}

func TestProjectFileJournalRejectsPathCaseAlias(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	_, p := f.files(t)
	ctx := context.Background()
	first, err := p.Save(ctx, "create", "a.json", "", []byte("old"))
	if err != nil {
		t.Fatal(err)
	}
	op := resourcefs.WriteOperation{ID: "alias", Path: "A.json", Before: first.Revision, After: projectFingerprint("new"), Temp: ".A.json.resourcefs-00000000000000000000000000000000.tmp", Backup: ".A.json.resourcefs-00000000000000000000000000000000.bak", Size: 3, Mode: 0644}
	if err = f.journal.Prepare(ctx, "instance", op); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("case alias created second entry: %v", err)
	}
	tableCount(t, f.db, "project_file_operations", 1)
}

func TestProjectFileJournalRejectsImportedCaseAliasBeforeReplacement(t *testing.T) {
	for _, name := range []string{"A.json", "Ä.json"} {
		t.Run(name, func(t *testing.T) {
			f := newProjectJournalFixture(t, true)
			ctx := context.Background()
			if err := f.repo.RegisterPackAsset(ctx, PackAssetRecord{ID: "import", PackID: "journal-pack", Kind: "runtime", Name: "Existing", LogicalPath: name, File: PackScopedFile{ID: "bytes", SHA256: projectFingerprint("old"), SizeBytes: 3, Verified: true}, CreatedAt: 1}); err != nil {
				t.Fatal(err)
			}
			alias := strings.ToLower(name)
			op := resourcefs.WriteOperation{ID: "alias", Path: alias, Before: projectFingerprint("old"), After: projectFingerprint("new"), Temp: "." + alias + ".resourcefs-00000000000000000000000000000000.tmp", Backup: "." + alias + ".resourcefs-00000000000000000000000000000000.bak", Size: 3, Mode: 0644}
			if err := f.journal.Prepare(ctx, "instance", op); !errors.Is(err, resourcefs.ErrConflict) {
				t.Fatalf("created second source for imported alias: %v", err)
			}
			tableCount(t, f.db, "project_file_operations", 0)
			tableCount(t, f.db, "pack_content_sources", 1)
		})
	}
}

func TestProjectFileJournalUpgradeFrom34PreservesExistingInputs(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "upgrade.db")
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
		if m.version > 34 {
			break
		}
		if err = applyMigration(db, m); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewRepository(db)
	ctx := context.Background()
	if err = repo.CreatePack(ctx, PackRecord{ID: "old", Name: "Existing", Status: "active", CreatedAt: 1, UpdatedAt: 1, LastEditedAt: 1}, PackVersionRecord{ID: "old-version", PackID: "old", Version: "1.0.0", Channel: "draft", Source: "manual", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err = repo.RegisterPackAsset(ctx, PackAssetRecord{ID: "source", PackID: "old", Kind: "runtime", Name: "Config", LogicalPath: "config/a.json", File: PackScopedFile{ID: "bytes", SHA256: projectFingerprint("old"), SizeBytes: 3, Verified: true}, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	tableCount(t, db, "project_roots", 0)
	tableCount(t, db, "source_inputs", 1)
	tableCount(t, db, "file_objects", 1)
	var version int
	if err = db.QueryRow(`SELECT max(version) FROM schema_migrations`).Scan(&version); err != nil || version != CurrentSchemaVersion {
		t.Fatalf("upgrade %d %v", version, err)
	}
	if err = CheckIntegrity(db); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	tableCount(t, db, "schema_migrations", CurrentSchemaVersion)
	tableCount(t, db, "source_inputs", 1)
}
