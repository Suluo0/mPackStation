package service

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/store"
)

// bindProjectPack gives a test the same handle the host builds at startup: one pack, one
// explicitly bound instance directory, and the raw file root alongside it so an intent can be
// left durably prepared exactly as a process that died between staging and acknowledgement
// would have left it.
func bindProjectPack(t *testing.T, a *API, name string) (packID, rootID, directory string, root *resourcefs.Root, p *resourcefs.Project) {
	t.Helper()
	ctx := context.Background()
	pack, err := a.CreatePack(ctx, CreatePackInput{Name: name, MCVersion: "1.20.1", Loader: "fabric", LoaderVersion: "0.15"}, "recovery-test")
	if err != nil {
		t.Fatal(err)
	}
	directory = t.TempDir()
	if err = a.repo.SetPackInstanceDir(ctx, pack.ID, directory); err != nil {
		t.Fatal(err)
	}
	rootID = projectRootID(pack.ID)
	root, p, err = a.openBoundProject(ctx, pack.ID, rootID, directory, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return pack.ID, rootID, directory, root, p
}

func preparedProjectIntents(t *testing.T, db *sql.DB) [3]int {
	t.Helper()
	var got [3]int
	for i, q := range []string{`SELECT count(*) FROM project_file_operations WHERE status='prepared'`, `SELECT count(*) FROM project_file_renames WHERE status='prepared'`, `SELECT count(*) FROM project_file_deletes WHERE status='prepared'`} {
		if err := db.QueryRow(q).Scan(&got[i]); err != nil {
			t.Fatal(err)
		}
	}
	return got
}

func readProjectFile(t *testing.T, directory, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(directory, name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(data)
}

func assertProjectFileAbsent(t *testing.T, directory, name string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(directory, name)); !os.IsNotExist(err) {
		t.Fatalf("%s still present: %v", name, err)
	}
}

// leaveCrashIntent persists one write, one move and one removal without applying any of
// them, then closes the handle. The disk keeps the pre-operation shape and only the durable
// intents say what was meant.
func leaveCrashIntent(t *testing.T, a *API, packID, rootID string, root *resourcefs.Root, p *resourcefs.Project) {
	t.Helper()
	ctx := context.Background()
	for _, name := range []string{"a.json", "d.json"} {
		if _, err := p.Save(ctx, "seed-"+name, name, "", []byte("durable")); err != nil {
			t.Fatal(err)
		}
	}
	journal, err := store.NewProjectFileJournal(a.repo, packID, rootID, a.now)
	if err != nil {
		t.Fatal(err)
	}
	write, err := root.PrepareWrite(ctx, "wr-1", "b.json", "", []byte("queued"))
	if err != nil {
		t.Fatal(err)
	}
	if err = journal.Prepare(ctx, rootID, write); err != nil {
		t.Fatal(err)
	}
	moved, err := root.PrepareRename(ctx, "rn-1", "a.json", "c.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = journal.PrepareRename(ctx, rootID, moved); err != nil {
		t.Fatal(err)
	}
	removed, err := root.PrepareDelete(ctx, "del-1", "d.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = journal.PrepareDelete(ctx, rootID, removed); err != nil {
		t.Fatal(err)
	}
}

func TestRecoverProjectFilesReplaysCrashedWriteMoveAndRemoval(t *testing.T) {
	db, a, _, _ := newP7Fixture(t)
	defer db.Close()
	ctx := context.Background()
	packID, rootID, directory, root, p := bindProjectPack(t, a, "replay")
	leaveCrashIntent(t, a, packID, rootID, root, p)
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if got := preparedProjectIntents(t, db); got != [3]int{1, 1, 1} {
		t.Fatalf("intents before the sweep = %v", got)
	}
	reports, err := a.RecoverProjectFiles(ctx)
	if err != nil {
		t.Fatalf("sweep failed: %v", err)
	}
	if len(reports) != 1 {
		t.Fatalf("reports = %+v", reports)
	}
	got := reports[0]
	if got.PackID != packID || got.RootID != rootID || got.Status != "clear" || got.Reason != "" || got.Detail != "" || got.Writes != 1 || got.Renames != 1 || got.Deletes != 1 || got.Applied != 3 {
		t.Fatalf("report = %+v", got)
	}
	// Every kind lands: the staged bytes become the file, the move relocates the content the
	// index already knew, and the removal takes its file out of the project's sight.
	if read := readProjectFile(t, directory, "b.json"); read != "queued" {
		t.Fatalf("replayed write = %q", read)
	}
	if read := readProjectFile(t, directory, "c.json"); read != "durable" {
		t.Fatalf("replayed move = %q", read)
	}
	assertProjectFileAbsent(t, directory, "a.json")
	assertProjectFileAbsent(t, directory, "d.json")
	if left := preparedProjectIntents(t, db); left != [3]int{} {
		t.Fatalf("intents survived the sweep: %v", left)
	}
	record, found, err := a.repo.ProjectFileRecovery(ctx, packID, rootID)
	if err != nil || !found || record.Status != "clear" || record.Applied != 3 {
		t.Fatalf("persisted verdict = %+v/%v: %v", record, found, err)
	}
	// A cleared verdict is what re-admits work: the same save path that was refused while the
	// sweep held the root now succeeds.
	p2, err := a.OpenProjectFiles(ctx, packID)
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()
	if _, err = p2.Save(ctx, "after-recovery", "e.json", "", []byte("admitted")); err != nil {
		t.Fatalf("write refused after recovery cleared: %v", err)
	}
}

func TestRecoverProjectFilesBlockedOnExternalConflictUntilResolved(t *testing.T) {
	db, a, _, _ := newP7Fixture(t)
	defer db.Close()
	ctx := context.Background()
	packID, rootID, directory, root, p := bindProjectPack(t, a, "conflict")
	if _, err := p.Save(ctx, "seed", "a.json", "", []byte("moved content")); err != nil {
		t.Fatal(err)
	}
	journal, err := store.NewProjectFileJournal(a.repo, packID, rootID, a.now)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := root.PrepareRename(ctx, "rn-1", "a.json", "c.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = journal.PrepareRename(ctx, rootID, moved); err != nil {
		t.Fatal(err)
	}
	// Something outside this process put different bytes at the destination. Neither the
	// intent nor the disk can be believed alone, so the sweep must decide, not guess.
	if err = os.WriteFile(filepath.Join(directory, "c.json"), []byte("foreign"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = p.Close(); err != nil {
		t.Fatal(err)
	}
	reports, err := a.RecoverProjectFiles(ctx)
	if err != nil {
		t.Fatalf("a conflicted root failed the sweep: %v", err)
	}
	if len(reports) != 1 {
		t.Fatalf("reports = %+v", reports)
	}
	got := reports[0]
	if got.Status != "blocked" || got.Reason != "external_conflict" || got.Detail == "" || len(got.Detail) > 512 || got.Renames != 1 || got.Applied != 0 {
		t.Fatalf("report = %+v", got)
	}
	if read := readProjectFile(t, directory, "c.json"); read != "foreign" {
		t.Fatalf("the sweep overwrote the external file: %q", read)
	}
	// The intent stays exactly where it was: blocked is a status, not a retry loop or a
	// discard, and the pending list is still readable so whoever resolves it can see the work.
	if left := preparedProjectIntents(t, db); left != [3]int{0, 1, 0} {
		t.Fatalf("intents after the conflict = %v", left)
	}
	p2, err := a.OpenProjectFiles(ctx, packID)
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()
	if _, err = p2.Save(ctx, "while-blocked", "n.json", "", []byte("later")); !errors.Is(err, resourcefs.ErrRecoveryConflict) {
		t.Fatalf("new work admitted on a blocked root: %v", err)
	}
	// Resolution is an ordinary re-run: once the destination is free the move replays and the
	// root reports clear, with the earlier conflict no longer blamed.
	if err = os.Remove(filepath.Join(directory, "c.json")); err != nil {
		t.Fatal(err)
	}
	reports, err = a.RecoverProjectFiles(ctx)
	if err != nil {
		t.Fatalf("recovery after resolution failed: %v", err)
	}
	if len(reports) != 1 || reports[0].Status != "clear" || reports[0].Reason != "" || reports[0].Detail != "" || reports[0].Applied != 1 {
		t.Fatalf("report after resolution = %+v", reports)
	}
	if read := readProjectFile(t, directory, "c.json"); read != "moved content" {
		t.Fatalf("resolved move = %q", read)
	}
	assertProjectFileAbsent(t, directory, "a.json")
	if _, err = p2.Save(ctx, "after-resolution", "n.json", "", []byte("later")); err != nil {
		t.Fatalf("write refused after the conflict was resolved: %v", err)
	}
	record, found, err := a.repo.ProjectFileRecovery(ctx, packID, rootID)
	if err != nil || !found || record.Status != "clear" {
		t.Fatalf("verdict after resolution = %+v/%v: %v", record, found, err)
	}
}

// A verdict must never outlive the work it was written for. A pass that settled every intent
// but could not record its result leaves a root marked reconciling, and a root listed only by
// its intents would then never be revisited: its directory would refuse writes forever.
func TestRecoverProjectFilesRevisitsRootsStillUnderAVerdict(t *testing.T) {
	db, a, _, _ := newP7Fixture(t)
	defer db.Close()
	ctx := context.Background()
	stuckPack, stuckRoot, _, _, stuck := bindProjectPack(t, a, "stuck-pass")
	blockedPack, blockedRoot, _, _, blocked := bindProjectPack(t, a, "settled-conflict")
	var err error
	if err = a.repo.SetProjectFileRecovery(ctx, store.ProjectFileRecoveryRecord{PackID: stuckPack, RootID: stuckRoot, Status: "reconciling", StartedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err = a.repo.SetProjectFileRecovery(ctx, store.ProjectFileRecoveryRecord{PackID: blockedPack, RootID: blockedRoot, Status: "blocked", Reason: "external_conflict", Detail: "long settled", Writes: 1, StartedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := stuck.Save(ctx, "while-reconciling", "a.json", "", []byte("refused")); !errors.Is(err, store.ErrProjectFileRecoveryRequired) {
		t.Fatalf("new work admitted under a pass in progress: %v", err)
	}
	if _, err := blocked.Save(ctx, "while-blocked", "a.json", "", []byte("refused")); !errors.Is(err, resourcefs.ErrRecoveryConflict) {
		t.Fatalf("new work admitted under an unsettled conflict: %v", err)
	}
	reports, err := a.RecoverProjectFiles(ctx)
	if err != nil {
		t.Fatalf("sweep failed: %v", err)
	}
	if len(reports) != 2 {
		t.Fatalf("reports = %+v", reports)
	}
	for _, report := range reports {
		if report.Status != "clear" || report.Reason != "" || report.Detail != "" || report.Writes != 0 || report.Applied != 0 {
			t.Fatalf("report for a root with nothing left to replay = %+v", report)
		}
	}
	if _, found, err := a.repo.ProjectFileRecovery(ctx, blockedPack, blockedRoot); err != nil || !found {
		t.Fatalf("settled conflict lost its verdict: found=%v err=%v", found, err)
	}
	if _, err := stuck.Save(ctx, "after-pass", "b.json", "", []byte("admitted")); err != nil {
		t.Fatalf("write refused once the stale pass was reconciled: %v", err)
	}
	if _, err := blocked.Save(ctx, "after-conflict", "b.json", "", []byte("admitted")); err != nil {
		t.Fatalf("write refused once the settled conflict was reconciled: %v", err)
	}
}

// A root the sweep never had to reconcile must keep admitting work without a row: an upgrade
// that wrote a verdict for every pack would lock out every existing project directory.
func TestRecoverProjectFilesLeavesQuietRootsUnreported(t *testing.T) {
	db, a, _, _ := newP7Fixture(t)
	defer db.Close()
	ctx := context.Background()
	packID, rootID, _, _, p := bindProjectPack(t, a, "quiet")
	if _, err := p.Save(ctx, "seed", "a.json", "", []byte("durable")); err != nil {
		t.Fatal(err)
	}
	reports, err := a.RecoverProjectFiles(ctx)
	if err != nil {
		t.Fatalf("sweep failed: %v", err)
	}
	if len(reports) != 0 {
		t.Fatalf("a root with nothing unfinished reported %+v", reports)
	}
	if _, found, err := a.repo.ProjectFileRecovery(ctx, packID, rootID); err != nil || found {
		t.Fatalf("quiet root got a verdict: found=%v err=%v", found, err)
	}
	if _, err = p.Save(ctx, "still-open", "b.json", "", []byte("admitted")); err != nil {
		t.Fatalf("write refused on a root the sweep never reported: %v", err)
	}
}

// One unopenable disk must not stop the sweep: the entry point reports it as an
// infrastructure verdict and still reconciles every other project root in the same pass.
func TestRecoverProjectFilesContinuesPastARootItCannotOpen(t *testing.T) {
	db, a, _, _ := newP7Fixture(t)
	defer db.Close()
	ctx := context.Background()
	lostPack, lostRootID, lostDirectory, lostHandle, lostProject := bindProjectPack(t, a, "lost-disk")
	keptPack, keptRootID, keptDirectory, keptHandle, keptProject := bindProjectPack(t, a, "kept-disk")
	for _, pair := range []struct {
		packID, rootID string
		root           *resourcefs.Root
		project        *resourcefs.Project
	}{{lostPack, lostRootID, lostHandle, lostProject}, {keptPack, keptRootID, keptHandle, keptProject}} {
		write, err := pair.root.PrepareWrite(ctx, "orphan-"+pair.packID, "b.json", "", []byte("queued"))
		if err != nil {
			t.Fatal(err)
		}
		journal, err := store.NewProjectFileJournal(a.repo, pair.packID, pair.rootID, a.now)
		if err != nil {
			t.Fatal(err)
		}
		if err = journal.Prepare(ctx, pair.rootID, write); err != nil {
			t.Fatal(err)
		}
		if err = pair.project.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(lostDirectory); err != nil {
		t.Fatalf("remove lost project directory: %v", err)
	}
	reports, err := a.RecoverProjectFiles(ctx)
	if err != nil {
		t.Fatalf("sweep failed: %v", err)
	}
	byRoot := map[string]ProjectFileRecoveryReport{}
	for _, r := range reports {
		byRoot[r.PackID] = r
	}
	if len(reports) != 2 {
		t.Fatalf("reports = %+v", reports)
	}
	lostReport := byRoot[lostPack]
	if lostReport.Status != "blocked" || lostReport.Reason != "infrastructure_error" || lostReport.Detail == "" || lostReport.Writes != 1 || lostReport.Applied != 0 {
		t.Fatalf("lost disk report = %+v", lostReport)
	}
	keptReport := byRoot[keptPack]
	if keptReport.Status != "clear" || keptReport.Applied != 1 || keptReport.RootID != keptRootID {
		t.Fatalf("healthy root report = %+v", keptReport)
	}
	if read := readProjectFile(t, keptDirectory, "b.json"); read != "queued" {
		t.Fatalf("the root behind an unreachable neighbour was not replayed: %q", read)
	}
	// The lost root keeps its intent and stays refused: a disk this process cannot open is a
	// verdict to report, not work to drop.
	if left := preparedProjectIntents(t, db); left[0] != 1 {
		t.Fatalf("prepared intents after the sweep = %v", left)
	}
	p2, err := a.OpenProjectFiles(ctx, keptPack)
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()
	if _, err = p2.Save(ctx, "kept-after", "c.json", "", []byte("admitted")); err != nil {
		t.Fatalf("write refused on the root that recovered: %v", err)
	}
}
