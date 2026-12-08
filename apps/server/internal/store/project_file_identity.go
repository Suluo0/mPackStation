package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// The identity ports behind docs/active/api/project-files.md. A caller names one entry with an id it
// learned from a list or a write, so the store has to answer questions a path-keyed row cannot answer
// on its own: which entry carries this id, which path does that id live at now, and which of a listed
// page's paths are registered at all. Directories are the other half: they have no bytes to point at,
// so their row is registered by the host rather than written as a consequence of a content change.
//
// Identity is minted once and then only ever read back. A move re-keys the row and carries the id over,
// so the id a client holds survives the path change that is its whole point.

const maxProjectFileIdentityPaths = 500

var (
	ErrProjectFileEntryNotFound     = fmt.Errorf("%w: project file entry not found", ErrNotFound)
	ErrProjectFileDirectoryNotFound = fmt.Errorf("%w: project file directory not found", ErrNotFound)
	ErrProjectFileRootNotFound      = fmt.Errorf("%w: project file root is not bound", ErrNotFound)
	ErrProjectFileDirectoryConflict = fmt.Errorf("%w: project file directory path or replay key conflicts", ErrConflict)
)

// ProjectFileEntryRecord is one registered file entry: where it sits now, what bytes it holds, and
// whether those bytes have been accepted by a parser. OperationID is the intent behind the newest change
// row at the entry's current path. A move re-points only the rows that are still pending
// (project_file_rename.go:200), so an entry whose change row had already been superseded reports no
// write intent at its new location rather than one recorded against the path it left.
type ProjectFileEntryRecord struct {
	EntryID, Path, FileID, SourceID, Revision, OperationID string
	Size, Mode, ModifiedAt                                 int64
	Indexed                                                bool
}

// ProjectFileDirectoryRecord is one registered directory. An empty OriginKey or PayloadSHA256 means the
// column is NULL: no intent is known to have created this directory, which is a different fact from an
// intent whose payload hash was the empty string.
type ProjectFileDirectoryRecord struct {
	PackID, RootID, DirectoryID, Path string
	OriginKey, PayloadSHA256          string
	CreatedAt                         int64
}

// projectFileEntryID mints a file entry's identity from the path it was first registered at and that
// registration's content version. The content version is part of the input so a file deleted and
// re-created with different bytes at the same path gets a fresh id instead of inheriting one a client
// may still be holding. The value is stored once and never recomputed, so neither a rewrite nor a move
// changes it.
func projectFileEntryID(packID, rootID, path, revision string) string {
	return NewScopedID("pfile", packID, rootID+"\x00"+path+"\x00"+revision)
}

// NewProjectFileDirectoryID is the host's half of directory registration: ids are minted here so one
// rule produces them, whether a POST created the directory or a scan is learning it from disk.
func NewProjectFileDirectoryID(packID, rootID, path string) string {
	return NewScopedID("pdir", packID, rootID+"\x00"+path)
}

const projectFileEntryColumns = `e.path,IFNULL(e.entry_id,''),e.file_id,e.source_id,f.sha256,f.size_bytes,e.mode,e.modified_at,` +
	`IFNULL((SELECT COALESCE(c.operation_id,c.observation_id) FROM project_file_changes c WHERE c.pack_id=e.pack_id AND c.root_id=e.root_id AND c.path=e.path ORDER BY c.sequence DESC LIMIT 1),''),` +
	`EXISTS(SELECT 1 FROM project_file_parses p WHERE p.pack_id=e.pack_id AND p.root_id=e.root_id AND p.path=e.path AND p.file_id=e.file_id)`

const projectFileDirectoryColumns = `path,IFNULL(origin_key,''),IFNULL(payload_sha256,''),created_at`

type identityRowScanner interface{ Scan(...any) error }

func scanProjectFileEntry(row identityRowScanner) (ProjectFileEntryRecord, error) {
	var e ProjectFileEntryRecord
	err := row.Scan(&e.Path, &e.EntryID, &e.FileID, &e.SourceID, &e.Revision, &e.Size, &e.Mode, &e.ModifiedAt, &e.OperationID, &e.Indexed)
	return e, err
}

func scanProjectFileDirectoryWithID(row identityRowScanner, rec *ProjectFileDirectoryRecord) error {
	return row.Scan(&rec.Path, &rec.OriginKey, &rec.PayloadSHA256, &rec.CreatedAt, &rec.DirectoryID)
}

