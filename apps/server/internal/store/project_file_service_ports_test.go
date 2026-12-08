package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// These three ports exist because docs/active/api/project-files.md puts the facts they return in the
// response bodies and in one error code, and a host that cannot read them cannot answer the request:
// the entry object is 同构 between a list row and the metadata endpoint, so metadata owes the caller the
// same size a listing already gave it; the change-sequence item carries a createdAt; and 409
// project_file_operation_pending has to be named from a per-path unfinished-intent count rather than
// inferred from an unlabelled resourcefs.ErrConflict that the same call also returns for a byte drift.

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestEntryLookupReportsSizeAlongsideRevision(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	body := []byte(`{"a":1,"b":2,"c":3,"d":4,"e":5}`)
	_, p := f.files(t)
	saved, err := p.Save(ctx, "size-1", "config.json", "", body)
	if err != nil {
		t.Fatal(err)
	}
	minted := readEntryID(t, f.db, "instance", "config.json")
	e, err := f.repo.ProjectFileEntryByID(ctx, "journal-pack", "instance", minted)
	if err != nil {
		t.Fatal(err)
	}
	if e.Size != int64(len(body)) || e.Revision != saved.Revision || e.Revision != sha256Hex(body) {
		t.Fatalf("entry=%+v want size=%d revision=%s", e, len(body), sha256Hex(body))
	}
	if e.ModifiedAt <= 0 {
		t.Fatalf("entry=%+v carries no modification time", e)
	}
	byPath, _, err := f.repo.ProjectFileIdentitiesByPaths(ctx, "journal-pack", "instance", []string{"config.json"})
	if err != nil {
		t.Fatal(err)
	}
	shared, ok := byPath["config.json"]
	if !ok {
		t.Fatalf("the listed page lost the row: %+v", byPath)
	}
	if shared.Size != e.Size || shared.Revision != e.Revision || shared.EntryID != e.EntryID {
		t.Fatalf("page row %+v differs from id row %+v: one column list must answer both", shared, e)
	}
}

func TestChangeSequenceReaderReportsCreatedAt(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	body := []byte("hello")
	_, p := f.files(t)
	if _, err := p.Save(ctx, "clock-1", "a.txt", "", body); err != nil {
		t.Fatal(err)
	}
	changes, err := f.repo.ListProjectFileChanges(ctx, "journal-pack", 0, 60)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 {
		t.Fatalf("changes=%+v want one row", changes)
	}
	// The fixture journal's clock is fixed at 1234 ms, so the row's own timestamp is a checkable fact
	// rather than "some recent time".
	if changes[0].CreatedAt != 1234 {
		t.Fatalf("created_at=%d want 1234, the clock this fixture writes with", changes[0].CreatedAt)
	}
	if changes[0].OperationID != "clock-1" || changes[0].Path != "a.txt" || changes[0].Revision != sha256Hex(body) || changes[0].Status != "pending" {
		t.Fatalf("change=%+v does not describe the save that produced it", changes[0])
	}
}

