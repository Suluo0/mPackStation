package store

import (
	"context"
	"encoding/json"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

var _ resourcefs.WriteCleanupJournal = (*ProjectFileJournal)(nil)

type ProjectWriteCleanup struct {
	Root      ProjectRootRecord
	Operation resourcefs.WriteOperation
}

func (r *Repository) DueProjectWriteCleanup(ctx context.Context, now int64, limit int) ([]ProjectWriteCleanup, error) {
	if limit < 1 || limit > 64 {
		return nil, ErrInvalidArgument
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT o.pack_id,o.root_id,r.directory,r.writable,o.intent
FROM project_file_operations o
JOIN project_roots r ON r.pack_id=o.pack_id AND r.id=o.root_id
JOIN packs p ON p.id=r.pack_id AND p.instance_dir=r.directory
WHERE o.status='complete' AND o.cleanup_at IS NULL AND o.cleanup_retry_at<=? AND r.writable=1
ORDER BY o.cleanup_retry_at,o.pack_id,o.root_id,o.id LIMIT ?`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var due []ProjectWriteCleanup
	for rows.Next() {
		var candidate ProjectWriteCleanup
		var intent string
		if err := rows.Scan(&candidate.Root.PackID, &candidate.Root.ID, &candidate.Root.Directory, &candidate.Root.Writable, &intent); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(intent), &candidate.Operation); err != nil {
			return nil, err
		}
		if err := resourcefs.ValidateWriteOperation(candidate.Operation); err != nil {
			return nil, err
		}
		due = append(due, candidate)
	}
	return due, rows.Err()
}

func (j *ProjectFileJournal) MarkWriteCleanup(ctx context.Context, scope, id string) error {
	return j.repo.WithTx(ctx, func(tx *Repository) error {
		if err := j.authorize(ctx, tx, scope, true); err != nil {
			return err
		}
		_, err := tx.db.ExecContext(ctx, `UPDATE project_file_operations SET cleanup_at=?
WHERE pack_id=? AND root_id=? AND id=? AND status='complete' AND cleanup_at IS NULL`, j.now().UnixMilli(), j.packID, j.rootID, id)
		return err
	})
}

func (r *Repository) DelayProjectWriteCleanup(ctx context.Context, packID, rootID, id string, retryAt int64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE project_file_operations SET cleanup_retry_at=?
WHERE pack_id=? AND root_id=? AND id=? AND status='complete' AND cleanup_at IS NULL`, retryAt, packID, rootID, id)
	return err
}