// ProjectFileEntryByID resolves one registered file entry inside one root. An id from another root is
// not found rather than a match: identity is scoped, and a lookup that ignored root_id would let a
// caller address a file in a directory it was never bound to.
func (r *Repository) ProjectFileEntryByID(ctx context.Context, packID, rootID, entryID string) (ProjectFileEntryRecord, error) {
	if packID == "" || rootID == "" || entryID == "" || len(entryID) > 128 {
		return ProjectFileEntryRecord{}, ErrInvalidArgument
	}
	e, err := scanProjectFileEntry(r.db.QueryRowContext(ctx, `SELECT `+projectFileEntryColumns+` FROM project_file_entries e JOIN file_objects f ON f.id=e.file_id WHERE e.pack_id=? AND e.root_id=? AND e.entry_id=?`, packID, rootID, entryID))
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectFileEntryRecord{}, ErrProjectFileEntryNotFound
	}
	if err != nil {
		return ProjectFileEntryRecord{}, err
	}
	return e, nil
}

func (r *Repository) projectFileDirectory(ctx context.Context, packID, rootID, clause, value string) (ProjectFileDirectoryRecord, error) {
	rec := ProjectFileDirectoryRecord{PackID: packID, RootID: rootID}
	err := scanProjectFileDirectoryWithID(r.db.QueryRowContext(ctx, `SELECT `+projectFileDirectoryColumns+`,id FROM project_file_directories WHERE pack_id=? AND root_id=? AND `+clause, packID, rootID, value), &rec)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectFileDirectoryRecord{}, ErrProjectFileDirectoryNotFound
	}
	if err != nil {
		return ProjectFileDirectoryRecord{}, err
	}
	return rec, nil
}

// ProjectFileDirectoryByID resolves one registered directory. An unknown id and an id that belongs to
// another root both answer ErrProjectFileDirectoryNotFound: the caller's question is whether this id
// addresses something here, and that is the only honest answer for the ones that do not.
func (r *Repository) ProjectFileDirectoryByID(ctx context.Context, packID, rootID, directoryID string) (ProjectFileDirectoryRecord, error) {
	if packID == "" || rootID == "" || directoryID == "" || len(directoryID) > 128 {
		return ProjectFileDirectoryRecord{}, ErrInvalidArgument
	}
	return r.projectFileDirectory(ctx, packID, rootID, "id=?", directoryID)
}

// ProjectFileDirectoryByPath matches on path_key, the one folded spelling the table is unique by, and
// reports the stored spelling in the record, so a differently cased request finds the same directory
// rather than a second one. There is no length cap here even though the id guard has one: 0043 bounds
// a directory path only by length>0, so a deep path a registration accepted must stay resolvable.
func (r *Repository) ProjectFileDirectoryByPath(ctx context.Context, packID, rootID, path string) (ProjectFileDirectoryRecord, error) {
	if packID == "" || rootID == "" || path == "" {
		return ProjectFileDirectoryRecord{}, ErrInvalidArgument
	}
	return r.projectFileDirectory(ctx, packID, rootID, "path_key=?", strings.ToLower(path))
}

