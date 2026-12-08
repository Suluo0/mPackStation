package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
)

const projectIndexInvalidOutbox = "project_index_event_invalid"

type ProjectIndexOutboxEvent struct {
	ID, PackID string
	Payload    []byte
	Attempts   int
}

// PendingProjectIndexOutbox reads only events with a local indexing consumer.
// The other event classes remain available as normal transaction evidence.
func (r *Repository) PendingProjectIndexOutbox(ctx context.Context, now int64, limit int) ([]ProjectIndexOutboxEvent, error) {
	if limit < 1 || limit > 100 {
		return nil, ErrInvalidArgument
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT id,COALESCE(pack_id,''),payload,attempts FROM outbox_events
WHERE delivered_at IS NULL AND next_attempt_at<=? AND last_error_code<>?
  AND aggregate_type='project-file' AND event_type IN ('project.file.changed','project.file.moved','project.file.observed')
ORDER BY next_attempt_at,json_extract(payload,'$.sequence'),id LIMIT ?`, now, projectIndexInvalidOutbox, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []ProjectIndexOutboxEvent
	for rows.Next() {
		var event ProjectIndexOutboxEvent
		if err := rows.Scan(&event.ID, &event.PackID, &event.Payload, &event.Attempts); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (r *Repository) ProjectIndexOutboxChange(ctx context.Context, packID string, sequence int64) (UnparsedProjectChange, bool, error) {
	var c UnparsedProjectChange
	var pending bool
	err := r.db.QueryRowContext(ctx, `
SELECT c.pack_id,c.root_id,c.path,f.sha256,c.sequence,c.status='pending' AND c.parse_run_id IS NULL
FROM project_file_changes c JOIN file_objects f ON f.id=c.file_id
WHERE c.pack_id=? AND c.sequence=?`, packID, sequence).
		Scan(&c.PackID, &c.RootID, &c.Path, &c.Revision, &c.Sequence, &pending)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, ErrNotFound
	}
	return c, pending, err
}

func (r *Repository) AcknowledgeProjectIndexOutbox(ctx context.Context, id string, now int64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE outbox_events
SET delivered_at=?,last_attempt_at=?,attempts=attempts+1,last_error_code=''
WHERE id=? AND delivered_at IS NULL`, now, now, id)
	return err
}

func (r *Repository) DelayProjectIndexOutbox(ctx context.Context, id string, attempts int, now, retryAt int64, code string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE outbox_events
SET last_attempt_at=?,next_attempt_at=?,attempts=attempts+1,last_error_code=?
WHERE id=? AND delivered_at IS NULL AND attempts=?`, now, retryAt, code, id, attempts)
	return err
}

// QuarantineProjectIndexOutbox retains a permanently invalid event as
// evidence while allowing the corresponding change to recover from its own
// journal. Retry and quarantine both compare the observed attempt.
func (r *Repository) QuarantineProjectIndexOutbox(ctx context.Context, id string, attempts int, now int64) error {
	return r.DelayProjectIndexOutbox(ctx, id, attempts, now, math.MaxInt64, projectIndexInvalidOutbox)
}

func (r *Repository) PruneDeliveredOutbox(ctx context.Context, cutoff int64) (int64, error) {
	result, err := r.db.ExecContext(ctx, `DELETE FROM outbox_events WHERE id IN (
SELECT id FROM outbox_events WHERE delivered_at IS NOT NULL AND delivered_at <= ?
ORDER BY delivered_at,id LIMIT 256)`, cutoff)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
