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

// A removal retires a location record instead of writing content, so it cannot reuse
// 0035's intent table, whose checks describe bytes being written, and it appends no
// project_file_changes row: that sequence is indexing work whose operation_id belongs to
// project_file_operations and whose pending rows the parse dispatcher would spend on a
// file that no longer exists. 0041's table is the durable intent and the tombstone of the
// removal at the same time.
var _ resourcefs.DeleteJournal = (*ProjectFileJournal)(nil)

func (j *ProjectFileJournal) deleteOperation(ctx context.Context, r *Repository, id string) (resourcefs.DeleteRecord, bool, error) {
	var intent, status string
	err := r.db.QueryRowContext(ctx, `SELECT intent,status FROM project_file_deletes WHERE pack_id=? AND root_id=? AND id=?`, j.packID, j.rootID, id).Scan(&intent, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return resourcefs.DeleteRecord{}, false, nil
	}
	if err != nil {
		return resourcefs.DeleteRecord{}, false, err
	}
	var record resourcefs.DeleteRecord
	if err = json.Unmarshal([]byte(intent), &record.Operation); err != nil {
		return record, false, err
	}
	if err = resourcefs.ValidateDeleteOperation(record.Operation); err != nil {
		return record, false, fmt.Errorf("invalid durable delete intent: %w", err)
	}
	record.Complete = status == "complete"
	return record, true, nil
}

// Delete reads a persisted removal intent including its completion acknowledgement.
func (j *ProjectFileJournal) Delete(ctx context.Context, scope, id string) (resourcefs.DeleteRecord, bool, error) {
	if err := j.authorize(ctx, j.repo, scope, false); err != nil {
		return resourcefs.DeleteRecord{}, false, err
	}
	return j.deleteOperation(ctx, j.repo, id)
}

// PrepareDelete persists the intent before any disk change. The path must be a journaled
// file still holding the content version the caller observed, and no other unfinished
// operation may hold it; nothing here reads or writes the filesystem.
func (j *ProjectFileJournal) PrepareDelete(ctx context.Context, scope string, op resourcefs.DeleteOperation) error {
	if err := resourcefs.ValidateDeleteOperation(op); err != nil {
		return err
	}
	return j.repo.WithTx(ctx, func(tx *Repository) error {
		if err := j.authorize(ctx, tx, scope, true); err != nil {
			return err
		}
		// Removal is the one operation that moves bytes out of the project's sight, so it
		// waits for the same verdict a write or a move waits for.
		if err := j.recoveryGate(ctx, tx); err != nil {
			return err
		}
		record, found, err := j.deleteOperation(ctx, tx, op.ID)
		if err != nil {
			return err
		}
		if found {
			a := record.Operation
			if a.Path != op.Path || a.Revision != op.Revision || a.Size != op.Size || a.Recovery != op.Recovery {
				return resourcefs.ErrConflict
			}
			return nil
		}
		key := strings.ToLower(op.Path)
		unfinished, err := j.unfinishedPaths(ctx, tx, key, key)
		if err != nil {
			return err
		}
		if unfinished != 0 {
			return resourcefs.ErrConflict
		}
		source, known, err := j.entryAt(ctx, tx, op.Path)
		if err != nil {
			return err
		}
		// A file the journal never recorded has no location this store can retire, and a
		// differently cased hit is not a second file: refusing keeps one authority over the
		// path instead of adopting or destroying the other.
		if !known || source.path != op.Path || source.revision != op.Revision || source.size != op.Size {
			return resourcefs.ErrConflict
		}
		intent, err := json.Marshal(op)
		if err != nil {
			return err
		}
		_, err = tx.db.ExecContext(ctx, `INSERT INTO project_file_deletes(pack_id,root_id,id,path,path_key,recovery,revision,size,intent,status,created_at) VALUES(?,?,?,?,?,?,?,?,?,'prepared',?)`, j.packID, j.rootID, op.ID, op.Path, key, op.Recovery, op.Revision, op.Size, string(intent), j.now().UnixMilli())
		return err
	})
}

