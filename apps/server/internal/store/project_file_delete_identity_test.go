package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Contract gap 8 (docs/active/api/project-files.md「已知缺口」第 8 条) is decided in favour of the
// promise the contract already publishes: a completed removal must stay answerable by the entry id it
// retired, otherwise 410 project_file_gone is unreachable and every deleted file degrades into 404.
// The tombstone row is the only record a finished delete leaves behind, so the identity travels onto it.

func TestCompletedDeleteRecordsTheRetiredEntryID(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	saved, err := p.Save(ctx, "gone-1", "a.json", "", []byte("retired"))
	if err != nil {
		t.Fatal(err)
	}
	minted := readEntryID(t, f.db, "instance", "a.json")
	op, err := root.PrepareDelete(ctx, "gone-op", "a.json", saved.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", op); err != nil {
		t.Fatal(err)
	}
	if err = p.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "project_file_entries", 0)
	if _, err = f.repo.ProjectFileEntryByID(ctx, "journal-pack", "instance", minted); !errors.Is(err, ErrProjectFileEntryNotFound) {
		t.Fatalf("live entry lookup after the removal = %v, want ErrProjectFileEntryNotFound", err)
	}
	gone, found, err := f.repo.ProjectFileGoneByEntryID(ctx, "journal-pack", "instance", minted)
	if err != nil || !found {
		t.Fatalf("tombstone by retired id = found %v, %+v: 410 needs this row to exist", found, err)
	}
	if gone.EntryID != minted || gone.Path != "a.json" || gone.Revision != saved.Revision || gone.OperationID != "gone-op" {
		t.Fatalf("tombstone = %+v, want the path, content version and intent of the removed entry %q", gone, minted)
	}
	if gone.Size != int64(len("retired")) || gone.CompletedAt <= 0 {
		t.Fatalf("tombstone size=%d completed_at=%d, want the removed byte count and a completion stamp", gone.Size, gone.CompletedAt)
	}
}

// A row registered before the minting landed has no identity to retire. The tombstone must stay silent
// rather than invent one: an id nobody ever handed out cannot be reported as gone.
func TestTombstoneOfAnUnregisteredEntryRecordsNoIdentity(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	saved, err := p.Save(ctx, "silent-1", "a.json", "", []byte("silent"))
	if err != nil {
		t.Fatal(err)
	}
	var fileID, sourceID string
	var mode, modifiedAt int64
	if err = f.db.QueryRow(`SELECT file_id,source_id,mode,modified_at FROM project_file_entries WHERE root_id='instance' AND path='a.json'`).Scan(&fileID, &sourceID, &mode, &modifiedAt); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`DELETE FROM project_file_entries WHERE root_id='instance' AND path='a.json'`); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`INSERT INTO project_file_entries(pack_id,root_id,path,path_key,file_id,source_id,mode,modified_at,updated_at) VALUES('journal-pack','instance','a.json','a.json',?,?,?,?,?)`,
		fileID, sourceID, mode, modifiedAt, modifiedAt); err != nil {
		t.Fatalf("re-registering the entry with no identity: %v", err)
	}
	if id := readEntryID(t, f.db, "instance", "a.json"); id != "" {
		t.Fatalf("entry_id=%q, want the pre-minting shape with no identity", id)
	}
	op, err := root.PrepareDelete(ctx, "silent-op", "a.json", saved.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", op); err != nil {
		t.Fatal(err)
	}
	if err = p.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	var silent sql.NullString
	if err = f.db.QueryRow(`SELECT entry_id FROM project_file_deletes WHERE id='silent-op'`).Scan(&silent); err != nil {
		t.Fatal(err)
	}
	if silent.Valid {
		t.Fatalf("tombstone entry_id=%q for an unregistered row, want NULL", silent.String)
	}
	if _, found, err := f.repo.ProjectFileGoneByEntryID(ctx, "journal-pack", "instance", projectFileEntryID("journal-pack", "instance", "a.json", saved.Revision)); err != nil || found {
		t.Fatalf("lookup of an id that was never minted = found %v, %v", found, err)
	}
}

