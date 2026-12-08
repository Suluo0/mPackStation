package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// A prepared intent is the durable window a startup sweep exists for: each kind below is
// persisted through its own journal call and nothing else, so the disk still shows exactly
// what the caller described and recovery has a real decision left to make.
func seedPreparedIntents(t *testing.T, f *projectJournalFixture, root *resourcefs.Root, p *resourcefs.Project) {
	t.Helper()
	ctx := context.Background()
	for _, name := range []string{"a.json", "d.json"} {
		if _, err := p.Save(ctx, "seed-"+name, name, "", []byte("durable")); err != nil {
			t.Fatal(err)
		}
	}
	write, err := root.PrepareWrite(ctx, "wr-1", "b.json", "", []byte("queued"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.Prepare(ctx, "instance", write); err != nil {
		t.Fatal(err)
	}
	moved, err := root.PrepareRename(ctx, "rn-1", "a.json", "c.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.PrepareRename(ctx, "instance", moved); err != nil {
		t.Fatal(err)
	}
	removed, err := root.PrepareDelete(ctx, "del-1", "d.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", removed); err != nil {
		t.Fatal(err)
	}
}

func TestUnfinishedProjectFileRootsCountsEachIntentKind(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	seedPreparedIntents(t, f, root, p)
	ctx := context.Background()
	roots, err := f.repo.UnfinishedProjectFileRoots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 1 {
		t.Fatalf("roots = %+v", roots)
	}
	got := roots[0]
	if got.PackID != "journal-pack" || got.RootID != "instance" || got.Writes != 1 || got.Renames != 1 || got.Deletes != 1 {
		t.Fatalf("unfinished root = %+v", got)
	}
	// Replaying every intent must take the root out of the report: a sweep that kept listing
	// a repaired root would block its writes forever.
	if err = p.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	roots, err = f.repo.UnfinishedProjectFileRoots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 0 {
		t.Fatalf("recovered root still reported unfinished: %+v", roots)
	}
	tableCount(t, f.db, "project_file_operations", 3)
	tableCount(t, f.db, "project_file_renames", 1)
	tableCount(t, f.db, "project_file_deletes", 1)
}

func TestProjectFileRecoveryStatusGatesEveryPrepareKind(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	if _, err := p.Save(ctx, "seed", "a.json", "", []byte("durable")); err != nil {
		t.Fatal(err)
	}
	// One intent is left unacknowledged on purpose: the gate must never be the thing that
	// makes it impossible to finish, because the replay only reads and acknowledges.
	removed, err := root.PrepareDelete(ctx, "del-1", "a.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", removed); err != nil {
		t.Fatal(err)
	}
	write, err := root.PrepareWrite(ctx, "wr-2", "n.json", "", []byte("later"))
	if err != nil {
		t.Fatal(err)
	}
	moved, err := root.PrepareRename(ctx, "rn-2", "a.json", "c.json", "")
	if err != nil {
		t.Fatal(err)
	}

	if err = f.repo.SetProjectFileRecovery(ctx, ProjectFileRecoveryRecord{PackID: "journal-pack", RootID: "instance", Status: "reconciling", Deletes: 1, StartedAt: 10, UpdatedAt: 10}); err != nil {
		t.Fatal(err)
	}
	// Reconciling is in-flight lifecycle state, not a verdict. The gate runs ahead of the
	// per-path guard, so each kind reports the recovery rather than a phantom conflict.
	if err = f.journal.Prepare(ctx, "instance", write); !errors.Is(err, ErrProjectFileRecoveryRequired) {
		t.Fatalf("write admitted during recovery: %v", err)
	}
	if err = f.journal.PrepareRename(ctx, "instance", moved); !errors.Is(err, ErrProjectFileRecoveryRequired) {
		t.Fatalf("move admitted during recovery: %v", err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", removed); !errors.Is(err, ErrProjectFileRecoveryRequired) {
		t.Fatalf("removal admitted during recovery: %v", err)
	}
	if _, err = f.journal.Pending(ctx, "instance"); err != nil {
		t.Fatalf("pending writes unreadable during recovery: %v", err)
	}
	if _, err = f.journal.PendingRenames(ctx, "instance"); err != nil {
		t.Fatalf("pending moves unreadable during recovery: %v", err)
	}
	if _, err = f.journal.PendingDeletes(ctx, "instance"); err != nil {
		t.Fatalf("pending removals unreadable during recovery: %v", err)
	}
	if err = p.Recover(ctx); err != nil {
		t.Fatalf("recovery gated by its own status row: %v", err)
	}
	tableCount(t, f.db, "project_file_entries", 0)

	if err = f.repo.SetProjectFileRecovery(ctx, ProjectFileRecoveryRecord{PackID: "journal-pack", RootID: "instance", Status: "blocked", Reason: "external_conflict", Detail: "two copies of x.json", Deletes: 1, StartedAt: 10, UpdatedAt: 20}); err != nil {
		t.Fatal(err)
	}
	if err = f.journal.Prepare(ctx, "instance", write); !errors.Is(err, resourcefs.ErrRecoveryConflict) {
		t.Fatalf("write admitted on a blocked root: %v", err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", removed); !errors.Is(err, resourcefs.ErrRecoveryConflict) {
		t.Fatalf("removal admitted on a blocked root: %v", err)
	}
	// A cleared verdict re-admits work, and the row stays as the record of what happened.
	if err = f.repo.SetProjectFileRecovery(ctx, ProjectFileRecoveryRecord{PackID: "journal-pack", RootID: "instance", Status: "clear", Deletes: 1, Applied: 1, StartedAt: 10, UpdatedAt: 30}); err != nil {
		t.Fatal(err)
	}
	if err = f.journal.Prepare(ctx, "instance", write); err != nil {
		t.Fatalf("write refused after recovery cleared: %v", err)
	}
	record, found, err := f.repo.ProjectFileRecovery(ctx, "journal-pack", "instance")
	if err != nil || !found || record.Status != "clear" || record.Deletes != 1 || record.Applied != 1 || record.UpdatedAt != 30 {
		t.Fatalf("recovery record = %+v/%v: %v", record, found, err)
	}
}

func TestProjectFileRecoveryTableRejectsImpossibleStates(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	cases := []struct {
		name                     string
		status, reason, detail   string
		writes, renames, deletes int
		applied                  int
		want                     string
	}{
		{"unknown status", "pending", "", "", 0, 0, 0, 0, "project_file_recovery_status"},
		{"blocked without a reason", "blocked", "", "", 0, 0, 0, 0, "project_file_recovery_reason"},
		{"cleared with a reason", "clear", "external_conflict", "", 0, 0, 0, 0, "project_file_recovery_reason"},
		{"detail on a non-blocked row", "clear", "", "stray text", 0, 0, 0, 0, "project_file_recovery_detail"},
		{"oversized detail", "blocked", "external_conflict", strings.Repeat("x", 513), 0, 0, 0, 0, "project_file_recovery_detail"},
		{"negative writes", "reconciling", "", "", -1, 0, 0, 0, "project_file_recovery_writes"},
		{"negative renames", "reconciling", "", "", 0, -1, 0, 0, "project_file_recovery_renames"},
		{"negative deletes", "reconciling", "", "", 0, 0, -1, 0, "project_file_recovery_deletes"},
		{"applied above what was unfinished", "clear", "", "", 1, 0, 0, 2, "project_file_recovery_applied"},
		{"reconciling with a verdict", "reconciling", "", "", 1, 0, 0, 1, "project_file_recovery_applied"},
	}
	for _, c := range cases {
		err := f.repo.SetProjectFileRecovery(ctx, ProjectFileRecoveryRecord{PackID: "journal-pack", RootID: "instance", Status: c.status, Reason: c.reason, Detail: c.detail, Writes: c.writes, Renames: c.renames, Deletes: c.deletes, Applied: c.applied, StartedAt: 1, UpdatedAt: 1})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: %v", c.name, err)
		}
	}
	// One row per root: a later verdict replaces it instead of stacking a second authority
	// over the same directory.
	if err := f.repo.SetProjectFileRecovery(ctx, ProjectFileRecoveryRecord{PackID: "journal-pack", RootID: "instance", Status: "reconciling", Writes: 2, StartedAt: 5, UpdatedAt: 5}); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "project_file_recovery", 1)
	if _, _, err := f.repo.ProjectFileRecovery(ctx, "journal-pack", "instance"); err != nil {
		t.Fatal(err)
	}
	// A root that was never bound has no lifecycle to report.
	err := f.repo.SetProjectFileRecovery(ctx, ProjectFileRecoveryRecord{PackID: "journal-pack", RootID: "elsewhere", Status: "clear", StartedAt: 1, UpdatedAt: 1})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "constraint") {
		t.Fatalf("recovery recorded for an unbound root: %v", err)
	}
}

func TestProjectFileRecoveryBlockedRowCannotVanishWhileIntentsPend(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	seedPreparedIntents(t, f, root, p)
	ctx := context.Background()
	if err := f.repo.SetProjectFileRecovery(ctx, ProjectFileRecoveryRecord{PackID: "journal-pack", RootID: "instance", Status: "blocked", Reason: "external_conflict", Detail: "unresolvable x", Writes: 1, Renames: 1, Deletes: 1, StartedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	// Erasing the verdict is not a resolution: the write, move and removal intents would go
	// back to admitting new work over a disk this store can no longer explain.
	if _, err := f.db.Exec(`DELETE FROM project_file_recovery WHERE pack_id='journal-pack' AND root_id='instance'`); err == nil {
		t.Fatal("a blocked verdict disappeared over unfinished intents")
	} else if !strings.Contains(err.Error(), "project file recovery blocked") {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`DELETE FROM project_roots WHERE pack_id='journal-pack' AND id='instance'`); err == nil {
		t.Fatal("a root with unfinished intents and a blocked verdict was removable")
	}
	// Once nothing pends, the verdict is history and can be collected with the root.
	if err := p.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.SetProjectFileRecovery(ctx, ProjectFileRecoveryRecord{PackID: "journal-pack", RootID: "instance", Status: "clear", Writes: 1, Renames: 1, Deletes: 1, Applied: 3, StartedAt: 1, UpdatedAt: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`DELETE FROM project_file_recovery WHERE pack_id='journal-pack' AND root_id='instance'`); err != nil {
		t.Fatalf("a cleared verdict could not be collected: %v", err)
	}
	tableCount(t, f.db, "project_file_recovery", 0)
}

// bindExtraProjectRoot adds a pack with its own instance directory and root, because one pack
// cannot hold two roots for the same directory and the sweep's scope is about which roots carry
// a verdict, not which pack they belong to.
func bindExtraProjectRoot(t *testing.T, f *projectJournalFixture, packID string) {
	t.Helper()
	ctx := context.Background()
	directory := t.TempDir()
	if err := f.repo.CreatePack(ctx, PackRecord{ID: packID, Name: packID, Status: "active", CreatedAt: 1, UpdatedAt: 1, LastEditedAt: 1}, PackVersionRecord{ID: packID + "-version", PackID: packID, Version: "1.0.0", Channel: "draft", Source: "manual", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.SetPackInstanceDir(ctx, packID, directory); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.RegisterProjectRoot(ctx, ProjectRootRecord{PackID: packID, ID: "instance", Directory: directory, Writable: true, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
}

func TestUnresolvedProjectFileRecoveriesListsEveryVerdictThatStillRefusesItsRoot(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	bindExtraProjectRoot(t, f, "recovery-a")
	bindExtraProjectRoot(t, f, "recovery-b")
	cases := []struct {
		pack, status, reason string
		writes               int
	}{
		{"journal-pack", "reconciling", "", 1},
		{"recovery-a", "blocked", "external_conflict", 0},
		{"recovery-b", "clear", "", 2},
	}
	for i, c := range cases {
		if err := f.repo.SetProjectFileRecovery(ctx, ProjectFileRecoveryRecord{PackID: c.pack, RootID: "instance", Status: c.status, Reason: c.reason, Detail: c.reason, Writes: c.writes, StartedAt: int64(i), UpdatedAt: int64(i)}); err != nil {
			t.Fatal(err)
		}
	}
	// The sweep's scope is the intents it can replay plus the verdicts that still refuse a
	// root. A cleared verdict is history and must not be re-opened on every start.
	verdicts, err := f.repo.UnresolvedProjectFileRecoveries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(verdicts) != 2 {
		t.Fatalf("unresolved verdicts = %+v", verdicts)
	}
	if verdicts[0].PackID != "journal-pack" || verdicts[0].Status != "reconciling" || verdicts[0].Writes != 1 {
		t.Fatalf("pass in progress = %+v", verdicts[0])
	}
	if verdicts[1].PackID != "recovery-a" || verdicts[1].Status != "blocked" || verdicts[1].Reason != "external_conflict" {
		t.Fatalf("unsettled conflict = %+v", verdicts[1])
	}
}

func TestProjectFileRecoveryUpgradeFrom41LeavesSavesAdmissible(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "upgrade41.db")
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
		if m.version > 41 {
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
	openedRoot, err := resourcefs.OpenRoot(directory, resourcefs.Options{Writable: true, MaxFileBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	before, err := resourcefs.NewFileProject("instance", openedRoot, journal)
	if err != nil {
		t.Fatal(err)
	}
	seedLegacyProjectFile(t, db, directory, "older", "instance", "a.json", "durable")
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
	tableCount(t, db, "project_file_recovery", 0)
	var version int
	if err = db.QueryRow(`SELECT max(version) FROM schema_migrations`).Scan(&version); err != nil || version != CurrentSchemaVersion {
		t.Fatalf("schema version %d: %v", version, err)
	}
	if err = CheckIntegrity(db); err != nil {
		t.Fatal(err)
	}
	// A root the sweep never reported is not a root under suspicion: the upgrade must leave
	// existing data writable instead of parking every pack behind a recovery that is missing.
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
	if _, err = after.Save(ctx, "post-upgrade", "b.json", "", []byte("after upgrade")); err != nil {
		t.Fatalf("save refused after the upgrade: %v", err)
	}
	roots, err := repo.UnfinishedProjectFileRoots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 0 {
		t.Fatalf("a finished save reported as unfinished: %+v", roots)
	}
	if err = after.Close(); err != nil {
		t.Fatal(err)
	}
}