// CompleteDelete retires the location record, stops indexing work queued for it and
// acknowledges the intent in one transaction. It performs no filesystem work and adds no
// file change row: nothing about the content version changed, it just stopped being here.
func (j *ProjectFileJournal) CompleteDelete(ctx context.Context, scope string, op resourcefs.DeleteOperation, f resourcefs.File) error {
	if err := resourcefs.ValidateDeleteOperation(op); err != nil {
		return err
	}
	if f.Path != op.Path || f.Revision != op.Revision || f.Size != op.Size {
		return resourcefs.ErrConflict
	}
	return j.repo.WithTx(ctx, func(tx *Repository) error {
		if err := j.authorize(ctx, tx, scope, true); err != nil {
			return err
		}
		record, found, err := j.deleteOperation(ctx, tx, op.ID)
		if err != nil {
			return err
		}
		if !found || record.Operation != op {
			return resourcefs.ErrConflict
		}
		if record.Complete {
			return nil
		}
		source, known, err := j.entryAt(ctx, tx, op.Path)
		if err != nil {
			return err
		}
		if !known || source.path != op.Path || source.revision != op.Revision || source.size != op.Size {
			return resourcefs.ErrConflict
		}
		at := j.now().UnixMilli()
		// Indexing work queued for the removed file must not be dispatched: the queue reads
		// pending rows and would open a path that is gone. Rows already claimed by a running
		// task are refused at publish time, which requires a live entry.
		if _, err = tx.db.ExecContext(ctx, `UPDATE project_file_changes SET status='superseded' WHERE pack_id=? AND root_id=? AND path=? AND status='pending'`, j.packID, j.rootID, op.Path); err != nil {
			return err
		}
		// The entry is the location fact and, through the generation input query, the only
		// thing admitting a resource into a catalog: removing it takes the deleted file's
		// contribution with it and retires its accepted parses by cascade. The content
		// version, the source and its primary input stay, so a later save of the same path
		// rebinds to the same authority instead of inventing a second one.
		if _, err = tx.db.ExecContext(ctx, `DELETE FROM project_file_entries WHERE pack_id=? AND root_id=? AND path=?`, j.packID, j.rootID, op.Path); err != nil {
			return err
		}
		// An unchanged imported file can be explicitly registered without
		// changing its original acquisition metadata. Once deleted, retain the
		// source as project history so its cached bytes cannot re-enter assembly.
		if _, err = tx.db.ExecContext(ctx, `UPDATE pack_content_sources
			SET descriptor=json_set(descriptor,'$.project_root_id',?)
			WHERE pack_id=? AND id=?`, j.rootID, j.packID, source.sourceID); err != nil {
			return err
		}
		// Which files a project holds is part of what a generation reports, so the
		// published configuration changes even though no content version did.
		if _, err = tx.db.ExecContext(ctx, `UPDATE packs SET config_revision=config_revision+1,last_edited_at=? WHERE id=?`, at, j.packID); err != nil {
			return err
		}
		if err = tx.AddOutbox(ctx, NewScopedID("project-file-event", j.packID, j.rootID+"\x00delete\x00"+op.ID), j.packID, "project-file", source.sourceID, "project.file.deleted", map[string]any{"rootId": j.rootID, "path": op.Path, "revision": op.Revision, "size": op.Size}, at); err != nil {
			return err
		}
		// The retired identity travels onto the tombstone (0044) so 410 project_file_gone has something
		// to read from after this row is gone. COALESCE keeps a value already recorded, and an entry
		// registered before the minting landed stays anonymous rather than gaining an id at deletion.
		_, err = tx.db.ExecContext(ctx, `UPDATE project_file_deletes SET status='complete',completed_at=?,entry_id=COALESCE(entry_id,?) WHERE pack_id=? AND root_id=? AND id=?`, at, nilIfEmpty(source.entryID), j.packID, j.rootID, op.ID)
		return err
	})
}

// PendingDeletes returns only durable, unacknowledged removals in creation order.
func (j *ProjectFileJournal) PendingDeletes(ctx context.Context, scope string) ([]resourcefs.DeleteOperation, error) {
	if err := j.authorize(ctx, j.repo, scope, false); err != nil {
		return nil, err
	}
	rows, err := j.repo.db.QueryContext(ctx, `SELECT intent FROM project_file_deletes WHERE pack_id=? AND root_id=? AND status='prepared' ORDER BY created_at,id`, j.packID, j.rootID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ops := make([]resourcefs.DeleteOperation, 0)
	for rows.Next() {
		var intent string
		var op resourcefs.DeleteOperation
		if err = rows.Scan(&intent); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(intent), &op); err != nil {
			return nil, err
		}
		if err = resourcefs.ValidateDeleteOperation(op); err != nil {
			return nil, fmt.Errorf("invalid durable intent: %w", err)
		}
		ops = append(ops, op)
	}
	return ops, rows.Err()
}