func TestUnfinishedPathsOnCountsEitherEndOfAPath(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	root, p := f.files(t)

	if n, err := f.journal.UnfinishedPathsOn(ctx, "instance", "a.json", ""); err != nil || n != 0 {
		t.Fatalf("idle path reports unfinished=%d err=%v", n, err)
	}
	// A staged write whose acknowledgement never arrived is exactly the state that makes a second
	// request on the same path unperformable, and it is the state 409 has to name.
	staged, err := root.PrepareWrite(ctx, "busy-1", "a.json", "", []byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.Prepare(ctx, "instance", staged); err != nil {
		t.Fatal(err)
	}
	if n, err := f.journal.UnfinishedPathsOn(ctx, "instance", "a.json", ""); err != nil || n != 1 {
		t.Fatalf("prepared write reports unfinished=%d err=%v want 1", n, err)
	}
	if n, err := f.journal.UnfinishedPathsOn(ctx, "instance", "a.json", "elsewhere.json"); err != nil || n != 1 {
		t.Fatalf("the other end of a request is not consulted: unfinished=%d err=%v", n, err)
	}
	applied, err := root.ApplyWrite(ctx, staged)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.Complete(ctx, "instance", staged, applied); err != nil {
		t.Fatal(err)
	}
	if n, err := f.journal.UnfinishedPathsOn(ctx, "instance", "a.json", ""); err != nil || n != 0 {
		t.Fatalf("a completed intent still holds the path: unfinished=%d err=%v", n, err)
	}

	// A move occupies both ends until it is acknowledged, so a request that touches either one is busy.
	if _, err = p.Save(ctx, "busy-2", "b.json", "", []byte("second")); err != nil {
		t.Fatal(err)
	}
	source, err := p.Inspect(ctx, "b.json", "")
	if err != nil {
		t.Fatal(err)
	}
	move, err := root.PrepareRename(ctx, "move-1", "b.json", "c.json", source.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.PrepareRename(ctx, "instance", move); err != nil {
		t.Fatal(err)
	}
	if n, err := f.journal.UnfinishedPathsOn(ctx, "instance", "c.json", ""); err != nil || n != 1 {
		t.Fatalf("a prepared move must count for its destination too: unfinished=%d err=%v", n, err)
	}
	moved, err := root.ApplyRename(ctx, move)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.CompleteRename(ctx, "instance", move, moved); err != nil {
		t.Fatal(err)
	}
	if n, err := f.journal.UnfinishedPathsOn(ctx, "instance", "b.json", "c.json"); err != nil || n != 0 {
		t.Fatalf("settled work leaves no claim: unfinished=%d err=%v", n, err)
	}
}

func TestUnfinishedPathsOnRefusesAScopeItWasNotGiven(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	if _, err := f.journal.UnfinishedPathsOn(ctx, "another-root", "a.json", ""); err == nil {
		t.Fatal("an unbound scope answered the busy question: authorize must run first")
	}
	if _, err := f.journal.UnfinishedPathsOn(ctx, "instance", "", ""); err == nil {
		t.Fatal("an empty path was counted")
	}
}

// The directory POST's replay rule is 「同键同载荷 → 直接返回登记好的那条目录行，不去碰磁盘」, and a key
// reused for other work must be refused before it creates anything. Both questions are about the key,
// not the path, so the host has to be able to ask them without going through the insert.
func TestDirectoryByOriginReadsTheRowAKeyAlreadyProduced(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	register := func(path, key, payload string) ProjectFileDirectoryRecord {
		t.Helper()
		rec := ProjectFileDirectoryRecord{PackID: "journal-pack", RootID: "instance", DirectoryID: NewProjectFileDirectoryID("journal-pack", "instance", path),
			Path: path, OriginKey: key, PayloadSHA256: payload, CreatedAt: 1234}
		got, reused, err := f.repo.RegisterProjectFileDirectory(ctx, rec)
		if err != nil || reused {
			t.Fatalf("register %s: %+v reused=%v err=%v", path, got, reused, err)
		}
		return got
	}
	if rec, ambiguous, err := f.repo.ProjectFileDirectoryByOrigin(ctx, "journal-pack", "instance", "no-such-key"); rec != nil || ambiguous || err != nil {
		t.Fatalf("an unseen key answered: %+v ambiguous=%v err=%v", rec, ambiguous, err)
	}
	mine := register("config", "dir-key", sha256Hex([]byte("payload")))
	found, ambiguous, err := f.repo.ProjectFileDirectoryByOrigin(ctx, "journal-pack", "instance", "dir-key")
	if err != nil || ambiguous || found == nil {
		t.Fatalf("by origin=%+v ambiguous=%v err=%v", found, ambiguous, err)
	}
	if found.Path != mine.Path || found.DirectoryID != mine.DirectoryID || found.PayloadSHA256 != mine.PayloadSHA256 {
		t.Fatalf("found=%+v want the row the key produced: %+v", *found, mine)
	}
	// A replay check that cannot see the payload would return a directory for the wrong request.
	if _, err = f.db.Exec(`UPDATE project_file_directories SET origin_key=? WHERE pack_id=? AND root_id=? AND id=?`, "shared-key", "journal-pack", "instance", mine.DirectoryID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`INSERT INTO project_file_directories(pack_id,root_id,id,path,path_key,origin_key,payload_sha256,created_at) VALUES(?,?,?,?,?,?,?,?)`,
		"journal-pack", "instance", NewProjectFileDirectoryID("journal-pack", "instance", "assets"), "assets", "assets", "shared-key", sha256Hex([]byte("other")), 1235); err != nil {
		t.Fatal(err)
	}
	rec, ambiguous, err := f.repo.ProjectFileDirectoryByOrigin(ctx, "journal-pack", "instance", "shared-key")
	if err != nil || !ambiguous {
		t.Fatalf("two rows under one key reported as one: %+v ambiguous=%v err=%v", rec, ambiguous, err)
	}
	if _, _, err := f.repo.ProjectFileDirectoryByOrigin(ctx, "journal-pack", "instance", ""); err == nil {
		t.Fatal("an empty key was looked up")
	}
}
