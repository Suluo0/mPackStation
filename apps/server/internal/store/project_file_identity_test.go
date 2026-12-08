package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// These are the ports docs/active/api/project-files.md needs to answer a request that names an
// entry by id: resolve one entry or one directory, register a directory so it becomes addressable,
// and attach identities to a listed page in one pass. The minting half belongs on the write path:
// an id nobody stores is an id no caller can use, and a move can only carry the identity from the
// row it is re-keying.

func TestWriteCompletionMintsTheEntryIDOnce(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	makeProjectDirectory(t, f.directory, "config")
	_, p := f.files(t)
	ctx := context.Background()
	saved, err := p.Save(ctx, "mint-1", "config/a.json", "", []byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	id := readEntryID(t, f.db, "instance", "config/a.json")
	if want := projectFileEntryID("journal-pack", "instance", "config/a.json", saved.Revision); id != want {
		t.Fatalf("entry_id=%q want %q, the id this path and content version mint", id, want)
	}
	if !strings.HasPrefix(id, "pfile-") || len(id) != 30 || !isLowerHex(id[len("pfile-"):]) {
		t.Fatalf("entry_id=%q is not a pfile- id of 24 lowercase hex characters", id)
	}
}

func TestRewriteKeepsTheMintedEntryIDAndOnlyMovesTheContentVersion(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	root, p := f.files(t)
	ctx := context.Background()
	first, err := p.Save(ctx, "keep-1", "a.json", "", []byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	minted := readEntryID(t, f.db, "instance", "a.json")
	op, err := root.PrepareWrite(ctx, "keep-2", "a.json", first.Revision, []byte("second"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.journal.Prepare(ctx, "instance", op); err != nil {
		t.Fatal(err)
	}
	if err = f.journal.Complete(ctx, "instance", op, resourcefs.File{Path: op.Path, Revision: op.After, Size: op.Size, ModifiedAt: time.UnixMilli(999)}); err != nil {
		t.Fatal(err)
	}
	if after := readEntryID(t, f.db, "instance", "a.json"); after != minted {
		t.Fatalf("entry_id went from %q to %q across a rewrite: a minted id is never recomputed", minted, after)
	}
	var revision string
	if err = f.db.QueryRow(`SELECT f.sha256 FROM project_file_entries e JOIN file_objects f ON f.id=e.file_id WHERE e.root_id='instance' AND e.path='a.json'`).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	if revision != op.After || revision == first.Revision {
		t.Fatalf("content version=%q want %q (was %q)", revision, op.After, first.Revision)
	}
}

func TestRenameCarriesTheEntryIDToTheNewPath(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	_, p := f.files(t)
	ctx := context.Background()
	saved, err := p.Save(ctx, "carry-1", "a.json", "", []byte("carry"))
	if err != nil {
		t.Fatal(err)
	}
	minted := readEntryID(t, f.db, "instance", "a.json")
	makeProjectDirectory(t, f.directory, "moved")
	if _, err = p.Rename(ctx, "move-1", "a.json", "moved/b.json", saved.Revision); err != nil {
		t.Fatal(err)
	}
	if old := readEntryID(t, f.db, "instance", "a.json"); old != "" {
		t.Fatalf("the retired location still holds an entry row with id %q", old)
	}
	if at := readEntryID(t, f.db, "instance", "moved/b.json"); at != minted {
		t.Fatalf("entry_id after the move=%q want the minted %q: a move changes the path, never the id", at, minted)
	}
	// The ID follows the file; its latest admission is the new path observation.
	rec, err := f.repo.ProjectFileEntryByID(ctx, "journal-pack", "instance", minted)
	if err != nil {
		t.Fatalf("resolve the moved entry by the id held before the move: %v", err)
	}
	changes, err := f.repo.ListProjectFileChanges(ctx, "journal-pack", 0, 20)
	if err != nil || len(changes) != 2 || changes[0].OperationID != "carry-1" || changes[0].Status != "superseded" {
		t.Fatal(changes, err)
	}
	if rec.Path != "moved/b.json" || rec.OperationID != changes[1].OperationID || rec.OperationID == "carry-1" || rec.Revision != saved.Revision {
		t.Fatalf("moved record=%+v, want the new path, current observation and unchanged version", rec)
	}
}

func TestProjectFileEntryByIDResolvesTheRegisteredRow(t *testing.T) {
	f, sink, file, resources := newProjectParseFixture(t)
	ctx := context.Background()
	id := readEntryID(t, f.db, "instance", "a.json")
	if id == "" {
		t.Fatal("a file completed through the journal was registered without an id")
	}
	rec, err := f.repo.ProjectFileEntryByID(ctx, "journal-pack", "instance", id)
	if err != nil {
		t.Fatalf("resolve the entry by id: %v", err)
	}
	if rec.EntryID != id || rec.Path != "a.json" || rec.Revision != file.Revision {
		t.Fatalf("record=%+v want id %q path a.json revision %q", rec, id, file.Revision)
	}
	if rec.FileID == "" || rec.SourceID == "" {
		t.Fatalf("record=%+v has no content version or source", rec)
	}
	if rec.OperationID != "initial" {
		t.Fatalf("operation_id=%q want the write intent that recorded this change", rec.OperationID)
	}
	if rec.Indexed {
		t.Fatal("a file no parser has accepted reported itself indexed")
	}
	// The acceptance comes from the real publisher, so indexed means what the contract says it
	// means: a parser recorded those exact bytes, not that a test inserted a row next to them.
	if err = sink.PublishFile(ctx, "instance", file, "test-v1", resources); err != nil {
		t.Fatal(err)
	}
	reloaded, err := f.repo.ProjectFileEntryByID(ctx, "journal-pack", "instance", id)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.Indexed {
		t.Fatal("the accepted content version still reported indexed=false")
	}
	// A rewrite supersedes that acceptance: the flag follows the row's current content version,
	// because an accepted parse names the bytes it read (0036 keys the row by file_id).
	_, p := f.files(t)
	if _, err = p.Save(ctx, "read-2", "a.json", file.Revision, []byte("replaced")); err != nil {
		t.Fatal(err)
	}
	superseded, err := f.repo.ProjectFileEntryByID(ctx, "journal-pack", "instance", id)
	if err != nil {
		t.Fatal(err)
	}
	if superseded.Indexed || superseded.Revision == file.Revision || superseded.EntryID != id {
		t.Fatalf("after the rewrite record=%+v, want the same id reporting a new version as not indexed", superseded)
	}
}

func TestProjectFileEntryByIDRefusesAnUnknownIDAndAnotherRoot(t *testing.T) {
	db, _, packID := identityDB(t)
	repo := NewRepository(db)
	ctx := context.Background()
	seedFile(t, db, "instance", "docs/a.json")
	if _, err := db.Exec(`UPDATE project_file_entries SET entry_id=? WHERE path='docs/a.json'`, fileEntryID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ProjectFileEntryByID(ctx, packID, "instance", "pfile-ffffffffffffffffffffffff"); !errors.Is(err, ErrProjectFileEntryNotFound) || !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id err=%v, want the not-found sentinel", err)
	}
	if _, err := repo.ProjectFileEntryByID(ctx, packID, "second", fileEntryID); !errors.Is(err, ErrProjectFileEntryNotFound) {
		t.Fatalf("cross-root lookup err=%v, want not found: an id is scoped to one root", err)
	}
	if _, err := repo.ProjectFileEntryByID(ctx, "", "instance", fileEntryID); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("empty scope err=%v, want ErrInvalidArgument", err)
	}
	// A row the scan has not reached yet has no identity to look up: NULL is absence, not a value.
	seedFile(t, db, "instance", "docs/unregistered.json")
	if _, err := repo.ProjectFileEntryByID(ctx, packID, "instance", ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("empty id err=%v, want ErrInvalidArgument", err)
	}
	var unregistered int
	if err := db.QueryRow(`SELECT count(*) FROM project_file_entries WHERE entry_id IS NULL`).Scan(&unregistered); err != nil {
		t.Fatal(err)
	}
	if unregistered != 1 {
		t.Fatalf("%d unregistered rows, want the one just seeded", unregistered)
	}
}

func TestRegisterProjectFileDirectoryStoresTheReplayCredential(t *testing.T) {
	db, _, packID := identityDB(t)
	repo := NewRepository(db)
	ctx := context.Background()
	rec := ProjectFileDirectoryRecord{PackID: packID, RootID: "instance", DirectoryID: dirID, Path: "assets/icons", OriginKey: "idem-1", PayloadSHA256: payloadSha, CreatedAt: 555}
	stored, reused, err := repo.RegisterProjectFileDirectory(ctx, rec)
	if err != nil || reused {
		t.Fatalf("first registration=%v/%v: %v", stored, reused, err)
	}
	if stored.DirectoryID != dirID || stored.Path != "assets/icons" || stored.OriginKey != "idem-1" || stored.PayloadSHA256 != payloadSha || stored.CreatedAt != 555 {
		t.Fatalf("stored=%+v, the registration answers with the row it wrote", stored)
	}
	again, reused, err := repo.RegisterProjectFileDirectory(ctx, rec)
	if err != nil || !reused || again.DirectoryID != dirID {
		t.Fatalf("replay=%v/%v: %v, the same key and payload return the registered row", again, reused, err)
	}
	var rows int
	if err = db.QueryRow(`SELECT count(*) FROM project_file_directories`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("directory rows=%d (%v), one replay must not add a second", rows, err)
	}
	other, reused, err := repo.RegisterProjectFileDirectory(ctx, ProjectFileDirectoryRecord{PackID: packID, RootID: "instance", DirectoryID: dirIDOther, Path: "assets/icons", OriginKey: "idem-1", PayloadSHA256: strings.Repeat("a", 64), CreatedAt: 556})
	if !errors.Is(err, ErrProjectFileDirectoryConflict) || reused || other.DirectoryID != "" {
		t.Fatalf("same key with a different payload err=%v row=%+v/%v, want the replay credential refused", err, other, reused)
	}
}

func TestRegisterProjectFileDirectoryRefusesAForeignPathAndBadIdentity(t *testing.T) {
	db, _, packID := identityDB(t)
	repo := NewRepository(db)
	ctx := context.Background()
	seedFile(t, db, "instance", "taken")
	if _, _, err := repo.RegisterProjectFileDirectory(ctx, ProjectFileDirectoryRecord{PackID: packID, RootID: "instance", DirectoryID: dirID, Path: "Taken", CreatedAt: 555}); !errors.Is(err, ErrProjectFileDirectoryConflict) {
		t.Fatalf("a path a file holds err=%v, want a conflict rather than the raw trigger message", err)
	}
	if _, _, err := repo.RegisterProjectFileDirectory(ctx, ProjectFileDirectoryRecord{PackID: packID, RootID: "instance", DirectoryID: dirID, Path: "assets", OriginKey: strings.Repeat("k", 129), CreatedAt: 555}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("oversized origin key err=%v, want ErrInvalidArgument", err)
	}
	for name, rec := range map[string]ProjectFileDirectoryRecord{
		"no id":               {PackID: packID, RootID: "instance", Path: "a", CreatedAt: 1},
		"id too long":         {PackID: packID, RootID: "instance", DirectoryID: "pdir-" + strings.Repeat("x", 124), Path: "a", CreatedAt: 1},
		"empty path":          {PackID: packID, RootID: "instance", DirectoryID: dirID, CreatedAt: 1},
		"absolute path":       {PackID: packID, RootID: "instance", DirectoryID: dirID, Path: "/a", CreatedAt: 1},
		"the root itself":     {PackID: packID, RootID: "instance", DirectoryID: dirID, Path: ".", CreatedAt: 1},
		"no timestamp":        {PackID: packID, RootID: "instance", DirectoryID: dirID, Path: "a"},
		"short payload":       {PackID: packID, RootID: "instance", DirectoryID: dirID, Path: "a", PayloadSHA256: "abc", CreatedAt: 1},
		"uppercase payload":   {PackID: packID, RootID: "instance", DirectoryID: dirID, Path: "a", PayloadSHA256: strings.Repeat("A", 64), CreatedAt: 1},
		"reserved name":       {PackID: packID, RootID: "instance", DirectoryID: dirID, Path: "CON", CreatedAt: 1},
		"backslash separator": {PackID: packID, RootID: "instance", DirectoryID: dirID, Path: `assets\icons`, CreatedAt: 1},
	} {
		if _, _, err := repo.RegisterProjectFileDirectory(ctx, rec); !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("%s err=%v, want ErrInvalidArgument", name, err)
		}
	}
	// A registration addressed to a scope this pack never bound is a missing scope, not a bad
	// shape: project_file_directories has a foreign key onto project_roots (0043:20) and the port
	// reports that fact as its own sentinel instead of letting the driver message through.
	for _, rec := range []ProjectFileDirectoryRecord{
		{PackID: "other-pack", RootID: "instance", DirectoryID: dirID, Path: "a", CreatedAt: 1},
		{PackID: packID, RootID: "ghost", DirectoryID: dirID, Path: "a", CreatedAt: 1},
	} {
		if _, _, err := repo.RegisterProjectFileDirectory(ctx, rec); !errors.Is(err, ErrProjectFileRootNotFound) || !errors.Is(err, ErrNotFound) {
			t.Fatalf("scope %+v err=%v, want the root-not-found sentinel", rec, err)
		}
	}
	var rows int
	if err := db.QueryRow(`SELECT count(*) FROM project_file_directories`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("directory rows=%d (%v), a refused registration writes nothing", rows, err)
	}
}

func TestRegisterProjectFileDirectoryRefusesAnAmbiguousReplayKey(t *testing.T) {
	db, _, packID := identityDB(t)
	repo := NewRepository(db)
	ctx := context.Background()
	if err := insertDirectory(t, db, "instance", dirID, "assets/one", "shared-key", payloadSha); err != nil {
		t.Fatal(err)
	}
	if err := insertDirectory(t, db, "instance", dirIDOther, "assets/two", "shared-key", payloadSha); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.RegisterProjectFileDirectory(ctx, ProjectFileDirectoryRecord{PackID: packID, RootID: "instance", DirectoryID: "pdir-333333333333333333333333", Path: "assets/three", OriginKey: "shared-key", PayloadSHA256: payloadSha, CreatedAt: 555}); !errors.Is(err, ErrProjectFileDirectoryConflict) {
		t.Fatalf("one key naming two rows err=%v, want the ambiguity refused instead of one of them picked", err)
	}
	var rows int
	if err := db.QueryRow(`SELECT count(*) FROM project_file_directories`).Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("directory rows=%d (%v), the refused replay writes nothing", rows, err)
	}
}

func TestProjectFileDirectoryLookupsFoldCaseAndScopeByRoot(t *testing.T) {
	db, _, packID := identityDB(t)
	repo := NewRepository(db)
	ctx := context.Background()
	if _, _, err := repo.RegisterProjectFileDirectory(ctx, ProjectFileDirectoryRecord{PackID: packID, RootID: "instance", DirectoryID: dirID, Path: "Assets/Icons", CreatedAt: 555}); err != nil {
		t.Fatal(err)
	}
	byID, err := repo.ProjectFileDirectoryByID(ctx, packID, "instance", dirID)
	if err != nil || byID.Path != "Assets/Icons" || byID.DirectoryID != dirID {
		t.Fatalf("by id=%+v: %v", byID, err)
	}
	byPath, err := repo.ProjectFileDirectoryByPath(ctx, packID, "instance", "assets/ICONS")
	if err != nil {
		t.Fatalf("a differently spelled request is the same path: %v", err)
	}
	if byPath.DirectoryID != dirID || byPath.Path != "Assets/Icons" {
		t.Fatalf("by path=%+v, want the registered row reported with its stored spelling", byPath)
	}
	if _, err = repo.ProjectFileDirectoryByID(ctx, packID, "second", dirID); !errors.Is(err, ErrProjectFileDirectoryNotFound) {
		t.Fatalf("other root lookup err=%v, want not found", err)
	}
	if _, err = repo.ProjectFileDirectoryByID(ctx, packID, "instance", "pdir-999999999999999999999999"); !errors.Is(err, ErrProjectFileDirectoryNotFound) {
		t.Fatalf("unknown id err=%v, want not found", err)
	}
	if _, err = repo.ProjectFileDirectoryByPath(ctx, packID, "instance", "assets"); !errors.Is(err, ErrProjectFileDirectoryNotFound) {
		t.Fatalf("missing path err=%v, want not found rather than a prefix match", err)
	}
	if _, err = repo.ProjectFileDirectoryByID(ctx, packID, "instance", ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("empty id err=%v, want ErrInvalidArgument", err)
	}
	// 0043 bounds a directory path only by length>0, so the lookup must not add a cap of its own: a
	// deep path that registration accepted has to stay addressable, or the store would know a row it
	// can only reach by id.
	deep := strings.Repeat("level/", 25) + "leaf"
	if _, _, err = repo.RegisterProjectFileDirectory(ctx, ProjectFileDirectoryRecord{PackID: packID, RootID: "instance", DirectoryID: NewProjectFileDirectoryID(packID, "instance", deep), Path: deep, CreatedAt: 556}); err != nil {
		t.Fatalf("register a %d-character path: %v", len(deep), err)
	}
	got, err := repo.ProjectFileDirectoryByPath(ctx, packID, "instance", deep)
	if err != nil || got.Path != deep {
		t.Fatalf("deep path lookup=%+v: %v", got, err)
	}
}

func TestProjectFileIdentitiesByPathsAnswersEveryRequestedPath(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	makeProjectDirectory(t, f.directory, "config")
	_, p := f.files(t)
	ctx := context.Background()
	saved, err := p.Save(ctx, "page-1", "config/a.json", "", []byte("page"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = f.repo.RegisterProjectFileDirectory(ctx, ProjectFileDirectoryRecord{PackID: "journal-pack", RootID: "instance", DirectoryID: dirID, Path: "assets", CreatedAt: 555}); err != nil {
		t.Fatal(err)
	}
	makeProjectDirectory(t, f.directory, "plain")
	files, dirs, err := f.repo.ProjectFileIdentitiesByPaths(ctx, "journal-pack", "instance", []string{"config/a.json", "CONFIG/A.JSON", "assets", "plain", "missing"})
	if err != nil {
		t.Fatalf("one pass for a page of identities: %v", err)
	}
	for _, key := range []string{"config/a.json", "CONFIG/A.JSON"} {
		rec, ok := files[key]
		if !ok {
			t.Fatalf("%q missing from the file identities the page asked for", key)
		}
		if rec.EntryID == "" || rec.Path != "config/a.json" || rec.Revision != saved.Revision {
			t.Fatalf("%q resolved to %+v, the record carries the stored spelling", key, rec)
		}
	}
	dir, ok := dirs["assets"]
	if !ok || dir.DirectoryID != dirID || dir.Path != "assets" {
		t.Fatalf("assets resolved to %+v/%v", dir, ok)
	}
	if _, ok = dirs["plain"]; ok {
		t.Fatal("a directory on disk that was never registered got an identity")
	}
	if _, ok = files["missing"]; ok {
		t.Fatal("a path nobody asked about appeared in the answer")
	}
	if len(files) != 2 || len(dirs) != 1 {
		t.Fatalf("files=%d dirs=%d, want the two spellings of one file and one directory", len(files), len(dirs))
	}
}

func TestProjectFileIdentitiesByPathsRefusesAnUnboundedRequest(t *testing.T) {
	db, _, packID := identityDB(t)
	repo := NewRepository(db)
	ctx := context.Background()
	if _, _, err := repo.ProjectFileIdentitiesByPaths(ctx, packID, "", []string{"a"}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("empty root err=%v, want ErrInvalidArgument", err)
	}
	paths := make([]string, maxProjectFileIdentityPaths+1)
	for i := range paths {
		paths[i] = "p" + strconv.Itoa(i)
	}
	if _, _, err := repo.ProjectFileIdentitiesByPaths(ctx, packID, "instance", paths); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("oversized page err=%v, want the request refused instead of a giant IN list", err)
	}
	for _, bad := range []string{"", " ", "a/b/", "a\\b"} {
		if _, _, err := repo.ProjectFileIdentitiesByPaths(ctx, packID, "instance", []string{bad}); !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("path %q err=%v, want ErrInvalidArgument", bad, err)
		}
	}
	files, dirs, err := repo.ProjectFileIdentitiesByPaths(ctx, packID, "instance", nil)
	if err != nil || len(files) != 0 || len(dirs) != 0 {
		t.Fatalf("empty page=%v/%v/%v, want two empty answers and no query", files, dirs, err)
	}
}

func TestProjectFileDirectoryIDIsMintedByTheHostFromRootAndPath(t *testing.T) {
	db, _, packID := identityDB(t)
	repo := NewRepository(db)
	ctx := context.Background()
	id := NewProjectFileDirectoryID(packID, "instance", "assets/icons")
	if !strings.HasPrefix(id, "pdir-") || len(id) != 29 || !isLowerHex(id[len("pdir-"):]) {
		t.Fatalf("directory id %q is not a pdir- id of 24 lowercase hex characters", id)
	}
	if id != NewProjectFileDirectoryID(packID, "instance", "assets/icons") {
		t.Fatal("the same registration recomputes a different id")
	}
	if id == NewProjectFileDirectoryID(packID, "instance", "assets/other") || id == NewProjectFileDirectoryID(packID, "second", "assets/icons") {
		t.Fatalf("directory id %q does not depend on the root and the path it names", id)
	}
	if _, _, err := repo.RegisterProjectFileDirectory(ctx, ProjectFileDirectoryRecord{PackID: packID, RootID: "instance", DirectoryID: id, Path: "assets/icons", CreatedAt: 555}); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.ProjectFileDirectoryByPath(ctx, packID, "instance", "assets/icons"); err != nil || got.DirectoryID != id {
		t.Fatalf("registered row=%+v: %v", got, err)
	}
}

// readEntryID reports the stored identity for one exact path, or "" when no row carries one.
func readEntryID(t *testing.T, db *sql.DB, rootID, path string) string {
	t.Helper()
	var id sql.NullString
	err := db.QueryRow(`SELECT entry_id FROM project_file_entries WHERE root_id=? AND path=?`, rootID, path).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	if err != nil {
		t.Fatalf("read entry id for %s: %v", path, err)
	}
	return id.String
}
