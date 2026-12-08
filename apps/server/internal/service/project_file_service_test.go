package service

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
	"mpackstation/internal/store"
)

// These are the eight service methods of docs/active/api/project-files.md 前置第 5 条. Every assertion is
// one row of that document's error table or one of its rules about identity, replay and paging; the two
// families the document singles out as easiest to conflate — 「同键不同载荷」 and 「名字已占用 vs 在途意图」 —
// each get their own case, and the 410 ordering (live entry first, tombstone second) gets the case that
// can only pass in that order. Nothing here goes through HTTP: routes are the next slice.

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type projectFileFixture struct {
	db     *sql.DB
	app    *API
	packID string
	dir    string
	rootID string
}

func newProjectFileFixture(t *testing.T) *projectFileFixture {
	t.Helper()
	db, app, packID, _ := newP7Fixture(t)
	// newP7Fixture leaves the handle open for its caller, and Windows refuses to remove a temp directory
	// that still holds an open database file. Cleanups run in reverse order, so this closes the handle
	// before the fixture's own TempDir is reclaimed.
	t.Cleanup(func() { _ = db.Close() })
	dir := t.TempDir()
	if err := app.repo.SetPackInstanceDir(context.Background(), packID, filepath.Clean(dir)); err != nil {
		t.Fatal(err)
	}
	return &projectFileFixture{db: db, app: app, packID: packID, dir: dir, rootID: projectRootID(packID)}
}

