package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// A move has one durable intent table of its own because 0035 requires every
// journaled intent to name a single $.Path. Nothing here records content: the
// intent names two paths and the content version that travels between them.
var _ resourcefs.RenameJournal = (*ProjectFileJournal)(nil)

// projectFileEntry is the location fact a move re-keys, read from one path key.
type projectFileEntry struct {
	path, fileID, sourceID, revision, entryID string
	size, mode, modifiedAt                    int64
}

func (j *ProjectFileJournal) renameOperation(ctx context.Context, r *Repository, id string) (resourcefs.RenameRecord, bool, error) {
	var intent, status string
	err := r.db.QueryRowContext(ctx, `SELECT intent,status FROM project_file_renames WHERE pack_id=? AND root_id=? AND id=?`, j.packID, j.rootID, id).Scan(&intent, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return resourcefs.RenameRecord{}, false, nil
	}
	if err != nil {
		return resourcefs.RenameRecord{}, false, err
	}
	var record resourcefs.RenameRecord
	if err = json.Unmarshal([]byte(intent), &record.Operation); err != nil {
		return record, false, err
	}
	if err = resourcefs.ValidateRenameOperation(record.Operation); err != nil {
		return record, false, fmt.Errorf("invalid durable rename intent: %w", err)
	}
	record.Complete = status == "complete"
	return record, true, nil
}

// Rename reads a persisted move intent including its completion acknowledgement.
func (j *ProjectFileJournal) Rename(ctx context.Context, scope, id string) (resourcefs.RenameRecord, bool, error) {
	if err := j.authorize(ctx, j.repo, scope, false); err != nil {
		return resourcefs.RenameRecord{}, false, err
	}
	return j.renameOperation(ctx, j.repo, id)
}

// entryAt resolves one path key to its entry and content version. path_key is only
// an index: a root holds one spelling per path, so a differently cased hit is a
// conflict rather than a second file the store would have to arbitrate.
func (j *ProjectFileJournal) entryAt(ctx context.Context, r *Repository, name string) (projectFileEntry, bool, error) {
	var e projectFileEntry
	err := r.db.QueryRowContext(ctx, `SELECT e.path,e.file_id,e.source_id,o.sha256,o.size_bytes,e.mode,e.modified_at,IFNULL(e.entry_id,'') FROM project_file_entries e JOIN file_objects o ON o.id=e.file_id WHERE e.pack_id=? AND e.root_id=? AND e.path_key=?`, j.packID, j.rootID, strings.ToLower(name)).Scan(&e.path, &e.fileID, &e.sourceID, &e.revision, &e.size, &e.mode, &e.modifiedAt, &e.entryID)
	if errors.Is(err, sql.ErrNoRows) {
		return projectFileEntry{}, false, nil
	}
	if err != nil {
		return projectFileEntry{}, false, err
	}
	return e, true, nil
}