// The completion statement writes the identity through COALESCE, so a replay of a finished removal
// keeps the value it already recorded and a rewrite to a different id is refused by the schema.
func TestTombstoneIdentityIsWrittenOnce(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	saved, err := p.Save(ctx, "once-1", "a.json", "", []byte("once"))
	if err != nil {
		t.Fatal(err)
	}
	minted := readEntryID(t, f.db, "instance", "a.json")
	op, err := root.PrepareDelete(ctx, "once-op", "a.json", saved.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.PrepareDelete(ctx, "instance", op); err != nil {
		t.Fatal(err)
	}
	if err = p.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE project_file_deletes SET entry_id=? WHERE id='once-op'`, projectFileEntryID("journal-pack", "instance", "a.json", strings.Repeat("0", 64))); err == nil || !strings.Contains(fmt.Sprint(err), "project file delete entry id immutable") {
		t.Fatalf("rewriting a retired identity = %v, want the immutable guard to abort it", err)
	}
	if _, err = f.db.Exec(`UPDATE project_file_deletes SET status='complete', completed_at=completed_at, entry_id=COALESCE(entry_id,'') WHERE id='once-op'`); err != nil {
		t.Fatalf("re-affirming the recorded identity = %v, want the write-once guard to allow the same value", err)
	}
	var keep string
	if err = f.db.QueryRow(`SELECT entry_id FROM project_file_deletes WHERE id='once-op'`).Scan(&keep); err != nil {
		t.Fatal(err)
	}
	if keep != minted {
		t.Fatalf("tombstone entry_id=%q want %q", keep, minted)
	}
}

// Deleting the same path twice with byte-identical content re-mints the SAME id, because the mint
// inputs are path plus the content version at first registration. Two tombstones then carry one id,
// which is why the lookup index cannot be unique and why the service must ask for a live entry first.
func TestIdenticalRecreationAfterDeleteReturnsTheSameEntryID(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	first, err := p.Save(ctx, "back-1", "a.json", "", []byte("same bytes"))
	if err != nil {
		t.Fatal(err)
	}
	before := readEntryID(t, f.db, "instance", "a.json")
	remove := func(id string) {
		t.Helper()
		op, err := root.PrepareDelete(ctx, id, "a.json", first.Revision)
		if err != nil {
			t.Fatal(err)
		}
		if err = f.journal.PrepareDelete(ctx, "instance", op); err != nil {
			t.Fatal(err)
		}
		if err = p.Recover(ctx); err != nil {
			t.Fatal(err)
		}
	}
	remove("back-del-1")
	if _, found, err := f.repo.ProjectFileGoneByEntryID(ctx, "journal-pack", "instance", before); err != nil || !found {
		t.Fatalf("first removal left no tombstone: found %v, %v", found, err)
	}
	again, err := p.Save(ctx, "back-2", "a.json", "", []byte("same bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if again.Revision != first.Revision {
		t.Fatalf("content version changed across an identical rewrite: %q then %q", first.Revision, again.Revision)
	}
	after := readEntryID(t, f.db, "instance", "a.json")
	if after != before {
		t.Fatalf("entry id went from %q to %q: a byte-identical re-creation is the same identity by the mint rule", before, after)
	}
	live, err := f.repo.ProjectFileEntryByID(ctx, "journal-pack", "instance", after)
	if err != nil || live.Path != "a.json" {
		t.Fatalf("resurrected entry lookup = %+v, %v", live, err)
	}
	remove("back-del-2")
	var rows int
	if err = f.db.QueryRow(`SELECT count(*) FROM project_file_deletes WHERE entry_id=?`, after).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 2 {
		t.Fatalf("tombstones carrying one retired id = %d, want 2: a UNIQUE index here would refuse a lawful second removal", rows)
	}
	gone, found, err := f.repo.ProjectFileGoneByEntryID(ctx, "journal-pack", "instance", after)
	if err != nil || !found || gone.OperationID != "back-del-2" {
		t.Fatalf("newest tombstone = %+v found %v, %v: the lookup must report the latest removal", gone, found, err)
	}
}
