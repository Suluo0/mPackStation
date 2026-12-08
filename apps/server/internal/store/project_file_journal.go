package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// ProjectRootRecord is an explicitly authorized, immutable project binding.
// Directory is backend-only and must not be returned by HTTP adapters.
type ProjectRootRecord struct {
	PackID, ID, Directory string
	Writable              bool
	CreatedAt             int64
}

// RegisterProjectRoot binds only the pack's explicitly selected instance.
// It performs no disk access and never silently relocates a recovery journal.
func (r *Repository) RegisterProjectRoot(ctx context.Context, root ProjectRootRecord) error {
	if root.PackID == "" || root.ID == "" || !filepath.IsAbs(root.Directory) || filepath.Clean(root.Directory) != root.Directory {
		return ErrInvalidArgument
	}
	return r.WithTx(ctx, func(tx *Repository) error {
		var bound string
		if err := tx.db.QueryRowContext(ctx, `SELECT instance_dir FROM packs WHERE id=?`, root.PackID).Scan(&bound); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if filepath.Clean(bound) != root.Directory {
			return resourcefs.ErrConflict
		}
		var directory string
		var writable bool
		err := tx.db.QueryRowContext(ctx, `SELECT directory,writable FROM project_roots WHERE pack_id=? AND id=?`, root.PackID, root.ID).Scan(&directory, &writable)
		if err == nil {
			if directory != root.Directory || writable != root.Writable {
				return resourcefs.ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_, err = tx.db.ExecContext(ctx, `INSERT INTO project_roots(pack_id,id,directory,writable,created_at) VALUES(?,?,?,?,?)`, root.PackID, root.ID, root.Directory, root.Writable, root.CreatedAt)
		return err
	})
}

// ProjectFileJournal implements the module's durable Journal over the existing
// database. Each instance is confined to one pack/root; it starts no tasks.
type ProjectFileJournal struct {
	repo           *Repository
	packID, rootID string
	now            func() time.Time
}

var _ resourcefs.Journal = (*ProjectFileJournal)(nil)

// NewProjectFileJournal requires explicit scope and a clock from the host.
func NewProjectFileJournal(repo *Repository, packID, rootID string, now func() time.Time) (*ProjectFileJournal, error) {
	if repo == nil || packID == "" || rootID == "" || now == nil {
		return nil, ErrInvalidArgument
	}
	return &ProjectFileJournal{repo: repo, packID: packID, rootID: rootID, now: now}, nil
}

func (j *ProjectFileJournal) authorize(ctx context.Context, r *Repository, scope string, write bool) error {
	if scope != j.rootID {
		return resourcefs.ErrPath
	}
	var directory, bound string
	var writable bool
	err := r.db.QueryRowContext(ctx, `SELECT r.directory,r.writable,p.instance_dir FROM project_roots r JOIN packs p ON p.id=r.pack_id WHERE r.pack_id=? AND r.id=?`, j.packID, j.rootID).Scan(&directory, &writable, &bound)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if directory != filepath.Clean(bound) {
		return resourcefs.ErrConflict
	}
	if write && !writable {
		return resourcefs.ErrReadOnly
	}
	return nil
}

func (j *ProjectFileJournal) operation(ctx context.Context, r *Repository, id string) (resourcefs.OperationRecord, bool, error) {
	var intent, status string
	var cleaned bool
	err := r.db.QueryRowContext(ctx, `SELECT intent,status,cleanup_at IS NOT NULL FROM project_file_operations WHERE pack_id=? AND root_id=? AND id=?`, j.packID, j.rootID, id).Scan(&intent, &status, &cleaned)
	if errors.Is(err, sql.ErrNoRows) {
		return resourcefs.OperationRecord{}, false, nil
	}
	if err != nil {
		return resourcefs.OperationRecord{}, false, err
	}
	var record resourcefs.OperationRecord
	if err = json.Unmarshal([]byte(intent), &record.Operation); err != nil {
		return record, false, err
	}
	if err = resourcefs.ValidateWriteOperation(record.Operation); err != nil {
		return record, false, err
	}
	record.Complete = status == "complete"
	record.CleanupComplete = cleaned
	return record, true, nil
}

// Operation reads a persisted intent including its completion acknowledgement.
func (j *ProjectFileJournal) Operation(ctx context.Context, scope, id string) (resourcefs.OperationRecord, bool, error) {
	if err := j.authorize(ctx, j.repo, scope, false); err != nil {
		return resourcefs.OperationRecord{}, false, err
	}
	return j.operation(ctx, j.repo, id)
}

// UnfinishedPathsOn counts the prepared write, move and removal intents still holding either path a
// request is about to touch. It is the same count Prepare and PrepareRename check before admitting work,
// exported so the host can name the refusal instead of guessing: a bare resourcefs.ErrConflict says
// nothing about whether the disk's bytes moved or a crashed operation still owns the path, and
// docs/active/api/project-files.md gives those two answers different codes and different retry rules.
func (j *ProjectFileJournal) UnfinishedPathsOn(ctx context.Context, scope, firstPath, secondPath string) (int, error) {
	if firstPath == "" && secondPath == "" {
		return 0, ErrInvalidArgument
	}
	if err := j.authorize(ctx, j.repo, scope, false); err != nil {
		return 0, err
	}
	return j.unfinishedPaths(ctx, j.repo, strings.ToLower(firstPath), strings.ToLower(secondPath))
}

func (j *ProjectFileJournal) current(ctx context.Context, r *Repository, name string) (string, bool, error) {
	var revision, storedPath string
	err := r.db.QueryRowContext(ctx, `SELECT f.sha256,e.path FROM project_file_entries e JOIN file_objects f ON f.id=e.file_id WHERE e.pack_id=? AND e.root_id=? AND e.path_key=?`, j.packID, j.rootID, strings.ToLower(name)).Scan(&revision, &storedPath)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err == nil && storedPath != name {
		return "", false, resourcefs.ErrConflict
	}
	return revision, err == nil, err
}

// Prepare persists the staged intent before a filesystem replacement. Only one
// unfinished write per path is admitted; idempotent callers reuse the original.
func (j *ProjectFileJournal) Prepare(ctx context.Context, scope string, op resourcefs.WriteOperation) error {
	if err := resourcefs.ValidateWriteOperation(op); err != nil {
		return err
	}
	return j.repo.WithTx(ctx, func(tx *Repository) error {
		if err := j.authorize(ctx, tx, scope, true); err != nil {
			return err
		}
		// A root still holding unreconciled intents is not admitted to more work: two
		// operations over one disk could not both be believed, so the sweep decides first.
		if err := j.recoveryGate(ctx, tx); err != nil {
			return err
		}
		old, found, err := j.operation(ctx, tx, op.ID)
		if err != nil {
			return err
		}
		if found {
			a := old.Operation
			if a.Path != op.Path || a.Before != op.Before || a.After != op.After || a.Size != op.Size || a.Mode != op.Mode {
				return resourcefs.ErrConflict
			}
			return nil
		}
		var pending int
		if pending, err = j.unfinishedPaths(ctx, tx, strings.ToLower(op.Path), strings.ToLower(op.Path)); err != nil {
			return err
		}
		if pending != 0 {
			return resourcefs.ErrConflict
		}
		revision, known, err := j.current(ctx, tx, op.Path)
		if err != nil {
			return err
		}
		if known && revision != op.Before {
			return resourcefs.ErrConflict
		}
		if _, err = j.importedSource(ctx, tx, op.Path); err != nil {
			return err
		}
		intent, err := json.Marshal(op)
		if err != nil {
			return err
		}
		_, err = tx.db.ExecContext(ctx, `INSERT INTO project_file_operations(pack_id,root_id,id,path,path_key,intent,status,created_at) VALUES(?,?,?,?,?,?,'prepared',?)`, j.packID, j.rootID, op.ID, op.Path, strings.ToLower(op.Path), string(intent), j.now().UnixMilli())
		return err
	})
}

// Complete atomically acknowledges replacement, maps the current entry into
// file_objects/source_inputs, and records pending indexing with its outbox.
// No hashing, parsing or other filesystem work takes place in the transaction.
func (j *ProjectFileJournal) Complete(ctx context.Context, scope string, op resourcefs.WriteOperation, f resourcefs.File) error {
	if err := resourcefs.ValidateWriteOperation(op); err != nil {
		return err
	}
	if f.Path != op.Path || f.Revision != op.After || f.Size != op.Size {
		return resourcefs.ErrConflict
	}
	return j.repo.WithTx(ctx, func(tx *Repository) error {
		if err := j.authorize(ctx, tx, scope, true); err != nil {
			return err
		}
		record, found, err := j.operation(ctx, tx, op.ID)
		if err != nil {
			return err
		}
		if !found || record.Operation != op {
			return resourcefs.ErrConflict
		}
		if record.Complete {
			return nil
		}
		before, known, err := j.current(ctx, tx, op.Path)
		if err != nil {
			return err
		}
		if known && before != op.Before {
			return resourcefs.ErrConflict
		}
		at := j.now().UnixMilli()
		// A same-content save with an existing entry needs only its acknowledgement.
		if !known || op.Before != op.After {
			fileID, err := tx.projectFileObject(ctx, op.After, op.Size, at)
			if err != nil {
				return err
			}
			sourceID, err := j.bindSource(ctx, tx, op.Path, fileID, at)
			if err != nil {
				return err
			}
			// entry_id is minted for the path and this content version, and the conflict clause keeps
			// whatever the row already carries: a rewrite updates the version, never the identity.
			// A row the registration scan has not reached has NULL here, so this is also the one place
			// where such a row picks up an id, and 0043:53 refuses only a rewrite of a minted one.
			_, err = tx.db.ExecContext(ctx, `INSERT INTO project_file_entries(pack_id,root_id,path,path_key,file_id,source_id,mode,modified_at,updated_at,entry_id) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(pack_id,root_id,path) DO UPDATE SET file_id=excluded.file_id,source_id=excluded.source_id,mode=excluded.mode,modified_at=excluded.modified_at,updated_at=excluded.updated_at,entry_id=COALESCE(project_file_entries.entry_id,excluded.entry_id)`, j.packID, j.rootID, op.Path, strings.ToLower(op.Path), fileID, sourceID, op.Mode, f.ModifiedAt.UnixMilli(), at, projectFileEntryID(j.packID, j.rootID, op.Path, op.After))
			if err != nil {
				return err
			}
			result, err := tx.db.ExecContext(ctx, `INSERT INTO project_file_changes(pack_id,root_id,operation_id,path,before_sha256,file_id,created_at) VALUES(?,?,?,?,?,?,?)`, j.packID, j.rootID, op.ID, op.Path, op.Before, fileID, at)
			if err != nil {
				return err
			}
			seq, err := result.LastInsertId()
			if err != nil {
				return err
			}
			// Keep the last published generation for explicitly stale reads. Its old
			// config_revision cannot be mistaken for the new current file selection.
			if _, err = tx.db.ExecContext(ctx, `UPDATE packs SET config_revision=config_revision+1,last_edited_at=? WHERE id=?`, at, j.packID); err != nil {
				return err
			}
			if err = tx.AddOutbox(ctx, NewScopedID("project-file-event", j.packID, j.rootID+"\x00"+op.ID), j.packID, "project-file", sourceID, "project.file.changed", map[string]any{"rootId": j.rootID, "path": op.Path, "revision": op.After, "sequence": seq}, at); err != nil {
				return err
			}
		}
		_, err = tx.db.ExecContext(ctx, `UPDATE project_file_operations SET status='complete',completed_at=? WHERE pack_id=? AND root_id=? AND id=?`, at, j.packID, j.rootID, op.ID)
		return err
	})
}

func (r *Repository) projectFileObject(ctx context.Context, revision string, size, at int64) (string, error) {
	id := NewScopedID("file", revision, "")
	if _, err := r.db.ExecContext(ctx, `INSERT INTO file_objects(id,sha256,size_bytes,created_at) VALUES(?,?,?,?) ON CONFLICT(sha256) DO NOTHING`, id, revision, size, at); err != nil {
		return "", err
	}
	var storedSize int64
	if err := r.db.QueryRowContext(ctx, `SELECT id,size_bytes FROM file_objects WHERE sha256=?`, revision).Scan(&id, &storedSize); err != nil {
		return "", err
	}
	if storedSize != size {
		return "", resourcefs.ErrConflict
	}
	return id, nil
}

func (j *ProjectFileJournal) importedSource(ctx context.Context, r *Repository, name string) (string, error) {
	// Reuse an already imported non-mod assembly source for this project path.
	// Reject ambiguity rather than registering a second authority for the file.
	// Existing inputs have no Unicode-normalized path key. Stream metadata to
	// apply the same portable key rule; never read resource definitions/bodies.
	rows, err := r.db.QueryContext(ctx, `SELECT s.id,i.logical_path FROM pack_content_sources s JOIN source_inputs i ON i.pack_id=s.pack_id AND i.source_id=s.id WHERE s.pack_id=? AND s.selection_id IS NULL AND i.input_no=0 AND json_extract(s.descriptor,'$.assembly_asset')=1`, j.packID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	id := ""
	for rows.Next() {
		var candidate, storedPath string
		if err = rows.Scan(&candidate, &storedPath); err != nil {
			return "", err
		}
		if strings.ToLower(storedPath) != strings.ToLower(name) {
			continue
		}
		if id != "" || storedPath != name {
			return "", resourcefs.ErrConflict
		}
		id = candidate
	}
	return id, rows.Err()
}

func (j *ProjectFileJournal) bindSource(ctx context.Context, r *Repository, name, fileID string, at int64) (string, error) {
	id, err := j.importedSource(ctx, r, name)
	if err != nil {
		return "", err
	}
	if id != "" {
		// A modified imported file is now a local override. Its old download
		// locator and SHA-512 describe the previous bytes, not the new input.
		if _, err = r.db.ExecContext(ctx, `UPDATE pack_content_sources SET descriptor=json_remove(json_set(descriptor,'$.project_root_id',?,'$.local_override',1),'$.download_url','$.sha512') WHERE pack_id=? AND id=? AND EXISTS(SELECT 1 FROM source_inputs WHERE pack_id=? AND source_id=? AND input_no=0 AND file_id<>?)`, j.rootID, j.packID, id, j.packID, id, fileID); err != nil {
			return "", err
		}
	} else {
		id = NewScopedID("project-source", j.packID, j.rootID+"\x00"+name)
		desc, _ := json.Marshal(map[string]any{"assembly_asset": true, "required": true, "project_root_id": j.rootID})
		if _, err = r.db.ExecContext(ctx, `INSERT INTO pack_content_sources(pack_id,id,kind,display_name,descriptor,created_at) VALUES(?,?,'document',?,?,?)`, j.packID, id, filepath.Base(name), string(desc), at); err != nil {
			return "", err
		}
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO source_inputs(pack_id,source_id,input_no,file_id,role,logical_path,provenance) VALUES(?,?,0,?,'primary',?,'{"verified":true}') ON CONFLICT(pack_id,source_id,input_no) DO UPDATE SET file_id=excluded.file_id,logical_path=excluded.logical_path,provenance=excluded.provenance`, j.packID, id, fileID, name)
	return id, err
}

// Pending returns only durable, unacknowledged mutations in creation order.
func (j *ProjectFileJournal) Pending(ctx context.Context, scope string) ([]resourcefs.WriteOperation, error) {
	if err := j.authorize(ctx, j.repo, scope, false); err != nil {
		return nil, err
	}
	rows, err := j.repo.db.QueryContext(ctx, `SELECT intent FROM project_file_operations WHERE pack_id=? AND root_id=? AND status='prepared' ORDER BY created_at,id`, j.packID, j.rootID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ops := make([]resourcefs.WriteOperation, 0)
	for rows.Next() {
		var intent string
		var op resourcefs.WriteOperation
		if err = rows.Scan(&intent); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(intent), &op); err != nil {
			return nil, err
		}
		if err = resourcefs.ValidateWriteOperation(op); err != nil {
			return nil, fmt.Errorf("invalid durable intent: %w", err)
		}
		ops = append(ops, op)
	}
	return ops, rows.Err()
}

// ProjectFileChangeRecord is a versioned pending input, not a parsed resource.
type ProjectFileChangeRecord struct {
	Sequence                                            int64
	RootID, OperationID, Path, Before, Revision, Status string
	CreatedAt                                           int64
}

// ListProjectFileChanges reads a bounded pack-scoped change sequence. Consumers
// use pending events with their existing durable task/fencing adapter.
func (r *Repository) ListProjectFileChanges(ctx context.Context, packID string, after int64, limit int) ([]ProjectFileChangeRecord, error) {
	if packID == "" || after < 0 || limit < 1 || limit > 200 {
		return nil, ErrInvalidArgument
	}
	rows, err := r.db.QueryContext(ctx, `SELECT c.sequence,c.root_id,COALESCE(c.operation_id,c.observation_id),c.path,c.before_sha256,f.sha256,c.status,c.created_at FROM project_file_changes c JOIN file_objects f ON f.id=c.file_id WHERE c.pack_id=? AND c.sequence>? ORDER BY c.sequence LIMIT ?`, packID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	changes := make([]ProjectFileChangeRecord, 0)
	for rows.Next() {
		var c ProjectFileChangeRecord
		if err = rows.Scan(&c.Sequence, &c.RootID, &c.OperationID, &c.Path, &c.Before, &c.Revision, &c.Status, &c.CreatedAt); err != nil {
			return nil, err
		}
		changes = append(changes, c)
	}
	return changes, rows.Err()
}

// CountPendingProjectFileChanges reports how many change rows this pack still carries as backlog.
// "pending" is the absence of a newer same-path verdict, not an index-readiness claim: a parse run
// can already be attached to the row (ProjectParseStore.PublishFile sets parse_run_id at
// project_file_parse.go:133 and leaves the status alone) and nothing in production ever writes
// "indexed". Superseded evidence is history rather
// than backlog, so this count and the rows the sequence reader returns agree by construction.
// The index project_file_changes_pending (pack_id,status,sequence) serves it, and unlike the list
// it carries no cursor, because the backlog is a property of the pack.
func (r *Repository) CountPendingProjectFileChanges(ctx context.Context, packID string) (int, error) {
	if packID == "" {
		return 0, ErrInvalidArgument
	}
	var pending int
	if err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM project_file_changes WHERE pack_id=? AND status='pending'`, packID).Scan(&pending); err != nil {
		return 0, err
	}
	return pending, nil
}