// unfinishedPaths counts the write, move and removal intents still holding either path.
// One unfinished operation per path keeps recovery decidable: two intents for the
// same file could not both be applied without guessing which one the host meant. Every
// intent kind consults all three tables, so admitting work cannot depend on which of the
// three callers happened to arrive first.
func (j *ProjectFileJournal) unfinishedPaths(ctx context.Context, r *Repository, fromKey, toKey string) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM project_file_operations WHERE pack_id=? AND root_id=? AND status='prepared' AND path_key IN (?,?)) + (SELECT count(*) FROM project_file_renames WHERE pack_id=? AND root_id=? AND status='prepared' AND (from_key IN (?,?) OR to_key IN (?,?))) + (SELECT count(*) FROM project_file_deletes WHERE pack_id=? AND root_id=? AND status='prepared' AND path_key IN (?,?))
		+ (SELECT count(*) FROM project_file_directory_creates WHERE pack_id=? AND root_id=? AND status='prepared' AND path_key IN (?,?))`, j.packID, j.rootID, fromKey, toKey, j.packID, j.rootID, fromKey, toKey, fromKey, toKey, j.packID, j.rootID, fromKey, toKey, j.packID, j.rootID, fromKey, toKey).Scan(&count)
	return count, err
}

// PrepareRename persists the intent before any disk change. The source must be a
// journaled file still holding the content version the caller observed, and the
// destination must be free; nothing here reads or writes the filesystem.
func (j *ProjectFileJournal) PrepareRename(ctx context.Context, scope string, op resourcefs.RenameOperation) error {
	if err := resourcefs.ValidateRenameOperation(op); err != nil {
		return err
	}
	return j.repo.WithTx(ctx, func(tx *Repository) error {
		if err := j.authorize(ctx, tx, scope, true); err != nil {
			return err
		}
		// The same lifecycle admission as a write: a root whose journal has not been
		// reconciled against its disk cannot take on a move over that disk.
		if err := j.recoveryGate(ctx, tx); err != nil {
			return err
		}
		record, found, err := j.renameOperation(ctx, tx, op.ID)
		if err != nil {
			return err
		}
		if found {
			a := record.Operation
			if a.From != op.From || a.To != op.To || a.Revision != op.Revision || a.Size != op.Size {
				return resourcefs.ErrConflict
			}
			return nil
		}
		fromKey, toKey := strings.ToLower(op.From), strings.ToLower(op.To)
		unfinished, err := j.unfinishedPaths(ctx, tx, fromKey, toKey)
		if err != nil {
			return err
		}
		if unfinished != 0 {
			return resourcefs.ErrConflict
		}
		source, known, err := j.entryAt(ctx, tx, op.From)
		if err != nil {
			return err
		}
		// A file the journal never recorded has no location this store can re-key.
		// Refusing keeps one authority over the path instead of adopting it silently.
		if !known || source.path != op.From || source.revision != op.Revision || source.size != op.Size {
			return resourcefs.ErrConflict
		}
		target, exists, err := j.entryAt(ctx, tx, op.To)
		if err != nil {
			return err
		}
		// The only entry allowed at the destination is the source row itself, which is
		// a pure re-spelling of one file rather than a move onto other content.
		if exists && target.path != op.From {
			return resourcefs.ErrConflict
		}
		intent, err := json.Marshal(op)
		if err != nil {
			return err
		}
		_, err = tx.db.ExecContext(ctx, `INSERT INTO project_file_renames(pack_id,root_id,id,from_path,from_key,to_path,to_key,intent,status,created_at) VALUES(?,?,?,?,?,?,?,?,'prepared',?)`, j.packID, j.rootID, op.ID, op.From, fromKey, op.To, toKey, string(intent), j.now().UnixMilli())
		return err
	})
}

// CompleteRename re-keys the entry, the source's primary input and any unfinished
// indexing work in one transaction, then acknowledges the intent. It performs no
// filesystem work and adds no file change row: the bytes never changed.
func (j *ProjectFileJournal) CompleteRename(ctx context.Context, scope string, op resourcefs.RenameOperation, f resourcefs.File) error {
	if err := resourcefs.ValidateRenameOperation(op); err != nil {
		return err
	}
	if f.Path != op.To || f.Revision != op.Revision || f.Size != op.Size {
		return resourcefs.ErrConflict
	}
	return j.repo.WithTx(ctx, func(tx *Repository) error {
		if err := j.authorize(ctx, tx, scope, true); err != nil {
			return err
		}
		record, found, err := j.renameOperation(ctx, tx, op.ID)
		if err != nil {
			return err
		}
		if !found || record.Operation != op {
			return resourcefs.ErrConflict
		}
		if record.Complete {
			return nil
		}
		source, known, err := j.entryAt(ctx, tx, op.From)
		if err != nil {
			return err
		}
		if !known || source.path != op.From || source.revision != op.Revision || source.size != op.Size {
			return resourcefs.ErrConflict
		}
		target, exists, err := j.entryAt(ctx, tx, op.To)
		if err != nil {
			return err
		}
		if exists && target.path != op.From {
			return resourcefs.ErrConflict
		}
		var logical, role string
		err = tx.db.QueryRowContext(ctx, `SELECT logical_path,role FROM source_inputs WHERE pack_id=? AND source_id=? AND input_no=0`, j.packID, source.sourceID).Scan(&logical, &role)
		if errors.Is(err, sql.ErrNoRows) {
			return resourcefs.ErrConflict
		}
		if err != nil {
			return err
		}
		if logical != op.From {
			return resourcefs.ErrConflict
		}
		var taken int
		if err = tx.db.QueryRowContext(ctx, `SELECT count(*) FROM source_inputs WHERE pack_id=? AND source_id=? AND role=? AND logical_path=?`, j.packID, source.sourceID, role, op.To).Scan(&taken); err != nil {
			return err
		}
		if taken != 0 {
			return resourcefs.ErrConflict
		}
		at := j.now().UnixMilli()
		// A queued task already captured this path and sequence. Keep its history
		// immutable and retire it; the new path requires a new task identity.
		if _, err = tx.db.ExecContext(ctx, `UPDATE project_file_changes SET status='superseded' WHERE pack_id=? AND root_id=? AND path=? AND status='pending'`, j.packID, j.rootID, op.From); err != nil {
			return err
		}
		// Removing the old row retires the accepted parses of the previous location by
		// cascade: they describe a file that was read from somewhere else.
		if _, err = tx.db.ExecContext(ctx, `DELETE FROM project_file_entries WHERE pack_id=? AND root_id=? AND path=?`, j.packID, j.rootID, op.From); err != nil {
			return err
		}
		// The row is re-keyed, not re-registered: whatever identity it carried comes with it, and a
		// row that carries none stays unregistered rather than picking one up mid-move.
		if _, err = tx.db.ExecContext(ctx, `INSERT INTO project_file_entries(pack_id,root_id,path,path_key,file_id,source_id,mode,modified_at,updated_at,entry_id) VALUES(?,?,?,?,?,?,?,?,?,?)`, j.packID, j.rootID, op.To, strings.ToLower(op.To), source.fileID, source.sourceID, source.mode, source.modifiedAt, at, nilIfEmpty(source.entryID)); err != nil {
			return err
		}
		if _, err = tx.db.ExecContext(ctx, `UPDATE source_inputs SET logical_path=? WHERE pack_id=? AND source_id=? AND input_no=0`, op.To, j.packID, source.sourceID); err != nil {
			return err
		}
		sequence, err := j.recordMovedPathObservation(ctx, tx, op, source, at)
		if err != nil {
			return err
		}
		// The moved path is part of what a generation reports, so the published
		// configuration changes even though no content version did.
		if _, err = tx.db.ExecContext(ctx, `UPDATE packs SET config_revision=config_revision+1,last_edited_at=? WHERE id=?`, at, j.packID); err != nil {
			return err
		}
		if err = tx.AddOutbox(ctx, NewScopedID("project-file-event", j.packID, j.rootID+"\x00move\x00"+op.ID), j.packID, "project-file", source.sourceID, "project.file.moved", map[string]any{"rootId": j.rootID, "from": op.From, "path": op.To, "revision": op.Revision, "sequence": sequence}, at); err != nil {
			return err
		}
		_, err = tx.db.ExecContext(ctx, `UPDATE project_file_renames SET status='complete',completed_at=? WHERE pack_id=? AND root_id=? AND id=?`, at, j.packID, j.rootID, op.ID)
		return err
	})
}

// PendingRenames returns only durable, unacknowledged moves in creation order.
func (j *ProjectFileJournal) PendingRenames(ctx context.Context, scope string) ([]resourcefs.RenameOperation, error) {
	if err := j.authorize(ctx, j.repo, scope, false); err != nil {
		return nil, err
	}
	rows, err := j.repo.db.QueryContext(ctx, `SELECT intent FROM project_file_renames WHERE pack_id=? AND root_id=? AND status='prepared' ORDER BY created_at,id`, j.packID, j.rootID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ops := make([]resourcefs.RenameOperation, 0)
	for rows.Next() {
		var intent string
		var op resourcefs.RenameOperation
		if err = rows.Scan(&intent); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(intent), &op); err != nil {
			return nil, err
		}
		if err = resourcefs.ValidateRenameOperation(op); err != nil {
			return nil, fmt.Errorf("invalid durable intent: %w", err)
		}
		ops = append(ops, op)
	}
	return ops, rows.Err()
}