func (f *projectFileFixture) write(t *testing.T, rel string, body []byte) {
	t.Helper()
	full := filepath.Join(f.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func wantDomainError(t *testing.T, err error, status int, code string) *DomainError {
	t.Helper()
	var de *DomainError
	if !errors.As(err, &de) {
		t.Fatalf("err=%v want *DomainError %d %s", err, status, code)
	}
	if de.Status != status || de.Code != code {
		t.Fatalf("err=%+v want %d %s", de, status, code)
	}
	return de
}

func wantReason(t *testing.T, de *DomainError, reason string) {
	t.Helper()
	if got, _ := de.Details["reason"].(string); got != reason {
		t.Fatalf("details=%v want reason=%q", de.Details, reason)
	}
}

func deref(t *testing.T, s *string) string {
	t.Helper()
	if s == nil {
		t.Fatal("expected a non-null string")
	}
	return *s
}

func (f *projectFileFixture) createFile(t *testing.T, key, name string, body []byte) ProjectFileEntry {
	t.Helper()
	e, reused, err := f.app.CreateProjectFile(context.Background(), f.packID, CreateProjectFileInput{IdempotencyKey: key, Kind: "file", Name: name, Content: body})
	if err != nil || reused {
		t.Fatalf("create %s: %+v reused=%v err=%v", name, e, reused, err)
	}
	return e
}

func (f *projectFileFixture) createDir(t *testing.T, key, name string) ProjectFileEntry {
	t.Helper()
	e, reused, err := f.app.CreateProjectFile(context.Background(), f.packID, CreateProjectFileInput{IdempotencyKey: key, Kind: "directory", Name: name})
	if err != nil || reused {
		t.Fatalf("create dir %s: %+v reused=%v err=%v", name, e, reused, err)
	}
	return e
}

// --------------------------------------------------------------------------- GET …/project-files

func TestListProjectFilesIsOneBoundedLevelWithStoredIdentities(t *testing.T) {
	f := newProjectFileFixture(t)
	ctx := context.Background()
	f.createFile(t, "l-1", "b.json", []byte("bbb"))
	f.createFile(t, "l-2", "a.json", []byte("aaaa"))
	f.createDir(t, "l-3", "assets")
	// A file that never went through this host's write path has no row, so it must list with no id.
	f.write(t, "z.txt", []byte("never registered"))
	// Staged recovery bytes are hidden by the module and must not be counted either.
	f.write(t, ".a.json.resourcefs-0123456789abcdef0123456789abcdef.tmp", []byte("staged"))

	page, err := f.app.ListProjectFiles(ctx, f.packID, "", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 4 || len(page.Items) != 4 {
		t.Fatalf("page=%+v wants four visible entries and a whole-level count", page)
	}
	if page.Items[0].Name != "a.json" || page.Items[1].Name != "assets" || page.Items[2].Name != "b.json" || page.Items[3].Name != "z.txt" {
		t.Fatalf("order is not the module's stable name order: %+v", page.Items)
	}
	if page.NextCursor != nil {
		t.Fatalf("a page that delivered the whole level must end with a null cursor, got %q", *page.NextCursor)
	}
	a := page.Items[0]
	if a.Kind != "file" || a.DirectoryID != nil || a.EntryID == nil || a.Revision == nil || a.Indexed == nil {
		t.Fatalf("registered file row=%+v", a)
	}
	// Nothing has accepted these bytes as parse input, and the contract promises a value, not a claim.
	if *a.Indexed {
		t.Fatalf("indexed=%v: a write is a pending version, not an ingested one", *a.Indexed)
	}
	if *a.Revision != sha256Hex([]byte("aaaa")) || a.Size != 4 {
		t.Fatalf("registered file row=%+v wants the recorded revision and the disk size", a)
	}
	if a.Mode == nil || *a.Mode != 0o644 {
		t.Fatalf("mode=%v want the recorded 420", a.Mode)
	}
	d := page.Items[1]
	if d.Kind != "directory" || d.EntryID != nil || d.DirectoryID == nil || *d.DirectoryID != store.NewProjectFileDirectoryID(f.packID, f.rootID, "assets") {
		t.Fatalf("directory row=%+v", d)
	}
	if d.Revision != nil || d.Mode != nil || d.Indexed != nil || d.Size != 0 {
		t.Fatalf("a directory has no bytes to describe, row=%+v", d)
	}
	z := page.Items[3]
	if z.Kind != "file" || z.EntryID != nil || z.Revision != nil || z.Mode != nil || z.Indexed != nil || z.Size != 16 {
		t.Fatalf("an unregistered entry must report null identity, not an absent key: %+v", z)
	}

	// A bounded window still reports the whole level's count.
	bounded, err := f.app.ListProjectFiles(ctx, f.packID, "", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(bounded.Items) != 2 || bounded.Total != 4 || bounded.NextCursor == nil || !strings.HasPrefix(*bounded.NextCursor, projectObservationCursorPrefix) || bounded.Cursor == nil {
		t.Fatalf("first page=%+v", bounded)
	}
	rest, err := f.app.ListProjectFiles(ctx, f.packID, "", *bounded.NextCursor, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(rest.Items) != 2 || rest.Items[0].Name != "b.json" || rest.NextCursor != nil {
		t.Fatalf("second page=%+v", rest)
	}

	sub, err := f.app.ListProjectFiles(ctx, f.packID, deref(t, d.DirectoryID), "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(sub.Items) != 0 || sub.Total != 0 {
		t.Fatalf("an empty directory must list empty, got %+v", sub)
	}

	for _, limit := range []int{101, 501, -1} {
		_, err = f.app.ListProjectFiles(ctx, f.packID, "", "", limit)
		wantDomainError(t, err, 400, "invalid_argument")
	}
	for _, cursor := range []string{"assets/b.json", `back\slash`} {
		if _, err = f.app.ListProjectFiles(ctx, f.packID, "", cursor, 5); err == nil {
			t.Fatalf("cursor %q was accepted", cursor)
		} else {
			wantDomainError(t, err, 400, "invalid_argument")
		}
	}
	// A cursor is a resume point rather than a filter: a legal name that is no longer in this level still
	// reads, and it resumes past every entry that sorts before it while total keeps describing the level.
	late, err := f.app.ListProjectFiles(ctx, f.packID, "", "bad name", 5)
	if err != nil {
		t.Fatalf("a legal entry name used as a cursor was refused: %v", err)
	}
	if late.Total != 4 || len(late.Items) != 1 || late.Items[0].Name != "z.txt" {
		t.Fatalf("cursor resume=%+v want the whole count and only the names after it", late)
	}
	_, err = f.app.ListProjectFiles(ctx, f.packID, "pdir-not-registered", "", 5)
	wantDomainError(t, err, 404, "project_file_directory_not_found")
}

// --------------------------------------------------------------------------- GET …/{entryId} and …/content

func TestProjectFileMetadataAndBytesAddressOneEntry(t *testing.T) {
	f := newProjectFileFixture(t)
	ctx := context.Background()
	body := []byte("hello")
	created := f.createFile(t, "meta-1", "note.txt", body)
	id := deref(t, created.EntryID)

	meta, err := f.app.GetProjectFile(ctx, f.packID, id)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Kind != "file" || meta.Path != "note.txt" || meta.Name != "note.txt" || meta.Size != int64(len(body)) {
		t.Fatalf("metadata=%+v", meta)
	}
	if deref(t, meta.Revision) != sha256Hex(body) || meta.SourceID == "" || meta.OperationID != "meta-1" || meta.Indexed == nil || *meta.Indexed {
		t.Fatalf("metadata=%+v wants the recorded revision, its source and the write intent", meta)
	}

	found, data, err := f.app.ReadProjectFileContent(ctx, f.packID, id, "")
	if err != nil || string(data) != string(body) || deref(t, found.Revision) != sha256Hex(body) {
		t.Fatalf("content=%q meta=%+v err=%v", data, found, err)
	}
	if _, _, err = f.app.ReadProjectFileContent(ctx, f.packID, id, sha256Hex(body)); err != nil {
		t.Fatalf("a matching If-Match must read: %v", err)
	}
	wantDomainError(t, func() error {
		_, _, e := f.app.ReadProjectFileContent(ctx, f.packID, id, strings.Repeat("f", 64))
		return e
	}(), 412, "revision_conflict")

	if _, err = f.app.GetProjectFile(ctx, f.packID, "pfile-does-not-exist"); err != nil {
		wantDomainError(t, err, 404, "project_file_entry_not_found")
	} else {
		t.Fatal("an unknown id answered")
	}

	// After the removal the two questions are different, and 410 is the one that has evidence.
	if _, err = f.app.DeleteProjectFile(ctx, f.packID, id, "del-1", sha256Hex(body)); err != nil {
		t.Fatal(err)
	}
	wantDomainError(t, func() error { _, e := f.app.GetProjectFile(ctx, f.packID, id); return e }(), 410, "project_file_gone")
	wantDomainError(t, func() error { _, _, e := f.app.ReadProjectFileContent(ctx, f.packID, id, ""); return e }(), 410, "project_file_gone")

	// A byte-identical re-creation re-mints the same id, and that live entry must beat the tombstone.
	recreated := f.createFile(t, "meta-2", "note.txt", body)
	if deref(t, recreated.EntryID) != id {
		t.Fatalf("recreated id=%s want %s: the same path and content version mint the same id", deref(t, recreated.EntryID), id)
	}
	live, err := f.app.GetProjectFile(ctx, f.packID, id)
	if err != nil {
		t.Fatalf("the ordered judgement must answer 404-vs-410 from a live row first: %v", err)
	}
	if live.OperationID != "meta-2" {
		t.Fatalf("metadata=%+v wants the newest intent behind the path", live)
	}
}

// --------------------------------------------------------------------------- POST …/project-files

func TestCreateProjectFileEntryShapes(t *testing.T) {
	f := newProjectFileFixture(t)
	ctx := context.Background()

	created := f.createFile(t, "c-1", "a.json", []byte("first"))
	id := deref(t, created.EntryID)
	if _, err := os.Stat(filepath.Join(f.dir, "a.json")); err != nil {
		t.Fatalf("the file is not on disk: %v", err)
	}

	// Replay: same key, same payload.
	replay, reused, err := f.app.CreateProjectFile(ctx, f.packID, CreateProjectFileInput{IdempotencyKey: "c-1", Kind: "file", Name: "a.json", Content: []byte("first")})
	if err != nil || !reused || deref(t, replay.EntryID) != id {
		t.Fatalf("replay=%+v reused=%v err=%v want the original entry", replay, reused, err)
	}
	if n := countRows(t, f.db, "project_file_changes", f.packID); n != 1 {
		t.Fatalf("a replay wrote a second change row: %d", n)
	}

	// 同键不同载荷 is misuse, not a replay, and nothing on disk may move.
	wantDomainError(t, func() error {
		_, _, e := f.app.CreateProjectFile(ctx, f.packID, CreateProjectFileInput{IdempotencyKey: "c-1", Kind: "file", Name: "a.json", Content: []byte("second")})
		return e
	}(), 422, "idempotency_conflict")
	if body, err := os.ReadFile(filepath.Join(f.dir, "a.json")); err != nil || string(body) != "first" {
		t.Fatalf("the refused request changed the file: %q %v", body, err)
	}

	// 「名字已占用」 with a fresh key is a conflict about the name, not about the key.
	conflict := wantDomainError(t, func() error {
		_, _, e := f.app.CreateProjectFile(ctx, f.packID, CreateProjectFileInput{IdempotencyKey: "c-2", Kind: "file", Name: "a.json", Content: []byte("other")})
		return e
	}(), 409, "project_file_conflict")
	wantReason(t, conflict, "target_exists")

	for _, name := range []string{"sub/a.json", "", "trailing.", "CON", `a\b`} {
		_, _, err := f.app.CreateProjectFile(ctx, f.packID, CreateProjectFileInput{IdempotencyKey: "shape-" + name, Kind: "file", Name: name, Content: []byte("x")})
		if err == nil {
			t.Fatalf("name %q was accepted", name)
		}
		wantDomainError(t, err, 400, "invalid_argument")
	}
	for _, name := range []string{"mods", "saves", "logs"} {
		wantDomainError(t, func() error {
			_, _, e := f.app.CreateProjectFile(ctx, f.packID, CreateProjectFileInput{IdempotencyKey: "blocked-" + name, Kind: "directory", Name: name})
			return e
		}(), 403, "project_file_read_only")
	}
	// The write policy is judged on the whole target path, which is the one spelling the module's policy
	// function sees, and a name alone cannot spell it: the parent's row is the first fact the host can
	// establish, so an unknown parent id is answered 404 even when the name is a reserved one. The
	// ordering the contract states in project-files.md is 403 before the parent's existence on disk, and
	// that is what the next cases pin.
	if _, _, err := f.app.CreateProjectFile(ctx, f.packID, CreateProjectFileInput{IdempotencyKey: "unknown-parent", Kind: "directory", Name: "mods", ParentDirectoryID: "pdir-unknown"}); err != nil {
		wantDomainError(t, err, 404, "project_file_directory_not_found")
	} else {
		t.Fatal("a reserved name behind an unknown parent directory id answered")
	}

	// Directories: the id is minted from root+path only, and a replay answers from the row.
	dirEntry := f.createDir(t, "d-1", "config")
	dirID := deref(t, dirEntry.DirectoryID)
	if dirID != store.NewProjectFileDirectoryID(f.packID, f.rootID, "config") {
		t.Fatalf("directory id=%s", dirID)
	}
	if info, err := os.Stat(filepath.Join(f.dir, "config")); err != nil || !info.IsDir() {
		t.Fatalf("the directory is not on disk: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(f.dir, "config")); err != nil {
		t.Fatal(err)
	}
	replayed, reused, err := f.app.CreateProjectFile(ctx, f.packID, CreateProjectFileInput{IdempotencyKey: "d-1", Kind: "directory", Name: "config"})
	if err != nil || !reused || deref(t, replayed.DirectoryID) != dirID {
		t.Fatalf("a replay must return the registered row without touching the disk: %+v reused=%v err=%v", replayed, reused, err)
	}
	if _, err = os.Stat(filepath.Join(f.dir, "config")); !os.IsNotExist(err) {
		t.Fatal("the replay re-created the directory it was told not to touch")
	}
	wantDomainError(t, func() error {
		_, _, e := f.app.CreateProjectFile(ctx, f.packID, CreateProjectFileInput{IdempotencyKey: "d-1", Kind: "directory", Name: "other"})
		return e
	}(), 422, "idempotency_conflict")
	if _, err = os.Stat(filepath.Join(f.dir, "other")); !os.IsNotExist(err) {
		t.Fatal("a refused key reuse created a directory")
	}

	// A parent the host registered but the disk no longer has is a path shape, not a bad name.
	gone := f.createDir(t, "d-2", "gone")
	if err := os.RemoveAll(filepath.Join(f.dir, "gone")); err != nil {
		t.Fatal(err)
	}
	de := wantDomainError(t, func() error {
		_, _, e := f.app.CreateProjectFile(ctx, f.packID, CreateProjectFileInput{IdempotencyKey: "c-3", Kind: "file", Name: "x.json", ParentDirectoryID: deref(t, gone.DirectoryID), Content: []byte("x")})
		return e
	}(), 422, "project_file_path_unusable")
	wantReason(t, de, "parent_missing")

	// A registered parent that an external writer turned into a file is the other shape.
	blocked := f.createDir(t, "d-3", "was-a-dir")
	if err := os.RemoveAll(filepath.Join(f.dir, "was-a-dir")); err != nil {
		t.Fatal(err)
	}
	f.write(t, "was-a-dir", []byte("now a file"))
	de = wantDomainError(t, func() error {
		_, _, e := f.app.CreateProjectFile(ctx, f.packID, CreateProjectFileInput{IdempotencyKey: "c-4", Kind: "file", Name: "x.json", ParentDirectoryID: deref(t, blocked.DirectoryID), Content: []byte("x")})
		return e
	}(), 422, "project_file_path_unusable")
	wantReason(t, de, "not_a_directory")

	if _, _, err := f.app.CreateProjectFile(ctx, f.packID, CreateProjectFileInput{IdempotencyKey: "c-5", Kind: "file", Name: "x.json", ParentDirectoryID: "pdir-unknown", Content: []byte("x")}); err != nil {
		wantDomainError(t, err, 404, "project_file_directory_not_found")
	} else {
		t.Fatal("an unknown parent answered")
	}
	_, _, err = f.app.CreateProjectFile(ctx, f.packID, CreateProjectFileInput{IdempotencyKey: "c-6", Kind: "symlink", Name: "x.json"})
	wantDomainError(t, err, 400, "invalid_argument")
}

// --------------------------------------------------------------------------- PUT …/{entryId}

func TestSaveProjectFileReplacesBytesAndJudgesEveryConflict(t *testing.T) {
	f := newProjectFileFixture(t)
	ctx := context.Background()
	first := []byte("first")
	created := f.createFile(t, "s-1", "a.json", first)
	id := deref(t, created.EntryID)
	current := deref(t, created.Revision)

	updated, reused, err := f.app.SaveProjectFile(ctx, f.packID, id, "s-2", current, []byte("second"))
	if err != nil || reused {
		t.Fatalf("save=%+v reused=%v err=%v", updated, reused, err)
	}
	if deref(t, updated.EntryID) != id {
		t.Fatalf("a rewrite changed the identity: %s", deref(t, updated.EntryID))
	}
	if deref(t, updated.Revision) != sha256Hex([]byte("second")) {
		t.Fatalf("revision=%s", deref(t, updated.Revision))
	}
	if body, err := os.ReadFile(filepath.Join(f.dir, "a.json")); err != nil || string(body) != "second" {
		t.Fatalf("disk=%q err=%v", body, err)
	}

	replay, reused, err := f.app.SaveProjectFile(ctx, f.packID, id, "s-2", current, []byte("second"))
	if err != nil || !reused {
		t.Fatalf("replay=%+v reused=%v err=%v", replay, reused, err)
	}
	wantDomainError(t, func() error {
		_, _, e := f.app.SaveProjectFile(ctx, f.packID, id, "s-2", current, []byte("different"))
		return e
	}(), 422, "idempotency_conflict")

	// If-Match is a quoted 64-hex fingerprint; the integer form the rest of the API uses is not legal here.
	for _, bad := range []string{"", "3", "nope", strings.Repeat("A", 64), strings.Repeat("0", 63)} {
		wantDomainError(t, func() error {
			_, _, e := f.app.SaveProjectFile(ctx, f.packID, id, "bad-"+bad, bad, []byte("x"))
			return e
		}(), 400, "invalid_argument")
	}
	// The record holds the revision, so the host answers a stale precondition itself (412) and reserves
	// 409 for the case only the disk can report.
	wantDomainError(t, func() error {
		_, _, e := f.app.SaveProjectFile(ctx, f.packID, id, "s-3", current, []byte("third"))
		return e
	}(), 412, "revision_conflict")

	// The disk moved underneath the record while the caller's If-Match still matches the record.
	f.write(t, "a.json", []byte("written by someone else"))
	stale := sha256Hex([]byte("second"))
	de := wantDomainError(t, func() error {
		_, _, e := f.app.SaveProjectFile(ctx, f.packID, id, "s-4", stale, []byte("mine"))
		return e
	}(), 409, "project_file_external_conflict")
	if de.Details["expected"] != stale || de.Details["actual"] != sha256Hex([]byte("written by someone else")) {
		t.Fatalf("details=%v want the expected and actual fingerprints", de.Details)
	}

	// 在途意图 is a different 409: the bytes are exactly what the record says, the journal is busy.
	f.write(t, "a.json", []byte("second"))
	f.stuckIntent(t, "stuck-1", "a.json", stale, []byte("in flight"))
	wantDomainError(t, func() error {
		_, _, e := f.app.SaveProjectFile(ctx, f.packID, id, "s-5", stale, []byte("queued"))
		return e
	}(), 409, "project_file_operation_pending")
	if _, err := f.app.DeleteProjectFile(ctx, f.packID, id, "s-6", stale); err != nil {
		wantDomainError(t, err, 409, "project_file_operation_pending")
	} else {
		t.Fatal("a busy path accepted a removal")
	}
}

// stuckIntent stages a durable intent and never acknowledges it, which is the state a crash leaves.
// The bytes stay staged: an unacknowledged intent owns its path without having moved the target.
func (f *projectFileFixture) stuckIntent(t *testing.T, key, path, expected string, body []byte) {
	t.Helper()
	ctx := context.Background()
	root, p, err := f.app.openBoundProject(ctx, f.packID, f.rootID, filepath.Clean(f.dir), true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	op, err := root.PrepareWrite(ctx, key, path, expected, body)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := store.NewProjectFileJournal(f.app.repo, f.packID, f.rootID, f.app.now)
	if err != nil {
		t.Fatal(err)
	}
	if err = journal.Prepare(ctx, f.rootID, op); err != nil {
		t.Fatal(err)
	}
}

// --------------------------------------------------------------------------- POST …/{entryId}/move

func TestMoveProjectFileCarriesIdentityAndSeparatesItsConflicts(t *testing.T) {
	f := newProjectFileFixture(t)
	ctx := context.Background()
	body := []byte("payload")
	dirEntry := f.createDir(t, "m-0", "config")
	other := f.createDir(t, "m-0b", "backup")
	moved := f.createFile(t, "m-1", "note.txt", body)
	id := deref(t, moved.EntryID)

	got, reused, err := f.app.MoveProjectFile(ctx, f.packID, id, "m-2", deref(t, moved.Revision), deref(t, other.DirectoryID), "note.txt")
	if err != nil || reused {
		t.Fatalf("move=%+v reused=%v err=%v", got, reused, err)
	}
	if deref(t, got.EntryID) != id {
		t.Fatalf("a move must keep the identity, got %s", deref(t, got.EntryID))
	}
	if got.Path != "backup/note.txt" || got.Name != "note.txt" || deref(t, got.Revision) != sha256Hex(body) {
		t.Fatalf("moved row=%+v", got)
	}
	if _, err = os.Stat(filepath.Join(f.dir, "backup", "note.txt")); err != nil {
		t.Fatalf("the file did not move: %v", err)
	}
	if _, err = os.Stat(filepath.Join(f.dir, "note.txt")); !os.IsNotExist(err) {
		t.Fatal("the old location still holds the file")
	}
	// Bytes and identity are unchanged, but the new path has a new index event.
	if n := countRows(t, f.db, "project_file_changes", f.packID); n != 2 {
		t.Fatalf("the move did not preserve history and append its observation: %d", n)
	}
	changes, err := f.app.ListProjectFileChanges(ctx, f.packID, "", 20)
	if err != nil || len(changes.Items) != 2 || changes.Items[0].Path != "note.txt" || changes.Items[0].Status != "superseded" || changes.Items[1].Path != got.Path || changes.Items[1].Status != "pending" || changes.Items[1].OperationID != got.OperationID {
		t.Fatal(changes, err)
	}
	replay, reused, err := f.app.MoveProjectFile(ctx, f.packID, id, "m-2", deref(t, moved.Revision), deref(t, other.DirectoryID), "note.txt")
	if err != nil || !reused || replay.Path != "backup/note.txt" {
		t.Fatalf("replay=%+v reused=%v err=%v", replay, reused, err)
	}
	wantDomainError(t, func() error {
		_, _, e := f.app.MoveProjectFile(ctx, f.packID, id, "m-2", deref(t, moved.Revision), deref(t, dirEntry.DirectoryID), "note.txt")
		return e
	}(), 422, "idempotency_conflict")

	taken := f.createFile(t, "m-3", "taken.txt", []byte("occupied"))
	de := wantDomainError(t, func() error {
		_, _, e := f.app.MoveProjectFile(ctx, f.packID, id, "m-4", deref(t, moved.Revision), "", taken.Name)
		return e
	}(), 409, "project_file_conflict")
	wantReason(t, de, "target_exists")

	// A move that names the path the entry already holds asks for no change at all.
	if _, _, err = f.app.MoveProjectFile(ctx, f.packID, id, "m-5", deref(t, moved.Revision), deref(t, other.DirectoryID), "note.txt"); err != nil {
		wantDomainError(t, err, 400, "invalid_argument")
	} else {
		t.Fatal("moving an entry onto the path it already holds was accepted")
	}

	// The registered directory is the only reason this is a conflict about the destination rather than
	// a 404 about the id: the row still answers for config/, the disk no longer holds it.
	if err = os.RemoveAll(filepath.Join(f.dir, "config")); err != nil {
		t.Fatal(err)
	}
	de = wantDomainError(t, func() error {
		_, _, e := f.app.MoveProjectFile(ctx, f.packID, id, "m-6", deref(t, moved.Revision), deref(t, dirEntry.DirectoryID), "note.txt")
		return e
	}(), 409, "project_file_conflict")
	wantReason(t, de, "target_parent_missing")

	wantDomainError(t, func() error {
		_, _, e := f.app.MoveProjectFile(ctx, f.packID, id, "m-7", strings.Repeat("0", 64), "", "elsewhere.txt")
		return e
	}(), 412, "revision_conflict")
	wantDomainError(t, func() error {
		_, _, e := f.app.MoveProjectFile(ctx, f.packID, id, "m-8", deref(t, moved.Revision), "", "mods/elsewhere.txt")
		return e
	}(), 400, "invalid_argument")
	wantDomainError(t, func() error {
		_, _, e := f.app.MoveProjectFile(ctx, f.packID, id, "m-9", deref(t, moved.Revision), "", "saves")
		return e
	}(), 403, "project_file_read_only")
	if _, _, err = f.app.MoveProjectFile(ctx, f.packID, id, "m-10", deref(t, moved.Revision), "pdir-unknown", "note.txt"); err != nil {
		wantDomainError(t, err, 404, "project_file_directory_not_found")
	} else {
		t.Fatal("an unknown destination directory was accepted")
	}
	if got, err = f.app.GetProjectFile(ctx, f.packID, id); err != nil || got.Path != "backup/note.txt" {
		t.Fatalf("a refused move left the entry elsewhere: %+v %v", got, err)
	}
}

// --------------------------------------------------------------------------- DELETE …/{entryId}

func TestDeleteProjectFileRemovesBytesAndRetiresTheIdentity(t *testing.T) {
	f := newProjectFileFixture(t)
	ctx := context.Background()
	body := []byte("remove me")
	created := f.createFile(t, "r-1", "a.json", body)
	id := deref(t, created.EntryID)

	reused, err := f.app.DeleteProjectFile(ctx, f.packID, id, "r-2", sha256Hex(body))
	if err != nil || reused {
		t.Fatalf("reused=%v err=%v", reused, err)
	}
	if _, err = os.Stat(filepath.Join(f.dir, "a.json")); !os.IsNotExist(err) {
		t.Fatalf("the file is still there: %v", err)
	}
	// The staged recovery copy is collected on the way out; nothing may be left under the root.
	if names := stagedNames(t, f.dir); len(names) != 0 {
		t.Fatalf("recovery bytes left behind: %v", names)
	}
	page, err := f.app.ListProjectFiles(ctx, f.packID, "", "", 10)
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("the removed entry is still listed: %+v %v", page.Items, err)
	}
	replay, err := f.app.DeleteProjectFile(ctx, f.packID, id, "r-2", sha256Hex(body))
	if err != nil || !replay {
		t.Fatalf("a completed removal must replay as reused: reused=%v err=%v", replay, err)
	}
	if n := countDeleteIntents(t, f.db, f.packID); n != 1 {
		t.Fatalf("the replay wrote a second removal: %d", n)
	}
	if _, err = f.app.DeleteProjectFile(ctx, f.packID, id, "r-3", sha256Hex(body)); err != nil {
		wantDomainError(t, err, 410, "project_file_gone")
	} else {
		t.Fatal("a retired identity was deleted twice")
	}
}

func countRows(t *testing.T, db *sql.DB, table, packID string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM `+table+` WHERE pack_id=?`, packID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func countDeleteIntents(t *testing.T, db *sql.DB, packID string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM project_file_deletes WHERE pack_id=?`, packID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func stagedNames(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.Contains(d.Name(), ".resourcefs-") {
			out = append(out, d.Name())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// --------------------------------------------------------------------------- GET …/changes

func TestListProjectFileChangesPollsTheSequenceAndCountsBacklog(t *testing.T) {
	f := newProjectFileFixture(t)
	ctx := context.Background()
	f.createFile(t, "ch-1", "a.json", []byte("a"))
	f.createFile(t, "ch-2", "b.json", []byte("b"))

	page, err := f.app.ListProjectFileChanges(ctx, f.packID, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Total != 2 || page.NextCursor == nil {
		t.Fatalf("first page=%+v", page)
	}
	first := page.Items[0]
	if first.Path != "a.json" || first.OperationID != "ch-1" || first.Revision != sha256Hex([]byte("a")) || first.BeforeSHA256 != "" || first.Status != "pending" {
		t.Fatalf("item=%+v describes the wrong save", first)
	}
	if ts, err := time.Parse(time.RFC3339Nano, first.CreatedAt); err != nil || ts.IsZero() {
		t.Fatalf("createdAt=%q unparsable: %v", first.CreatedAt, err)
	}
	rest, err := f.app.ListProjectFileChanges(ctx, f.packID, *page.NextCursor, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(rest.Items) != 1 || rest.Items[0].Path != "b.json" || rest.NextCursor != nil || rest.Total != 2 {
		t.Fatalf("second page=%+v", rest)
	}

	// A superseded row is history, not backlog: the reader still shows it, the count stops claiming it.
	id := deref(t, mustEntry(t, f, "a.json"))
	if _, err = f.app.DeleteProjectFile(ctx, f.packID, id, "ch-3", sha256Hex([]byte("a"))); err != nil {
		t.Fatal(err)
	}
	after, err := f.app.ListProjectFileChanges(ctx, f.packID, "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if after.Total != 1 {
		t.Fatalf("total=%d want the pending rows only: %+v", after.Total, after.Items)
	}
	superseded := 0
	for _, item := range after.Items {
		if item.Status == "superseded" {
			superseded++
		}
		if item.Status != "pending" && item.Status != "superseded" && item.Status != "indexed" {
			t.Fatalf("status=%q is outside the three values the schema allows", item.Status)
		}
	}
	if superseded != 1 {
		t.Fatalf("the removal must supersede its path's row, items=%+v", after.Items)
	}

	for _, limit := range []int{101, 201, -3} {
		if _, err = f.app.ListProjectFileChanges(ctx, f.packID, "", limit); err == nil {
			t.Fatalf("limit %d accepted", limit)
		} else {
			wantDomainError(t, err, 400, "invalid_argument")
		}
	}
	for _, cursor := range []string{"abc", "-1", "1.5", strings.Repeat("9", 40)} {
		if _, err = f.app.ListProjectFileChanges(ctx, f.packID, cursor, 5); err == nil {
			t.Fatalf("cursor %q accepted", cursor)
		} else {
			wantDomainError(t, err, 400, "invalid_argument")
		}
	}
	if _, err = f.app.ListProjectFileChanges(ctx, "pack-not-there", "", 5); err != nil {
		wantDomainError(t, err, 404, "pack_not_found")
	}
}

func mustEntry(t *testing.T, f *projectFileFixture, path string) *string {
	t.Helper()
	page, err := f.app.ListProjectFiles(context.Background(), f.packID, "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.Path == path {
			return item.EntryID
		}
	}
	t.Fatalf("%s is not listed", path)
	return nil
}

// --------------------------------------------------------------------------- the rows no temp dir can reach

func TestProjectFileFailureTableNamesEveryDocumentedRow(t *testing.T) {
	ctx := context.Background()
	f := newProjectFileFixture(t)
	created := f.createFile(t, "t-1", "a.json", []byte("a"))
	id := deref(t, created.EntryID)

	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"over the content budget", resourcefs.ErrTooLarge, 413, "payload_too_large"},
		{"handle closed mid-request", resourcefs.ErrClosed, 503, "not_ready"},
		{"journal not ready", resourcefs.ErrNotReady, 503, "not_ready"},
		{"root is read-only", resourcefs.ErrReadOnly, 403, "project_file_read_only"},
		{"recovery blocked the root", store.ErrProjectFileRecoveryRequired, 409, "project_file_recovery_required"},
		{"recovery found an external conflict", resourcefs.ErrRecoveryConflict, 409, "project_file_external_conflict"},
		{"a pack id nobody knows", store.ErrNotFound, 404, "pack_not_found"},
		{"an entry id nobody knows", store.ErrProjectFileEntryNotFound, 404, "project_file_entry_not_found"},
		{"a directory id nobody knows", store.ErrProjectFileDirectoryNotFound, 404, "project_file_directory_not_found"},
		{"a key reused for other work", store.ErrProjectFileDirectoryConflict, 422, "idempotency_conflict"},
		{"a bad argument from the store", store.ErrInvalidArgument, 400, "invalid_argument"},
	}
	for _, tc := range cases {
		got := projectFileFailure(tc.err)
		var de *DomainError
		if !errors.As(got, &de) {
			t.Fatalf("%s: err=%v is not a *DomainError", tc.name, got)
		}
		if de.Status != tc.status || de.Code != tc.code {
			t.Fatalf("%s: got %d %s want %d %s", tc.name, de.Status, de.Code, tc.status, tc.code)
		}
	}
	// A caller who cancels must get the documented 408 from the boundary's own branch, not a 500 dressed
	// up here: everything outside the project-file family is returned exactly as it arrived.
	for _, err := range []error{context.Canceled, context.DeadlineExceeded, ErrUnavailable, ErrInvalidArgument} {
		got := projectFileFailure(err)
		var other *DomainError
		if errors.As(got, &other) {
			t.Fatalf("%v became %d %s instead of staying the boundary's own case", err, other.Status, other.Code)
		}
		if !errors.Is(got, err) {
			t.Fatalf("%v was replaced by %v", err, got)
		}
	}
	// The recovery gate is the only way a write is refused by the root's lifecycle, and the caller cannot
	// clear it: the sweep runs at process start alone.
	if err := f.app.repo.SetProjectFileRecovery(ctx, store.ProjectFileRecoveryRecord{PackID: f.packID, RootID: f.rootID, Status: "reconciling", Reason: "", StartedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	de := wantDomainError(t, func() error {
		_, _, e := f.app.SaveProjectFile(ctx, f.packID, id, "t-2", sha256Hex([]byte("a")), []byte("b"))
		return e
	}(), 409, "project_file_recovery_required")
	if de.Details["retryable"] != false {
		t.Fatalf("details=%v: only a process restart clears this", de.Details)
	}
	if _, err := f.app.ListProjectFiles(ctx, f.packID, "", "", 5); err != nil {
		t.Fatalf("a verdict about writes must not lock the door to reading: %v", err)
	}
}
