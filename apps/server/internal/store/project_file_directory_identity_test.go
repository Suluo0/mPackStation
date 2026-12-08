package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// What these rows promise comes from docs/active/api/project-files.md prerequisite 1: a
// directory is an addressable entry with its own immutable id and its own replay proof, and
// a file row carries an id that is minted once. None of it is reachable from a caller yet,
// because the endpoints do not exist, so the storage shape is all these tests can pin.

const (
	dirID       = "pdir-0123456789abcdef01234567"
	dirIDOther  = "pdir-111111111111111111111111"
	fileEntryID = "pfile-0123456789abcdef0123456789ab"
	payloadSha  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

// identityDB is a database this binary migrated, with one pack and two project roots. The
// second root exists because id scope is per root, and that has to be testable.
func identityDB(t *testing.T) (*sql.DB, string, string) {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	dir := t.TempDir()
	repo := NewRepository(db)
	ctx := context.Background()
	pack := PackRecord{ID: "identity-pack", Name: "Identity", Status: "active", CreatedAt: 1, UpdatedAt: 1, LastEditedAt: 1}
	version := PackVersionRecord{ID: "identity-pack-version", PackID: "identity-pack", Version: "1.0.0", Channel: "draft", Source: "manual", CreatedAt: 1, UpdatedAt: 1}
	if err := repo.CreatePack(ctx, pack, version); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE packs SET instance_dir=? WHERE id=?`, dir, "identity-pack"); err != nil {
		t.Fatal(err)
	}
	// RegisterProjectRoot refuses a directory that is not the pack's bound instance_dir
	// (project_file_journal.go:38), so the second root is written the way the table allows it:
	// the schema carries per-root scoping even though the service binds one root per pack.
	if err := repo.RegisterProjectRoot(ctx, ProjectRootRecord{PackID: "identity-pack", ID: "instance", Directory: dir, Writable: true, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO project_roots(pack_id,id,directory,writable,created_at) VALUES('identity-pack','second',?,0,1)`, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	return db, dir, "identity-pack"
}

func insertDirectory(t *testing.T, db *sql.DB, rootID, id, path, origin string, payload any) error {
	t.Helper()
	_, err := db.ExecContext(context.Background(), `INSERT INTO project_file_directories(pack_id,root_id,id,path,path_key,origin_key,payload_sha256,created_at) VALUES('identity-pack',?,?,?,lower(?),?,?,123)`,
		rootID, id, path, path, emptyToNil(origin), payload)
	return err
}

func emptyToNil(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func directoryColumn(t *testing.T, db *sql.DB, rootID, id, column string) string {
	t.Helper()
	var value sql.NullString
	err := db.QueryRowContext(context.Background(), `SELECT `+column+` FROM project_file_directories WHERE pack_id='identity-pack' AND root_id=? AND id=?`, rootID, id).Scan(&value)
	if err != nil {
		t.Fatalf("read %s: %v", column, err)
	}
	return value.String
}

// insertFileEntryDirectly writes only the entry row, so a test can observe the refusal instead of
// failing inside a helper. mode 420 is 0o644, which is the shape the journal stores.
func insertFileEntryDirectly(t *testing.T, db *sql.DB, rootID, path, fileID, sourceID string) error {
	t.Helper()
	_, err := db.ExecContext(context.Background(), `INSERT INTO project_file_entries(pack_id,root_id,path,path_key,file_id,source_id,mode,modified_at,updated_at) VALUES('identity-pack',?,?,lower(?),?,?,420,111,111)`,
		rootID, path, path, fileID, sourceID)
	return err
}

// seedSupportingRows writes the content and source rows an entry has to point at. The revision is
// a digest of where the file sits because file_objects.sha256 is UNIQUE: two paths on one disk
// cannot share a content row.
func seedSupportingRows(t *testing.T, db *sql.DB, rootID, path string) (string, string) {
	t.Helper()
	revision := fileRevision(rootID, path)
	fileID := NewScopedID("file", revision, "")
	sourceID := NewScopedID("project-source", "identity-pack", rootID+"\x00"+path)
	descriptor := `{"project_root_id":"` + rootID + `","required":true}`
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT INTO file_objects(id,sha256,size_bytes,created_at) VALUES(?,?,2,111)`, fileID, revision); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO pack_content_sources(pack_id,id,kind,display_name,descriptor,created_at) VALUES('identity-pack',?,'document',?,?,111)`, sourceID, filepath.Base(path), descriptor); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO source_inputs(pack_id,source_id,input_no,file_id,role,logical_path,provenance) VALUES('identity-pack',?,0,?,'primary',?,'{"verified":true}')`, sourceID, fileID, path); err != nil {
		t.Fatal(err)
	}
	return fileID, sourceID
}

// seedFile puts a plain file on the books the way a completed write does: content row, source row,
// entry row, and no directory anywhere.
func seedFile(t *testing.T, db *sql.DB, rootID, path string) {
	t.Helper()
	fileID, sourceID := seedSupportingRows(t, db, rootID, path)
	if err := insertFileEntryDirectly(t, db, rootID, path, fileID, sourceID); err != nil {
		t.Fatalf("seed file entry %s: %v", path, err)
	}
}

func fileRevision(rootID, path string) string {
	sum := sha256.Sum256([]byte(rootID + "\x00" + path))
	return hex.EncodeToString(sum[:])
}

func TestProjectFileDirectoryIdentitySchemaCarriesTheContractColumns(t *testing.T) {
	db, _, _ := identityDB(t)
	if err := insertDirectory(t, db, "instance", dirID, "assets/new", "op-1", payloadSha); err != nil {
		t.Fatalf("a conforming directory row must be accepted: %v", err)
	}
	var names []string
	rows, err := db.Query(`SELECT name FROM pragma_table_info('project_file_directories') ORDER BY cid`)
	if err != nil {
		t.Fatalf("read table shape: %v", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	want := []string{"pack_id", "root_id", "id", "path", "path_key", "origin_key", "payload_sha256", "created_at"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("directory columns = %v, want exactly %v", names, want)
	}
	expectations := map[string]string{"id": dirID, "path": "assets/new", "path_key": "assets/new", "origin_key": "op-1", "payload_sha256": payloadSha}
	for column, expect := range expectations {
		if got := directoryColumn(t, db, "instance", dirID, column); got != expect {
			t.Fatalf("%s = %q, want %q", column, got, expect)
		}
	}
	var createdAt int64
	if err := db.QueryRow(`SELECT created_at FROM project_file_directories WHERE id=?`, dirID).Scan(&createdAt); err != nil {
		t.Fatal(err)
	}
	if createdAt != 123 {
		t.Fatalf("created_at = %d, want 123", createdAt)
	}
}

func TestProjectFileDirectoryKeepsOneRowPerFoldedPathAndItsIDIsScopedPerRoot(t *testing.T) {
	db, _, _ := identityDB(t)
	if err := insertDirectory(t, db, "instance", dirID, "Assets/New", "op-1", payloadSha); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	err := insertDirectory(t, db, "instance", dirIDOther, "assets/new", "op-2", payloadSha)
	if err == nil {
		t.Fatal("a case alias of an existing directory path was accepted")
	}
	if !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("case alias refused for the wrong reason: %v", err)
	}
	if err := insertDirectory(t, db, "second", dirID, "assets/new", "op-1", payloadSha); err != nil {
		t.Fatalf("the same id under another root must be accepted: %v", err)
	}
}

func TestProjectFileDirectoryCannotTakeAPathHeldByAFile(t *testing.T) {
	db, _, _ := identityDB(t)
	seedFile(t, db, "instance", "docs/a.json")
	err := insertDirectory(t, db, "instance", dirID, "docs/a.json", "op-1", payloadSha)
	if err == nil {
		t.Fatal("a directory was built over a path a file entry already holds")
	}
	if !strings.Contains(err.Error(), "project file path taken by a file") {
		t.Fatalf("refused for the wrong reason: %v", err)
	}
}

func TestProjectFileEntryCannotTakeAPathHeldByADirectory(t *testing.T) {
	db, _, _ := identityDB(t)
	if err := insertDirectory(t, db, "instance", dirID, "docs/b.json", "op-1", payloadSha); err != nil {
		t.Fatalf("seed directory: %v", err)
	}
	fileID, sourceID := seedSupportingRows(t, db, "instance", "docs/b.json")
	err := insertFileEntryDirectly(t, db, "instance", "docs/b.json", fileID, sourceID)
	if err == nil {
		t.Fatal("a file entry was registered at a path a directory already holds")
	}
	if !strings.Contains(err.Error(), "project file path taken by a directory") {
		t.Fatalf("refused for the wrong reason: %v", err)
	}
}

func TestProjectFileDirectoryIdentitySurvivesAPathChangeButNotAnIdentityChange(t *testing.T) {
	db, _, _ := identityDB(t)
	if err := insertDirectory(t, db, "instance", dirID, "assets/new", "op-1", payloadSha); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := db.Exec(`UPDATE project_file_directories SET path='assets/moved', path_key='assets/moved' WHERE id=?`, dirID); err != nil {
		t.Fatalf("a move changes path and path_key while the id stays: %v", err)
	}
	if got := directoryColumn(t, db, "instance", dirID, "path"); got != "assets/moved" {
		t.Fatalf("path after the move = %q", got)
	}
	for _, statement := range []string{
		`UPDATE project_file_directories SET id='` + dirIDOther + `' WHERE id='` + dirID + `'`,
		`UPDATE project_file_directories SET root_id='second' WHERE id='` + dirID + `'`,
		`UPDATE project_file_directories SET pack_id='nothing' WHERE id='` + dirID + `'`,
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Fatalf("an identity column was rewritten: %s", statement)
		}
	}
}

func TestProjectFileDirectoryRowCannotBeDeletedWhileAnIntentIsPrepared(t *testing.T) {
	db, _, _ := identityDB(t)
	if err := insertDirectory(t, db, "instance", dirID, "assets/new", "op-1", payloadSha); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO project_file_operations(pack_id,root_id,id,path,path_key,intent,status,created_at) VALUES('identity-pack','instance','op-1','assets/new','assets/new','{"ID":"op-1","Path":"assets/new"}','prepared',111)`); err != nil {
		t.Fatalf("seed prepared intent: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM project_file_directories WHERE id=?`, dirID); err == nil {
		t.Fatal("a directory row with an unfinished intent was deleted")
	} else if !strings.Contains(err.Error(), "pending") {
		t.Fatalf("delete refused for the wrong reason: %v", err)
	}
	if _, err := db.Exec(`UPDATE project_file_operations SET status='complete', completed_at=222 WHERE id='op-1'`); err != nil {
		t.Fatalf("complete the intent: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM project_file_directories WHERE id=?`, dirID); err != nil {
		t.Fatalf("once the intent is complete the row must be deletable: %v", err)
	}
}

func TestProjectFileDirectoryChecksRejectUnfitIdentityAndReplayProof(t *testing.T) {
	db, _, _ := identityDB(t)
	cases := []struct {
		name, id, path, origin string
		payload                any
	}{
		{"empty id", "", "a", "op", payloadSha},
		{"id longer than 128", strings.Repeat("x", 129), "a", "op", payloadSha},
		{"empty path", dirID, "", "op", payloadSha},
		{"origin key longer than 128", dirID, "a", strings.Repeat("k", 129), payloadSha},
		{"payload shorter than 64", dirID, "a", "op", strings.Repeat("0", 63)},
		{"payload uppercase", dirID, "a", "op", strings.ToUpper(payloadSha)},
	}
	for _, c := range cases {
		err := insertDirectory(t, db, "instance", c.id, c.path, c.origin, c.payload)
		if err == nil {
			t.Fatalf("%s was accepted", c.name)
		}
		if !strings.Contains(err.Error(), "CHECK") {
			t.Fatalf("%s refused for the wrong reason: %v", c.name, err)
		}
	}
	// A directory created with no intent at all still has to be storable, so both replay
	// columns are optional; an empty string is not "absent".
	if err := insertDirectory(t, db, "instance", dirID, "assets/nullable", "", nil); err != nil {
		t.Fatalf("a directory row without a replay proof must be accepted: %v", err)
	}
	if got := directoryColumn(t, db, "instance", dirID, "origin_key"); got != "" {
		t.Fatalf("origin_key = %q, want NULL", got)
	}
}

func TestProjectFileEntryIDIsUnregisteredUntilTheScanMintsIt(t *testing.T) {
	db, _, _ := identityDB(t)
	seedFile(t, db, "instance", "docs/one.json")
	seedFile(t, db, "instance", "docs/two.json")
	rows, err := db.Query(`SELECT path,entry_id FROM project_file_entries ORDER BY path`)
	if err != nil {
		t.Fatalf("read entry ids: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var seen int
	for rows.Next() {
		var path string
		var id sql.NullString
		if err := rows.Scan(&path, &id); err != nil {
			t.Fatal(err)
		}
		seen++
		if id.Valid {
			t.Fatalf("%s carries entry_id %q, but a migration cannot compute a sha256", path, id.String)
		}
	}
	if seen != 2 {
		t.Fatalf("saw %d entries, want 2 unregistered rows sharing no id", seen)
	}
}

func TestProjectFileEntryIDIsMintedOnceAndNeverRewritten(t *testing.T) {
	db, _, _ := identityDB(t)
	seedFile(t, db, "instance", "docs/a.json")
	if _, err := db.Exec(`UPDATE project_file_entries SET entry_id=? WHERE path='docs/a.json'`, fileEntryID); err != nil {
		t.Fatalf("the registration scan must be able to fill a NULL id: %v", err)
	}
	if _, err := db.Exec(`UPDATE project_file_entries SET entry_id=? WHERE path='docs/a.json'`, "pfile-bb"); err == nil {
		t.Fatal("a minted entry id was rewritten")
	}
	// An update that does not name the column keeps working: the save path rewrites mode and
	// timestamps on the same row all the time.
	if _, err := db.Exec(`UPDATE project_file_entries SET mode=448, updated_at=456 WHERE path='docs/a.json'`); err != nil {
		t.Fatalf("an update that leaves entry_id alone must be allowed: %v", err)
	}
	var kept string
	var mode int
	if err := db.QueryRow(`SELECT entry_id,mode FROM project_file_entries WHERE path='docs/a.json'`).Scan(&kept, &mode); err != nil {
		t.Fatal(err)
	}
	if kept != fileEntryID || mode != 448 {
		t.Fatalf("entry_id=%q mode=%d, want the minted id to survive an ordinary update", kept, mode)
	}
	seedFile(t, db, "instance", "docs/b.json")
	if _, err := db.Exec(`UPDATE project_file_entries SET entry_id=? WHERE path='docs/b.json'`, fileEntryID); err == nil {
		t.Fatal("two files in one root were given the same entry id")
	}
	if _, err := db.Exec(`INSERT INTO project_file_entries(pack_id,root_id,path,path_key,file_id,source_id,mode,modified_at,updated_at,entry_id) SELECT 'identity-pack','second','docs/a.json','docs/a.json',file_id,source_id,mode,modified_at,updated_at,? FROM project_file_entries WHERE root_id='instance' AND path='docs/a.json'`, fileEntryID); err != nil {
		t.Fatalf("the same entry id in another root must be accepted: %v", err)
	}
}

func TestProjectFileDirectoryUpgradeFrom42PreservesEveryExistingRow(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "upgrade42.db")
	dir := t.TempDir()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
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
		if m.version > 42 {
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
	if _, err = db.ExecContext(ctx, `UPDATE packs SET instance_dir=? WHERE id=?`, dir, "older"); err != nil {
		t.Fatal(err)
	}
	if err = repo.RegisterProjectRoot(ctx, ProjectRootRecord{PackID: "older", ID: "instance", Directory: dir, Writable: true, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	seedLegacyProjectFile(t, db, dir, "older", "instance", "docs/kept.json", "kept bytes")
	entries := `SELECT path,path_key,file_id,source_id,mode,modified_at,updated_at FROM project_file_entries ORDER BY path`
	operations := `SELECT id,path,path_key,intent,status,created_at,completed_at FROM project_file_operations ORDER BY id`
	changes := `SELECT sequence,operation_id,path,before_sha256,file_id,status FROM project_file_changes ORDER BY sequence`
	before := map[string]string{entries: dumpTable(t, db, entries), operations: dumpTable(t, db, operations), changes: dumpTable(t, db, changes)}
	if err = migrate(db); err != nil {
		t.Fatalf("upgrade from 42: %v", err)
	}
	var version int
	if err = db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != CurrentSchemaVersion {
		t.Fatalf("schema version after the upgrade = %d, want %d", version, CurrentSchemaVersion)
	}
	for statement, snapshot := range before {
		if got := dumpTable(t, db, statement); got != snapshot {
			t.Fatalf("the upgrade rewrote rows for %s:\nbefore %q\nafter  %q", statement, snapshot, got)
		}
	}
	var rows int
	if err = db.QueryRow(`SELECT count(*) FROM project_file_directories`).Scan(&rows); err != nil {
		t.Fatalf("the directory table must exist after the upgrade: %v", err)
	}
	if rows != 0 {
		t.Fatalf("the upgrade created %d directory rows, want none", rows)
	}
	if err = db.QueryRow(`SELECT count(*) FROM pragma_table_info('project_file_directories') WHERE name IN ('pack_id','root_id','id','path','path_key','origin_key','payload_sha256','created_at')`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 8 {
		t.Fatalf("the upgraded table carries %d of the eight contract columns", rows)
	}
	var nullable int
	if err = db.QueryRow(`SELECT count(*) FROM pragma_table_info('project_file_entries') WHERE name='entry_id' AND "notnull"=0`).Scan(&nullable); err != nil {
		t.Fatal(err)
	}
	if nullable != 1 {
		t.Fatal("entry_id must be a nullable column, because an upgrade cannot mint a sha256")
	}
}

func TestProjectFileDirectoryRowsFollowTheirRootAndCannotNameNothing(t *testing.T) {
	db, _, _ := identityDB(t)
	if err := insertDirectory(t, db, "unbound", dirID, "assets/x", "op-1", payloadSha); err == nil {
		t.Fatal("a directory row for a root that does not exist was accepted")
	}
	if err := insertDirectory(t, db, "instance", dirID, "assets/new", "op-1", payloadSha); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM project_roots WHERE pack_id='identity-pack' AND id='instance'`); err != nil {
		t.Fatalf("deleting the root: %v", err)
	}
	var left int
	if err := db.QueryRow(`SELECT count(*) FROM project_file_directories`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("%d directory rows outlived their root", left)
	}
}

func dumpTable(t *testing.T, db *sql.DB, statement string) string {
	t.Helper()
	rows, err := db.Query(statement)
	if err != nil {
		t.Fatalf("dump %s: %v", statement, err)
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for rows.Next() {
		holders := make([]any, len(columns))
		targets := make([]any, len(columns))
		for i := range holders {
			targets[i] = &holders[i]
		}
		if err := rows.Scan(targets...); err != nil {
			t.Fatal(err)
		}
		parts := make([]string, len(columns))
		for i, holder := range holders {
			parts[i] = fmt.Sprint(holder)
		}
		out = append(out, strings.Join(parts, "|"))
	}
	return strings.Join(out, "\n")
}