// RegisterProjectFileDirectory stores the identity of a directory the host has just created or learned,
// and is the replay answer for a repeated POST: the same origin key with the same payload returns the row
// written the first time and creates nothing.
//
// It writes one row and touches no filesystem, which is what lets the service call this after
// CreateDirectory succeeded without undoing a disk change when the row is refused.
func (r *Repository) RegisterProjectFileDirectory(ctx context.Context, rec ProjectFileDirectoryRecord) (ProjectFileDirectoryRecord, bool, error) {
	if rec.PackID == "" || rec.RootID == "" || rec.DirectoryID == "" || len(rec.DirectoryID) > 128 || rec.CreatedAt <= 0 {
		return ProjectFileDirectoryRecord{}, false, ErrInvalidArgument
	}
	// The module owns what a legal project path is, and the store refuses through the same function
	// rather than a second set of rules that could disagree about a name like CON.
	if err := resourcefs.ValidatePath(rec.Path); err != nil {
		return ProjectFileDirectoryRecord{}, false, ErrInvalidArgument
	}
	if len(rec.OriginKey) > 128 || (rec.OriginKey == "" && rec.PayloadSHA256 != "") {
		return ProjectFileDirectoryRecord{}, false, ErrInvalidArgument
	}
	if rec.PayloadSHA256 != "" && (len(rec.PayloadSHA256) != 64 || !isLowerHex(rec.PayloadSHA256)) {
		return ProjectFileDirectoryRecord{}, false, ErrInvalidArgument
	}
	var bound int
	if err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM project_roots WHERE pack_id=? AND id=?`, rec.PackID, rec.RootID).Scan(&bound); err != nil {
		return ProjectFileDirectoryRecord{}, false, err
	}
	if bound == 0 {
		return ProjectFileDirectoryRecord{}, false, ErrProjectFileRootNotFound
	}
	key := strings.ToLower(rec.Path)
	if rec.OriginKey != "" {
		stored, ambiguous, err := r.projectFileDirectoryByOrigin(ctx, rec)
		if err != nil {
			return ProjectFileDirectoryRecord{}, false, err
		}
		if ambiguous {
			return ProjectFileDirectoryRecord{}, false, ErrProjectFileDirectoryConflict
		}
		// One key with two different payloads is a caller reusing a key for other work, and there is
		// no third answer: neither the first request's result nor the second's may be returned.
		if stored != nil && stored.PayloadSHA256 != rec.PayloadSHA256 {
			return ProjectFileDirectoryRecord{}, false, ErrProjectFileDirectoryConflict
		}
		if stored != nil {
			return *stored, true, nil
		}
	}
	existing := ProjectFileDirectoryRecord{PackID: rec.PackID, RootID: rec.RootID}
	err := scanProjectFileDirectoryWithID(r.db.QueryRowContext(ctx, `SELECT `+projectFileDirectoryColumns+`,id FROM project_file_directories WHERE pack_id=? AND root_id=? AND path_key=?`, rec.PackID, rec.RootID, key), &existing)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err = r.db.ExecContext(ctx, `INSERT INTO project_file_directories(pack_id,root_id,id,path,path_key,origin_key,payload_sha256,created_at) VALUES(?,?,?,?,?,?,?,?)`,
			rec.PackID, rec.RootID, rec.DirectoryID, rec.Path, key, nilIfEmpty(rec.OriginKey), nilIfEmpty(rec.PayloadSHA256), rec.CreatedAt); err != nil {
			if isProjectFileDirectoryRefusal(err) {
				return ProjectFileDirectoryRecord{}, false, ErrProjectFileDirectoryConflict
			}
			return ProjectFileDirectoryRecord{}, false, err
		}
		return rec, false, nil
	}
	if err != nil {
		return ProjectFileDirectoryRecord{}, false, err
	}
	// The same path under the id that already answers for it is the replay a caller gets after losing
	// a response. A second id for one path is a conflict, not a rename: a registered directory's
	// identity is immutable, so nothing here rewrites it to match a new request.
	if existing.DirectoryID != rec.DirectoryID {
		return ProjectFileDirectoryRecord{}, false, ErrProjectFileDirectoryConflict
	}
	return existing, true, nil
}

// ProjectFileDirectoryByOrigin reads the directory one idempotency key already produced. It is the same
// lookup RegisterProjectFileDirectory runs before it inserts, exported so a host can settle a replay —
// or refuse a key reused for other work — before it creates anything on disk. A question about the key
// cannot be answered by the path-keyed ports: the row a key made may sit at another path than the one a
// later request names.
func (r *Repository) ProjectFileDirectoryByOrigin(ctx context.Context, packID, rootID, originKey string) (*ProjectFileDirectoryRecord, bool, error) {
	if packID == "" || rootID == "" || originKey == "" || len(originKey) > 128 {
		return nil, false, ErrInvalidArgument
	}
	return r.projectFileDirectoryByOrigin(ctx, ProjectFileDirectoryRecord{PackID: packID, RootID: rootID, OriginKey: originKey})
}

// projectFileDirectoryByOrigin returns the row an idempotency key already produced, if any. Two rows
// under one key is a state nothing in this port creates, so it is reported as ambiguous rather than
// resolved by whichever sort order happened to put one first.
func (r *Repository) projectFileDirectoryByOrigin(ctx context.Context, rec ProjectFileDirectoryRecord) (*ProjectFileDirectoryRecord, bool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+projectFileDirectoryColumns+`,id FROM project_file_directories WHERE pack_id=? AND root_id=? AND origin_key=? ORDER BY created_at,id`, rec.PackID, rec.RootID, rec.OriginKey)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rows.Close() }()
	var found *ProjectFileDirectoryRecord
	var seen int
	for rows.Next() {
		candidate := ProjectFileDirectoryRecord{PackID: rec.PackID, RootID: rec.RootID}
		if err = scanProjectFileDirectoryWithID(rows, &candidate); err != nil {
			return nil, false, err
		}
		seen++
		if seen == 1 {
			stored := candidate
			found = &stored
		}
	}
	if err = rows.Err(); err != nil {
		return nil, false, err
	}
	return found, seen > 1, nil
}

// ProjectFileIdentitiesByPaths answers a whole listed page in two passes, one over the entry rows and one
// over the directory rows. The maps are keyed by each path exactly as it was requested, so the caller
// reads back with the keys it asked with while the record carries the stored spelling. A path nobody
// registered is absent from both maps: that absence is the difference between "no id yet" and an id that
// happens to be empty.
func (r *Repository) ProjectFileIdentitiesByPaths(ctx context.Context, packID, rootID string, paths []string) (map[string]ProjectFileEntryRecord, map[string]ProjectFileDirectoryRecord, error) {
	files := map[string]ProjectFileEntryRecord{}
	dirs := map[string]ProjectFileDirectoryRecord{}
	if packID == "" || rootID == "" || len(paths) > maxProjectFileIdentityPaths {
		return nil, nil, ErrInvalidArgument
	}
	requested := map[string][]string{}
	for _, path := range paths {
		if err := resourcefs.ValidatePath(path); err != nil {
			return nil, nil, ErrInvalidArgument
		}
		key := strings.ToLower(path)
		requested[key] = append(requested[key], path)
	}
	if len(requested) == 0 {
		return files, dirs, nil
	}
	keys := make([]string, 0, len(requested))
	for key := range requested {
		keys = append(keys, key)
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(keys)), ",")
	args := append([]any{packID, rootID}, anyStrings(keys)...)

	rows, err := r.db.QueryContext(ctx, `SELECT e.path_key,`+projectFileEntryColumns+` FROM project_file_entries e JOIN file_objects f ON f.id=e.file_id WHERE e.pack_id=? AND e.root_id=? AND e.path_key IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var key string
		var e ProjectFileEntryRecord
		if err = rows.Scan(&key, &e.Path, &e.EntryID, &e.FileID, &e.SourceID, &e.Revision, &e.Size, &e.Mode, &e.ModifiedAt, &e.OperationID, &e.Indexed); err != nil {
			return nil, nil, err
		}
		for _, path := range requested[key] {
			files[path] = e
		}
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}

	drows, err := r.db.QueryContext(ctx, `SELECT path_key,`+projectFileDirectoryColumns+`,id FROM project_file_directories WHERE pack_id=? AND root_id=? AND path_key IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = drows.Close() }()
	for drows.Next() {
		var key string
		d := ProjectFileDirectoryRecord{PackID: packID, RootID: rootID}
		if err = drows.Scan(&key, &d.Path, &d.OriginKey, &d.PayloadSHA256, &d.CreatedAt, &d.DirectoryID); err != nil {
			return nil, nil, err
		}
		for _, path := range requested[key] {
			dirs[path] = d
		}
	}
	if err = drows.Err(); err != nil {
		return nil, nil, err
	}
	return files, dirs, nil
}

// ProjectFileGoneRecord is the newest completed removal that retired one entry id. RegisteredAt is when
// the intent was written and CompletedAt when the bytes were collected; OperationID is the intent itself,
// which is what a caller reasons about when it wants to know whether the removal has settled.
type ProjectFileGoneRecord struct {
	EntryID, OperationID, Path, Revision string
	Size, RegisteredAt, CompletedAt      int64
}

// ProjectFileGoneByEntryID answers the question 0041's path-keyed intent could not: has this exact
// identity already been removed? A false here is not the same fact as "never existed", because the live
// entry is a separate lookup -- a path deleted and then re-created with byte-identical content re-mints
// the same id and is live again. Callers therefore ask for the entry first and report 410 only when
// nothing live answers but this row does.
func (r *Repository) ProjectFileGoneByEntryID(ctx context.Context, packID, rootID, entryID string) (ProjectFileGoneRecord, bool, error) {
	if packID == "" || rootID == "" || entryID == "" || len(entryID) > 128 {
		return ProjectFileGoneRecord{}, false, ErrInvalidArgument
	}
	var g ProjectFileGoneRecord
	err := r.db.QueryRowContext(ctx, `SELECT entry_id,id,path,revision,size,created_at,IFNULL(completed_at,0) FROM project_file_deletes WHERE pack_id=? AND root_id=? AND entry_id=? AND status='complete' ORDER BY created_at DESC,id DESC LIMIT 1`, packID, rootID, entryID).
		Scan(&g.EntryID, &g.OperationID, &g.Path, &g.Revision, &g.Size, &g.RegisteredAt, &g.CompletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectFileGoneRecord{}, false, nil
	}
	if err != nil {
		return ProjectFileGoneRecord{}, false, err
	}
	return g, true, nil
}

func isProjectFileDirectoryRefusal(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "unique") || strings.Contains(text, "project file path taken") || strings.Contains(text, "foreign key")
}

func nilIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func anyStrings(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

func isLowerHex(value string) bool {
	if value == "" {
		return false
	}
	for _, c := range value {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}
