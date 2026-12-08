package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// ErrProjectFileRecoveryRequired reports that a project root still holds file intents this
// process has not reconciled against the disk. It is a lifecycle refusal about the root, not
// a conflict about one path: the durable intents stay readable and the replay stays allowed,
// only new work waits for the sweep to give its verdict.
var ErrProjectFileRecoveryRequired = errors.New("project file recovery required")

// ProjectFileUnfinishedRoot names one project root holding unacknowledged file intents.
type ProjectFileUnfinishedRoot struct {
	PackID, RootID           string
	Writes, Renames, Deletes int
}

// UnfinishedProjectFileRoots reports every root holding a prepared write, move or removal
// intent. One query over all three tables is the point: a sweep that inherited a caller's
// idea of which kind of operation crashed would replay half a root and call it recovered.
// The result carries at most one row per root, so it is bounded by how many project roots
// hold stuck work rather than by how many files a pack contains.
func (r *Repository) UnfinishedProjectFileRoots(ctx context.Context) ([]ProjectFileUnfinishedRoot, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT b.pack_id,b.root_id,(SELECT count(*) FROM project_file_operations o WHERE o.pack_id=b.pack_id AND o.root_id=b.root_id AND o.status='prepared'),(SELECT count(*) FROM project_file_renames n WHERE n.pack_id=b.pack_id AND n.root_id=b.root_id AND n.status='prepared'),(SELECT count(*) FROM project_file_deletes d WHERE d.pack_id=b.pack_id AND d.root_id=b.root_id AND d.status='prepared') FROM (SELECT pack_id,root_id FROM project_file_operations WHERE status='prepared' UNION SELECT pack_id,root_id FROM project_file_renames WHERE status='prepared' UNION SELECT pack_id,root_id FROM project_file_deletes WHERE status='prepared') b ORDER BY b.pack_id,b.root_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roots := make([]ProjectFileUnfinishedRoot, 0)
	for rows.Next() {
		var root ProjectFileUnfinishedRoot
		if err = rows.Scan(&root.PackID, &root.RootID, &root.Writes, &root.Renames, &root.Deletes); err != nil {
			return nil, err
		}
		roots = append(roots, root)
	}
	return roots, rows.Err()
}

// ProjectFileRecoveryRecord is the lifecycle verdict about one project root: reconciling
// while a sweep holds it, clear once its intents are settled, blocked when the disk and the
// journal cannot both be believed. The counts are what this pass found unfinished and what
// it replayed, so a status can be reported without re-reading the intent tables.
type ProjectFileRecoveryRecord struct {
	PackID, RootID           string
	Status, Reason, Detail   string
	Writes, Renames, Deletes int
	Applied                  int
	StartedAt, UpdatedAt     int64
}

// SetProjectFileRecovery writes or replaces that verdict. It touches no filesystem and
// starts no work; the table's own checks are what keep an impossible combination — a cleared
// root blaming an external conflict, a blocked root with no cause, a pass claiming to have
// replayed more than it found — from becoming a status someone else would repeat.
func (r *Repository) SetProjectFileRecovery(ctx context.Context, rec ProjectFileRecoveryRecord) error {
	if rec.PackID == "" || rec.RootID == "" || rec.StartedAt < 0 || rec.UpdatedAt < rec.StartedAt {
		return ErrInvalidArgument
	}
	return r.WithTx(ctx, func(tx *Repository) error {
		_, err := tx.db.ExecContext(ctx, `INSERT INTO project_file_recovery(pack_id,root_id,status,reason,detail,writes,renames,deletes,applied,started_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(pack_id,root_id) DO UPDATE SET status=excluded.status,reason=excluded.reason,detail=excluded.detail,writes=excluded.writes,renames=excluded.renames,deletes=excluded.deletes,applied=excluded.applied,started_at=excluded.started_at,updated_at=excluded.updated_at`, rec.PackID, rec.RootID, rec.Status, rec.Reason, rec.Detail, rec.Writes, rec.Renames, rec.Deletes, rec.Applied, rec.StartedAt, rec.UpdatedAt)
		return err
	})
}

// UnresolvedProjectFileRecoveries lists the verdicts that still refuse their root: a pass in
// progress and a conflict nobody has settled. A cleared verdict is history and stays out of
// the sweep's way.
//
// This is the other half of the sweep's scope. A root can lose every prepared intent while
// its verdict row stays reconciling or blocked — the pass that settled them could not record
// the result — and a root listed only by its intents would then never be revisited, leaving a
// verdict that outlives the work it was written for.
func (r *Repository) UnresolvedProjectFileRecoveries(ctx context.Context) ([]ProjectFileRecoveryRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT pack_id,root_id,status,reason,detail,writes,renames,deletes,applied,started_at,updated_at FROM project_file_recovery WHERE status<>'clear' ORDER BY pack_id,root_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	verdicts := make([]ProjectFileRecoveryRecord, 0)
	for rows.Next() {
		var rec ProjectFileRecoveryRecord
		if err = rows.Scan(&rec.PackID, &rec.RootID, &rec.Status, &rec.Reason, &rec.Detail, &rec.Writes, &rec.Renames, &rec.Deletes, &rec.Applied, &rec.StartedAt, &rec.UpdatedAt); err != nil {
			return nil, err
		}
		verdicts = append(verdicts, rec)
	}
	return verdicts, rows.Err()
}

// ProjectFileRecovery reads the current verdict for one root.
func (r *Repository) ProjectFileRecovery(ctx context.Context, packID, rootID string) (ProjectFileRecoveryRecord, bool, error) {
	var rec ProjectFileRecoveryRecord
	err := r.db.QueryRowContext(ctx, `SELECT pack_id,root_id,status,reason,detail,writes,renames,deletes,applied,started_at,updated_at FROM project_file_recovery WHERE pack_id=? AND root_id=?`, packID, rootID).Scan(&rec.PackID, &rec.RootID, &rec.Status, &rec.Reason, &rec.Detail, &rec.Writes, &rec.Renames, &rec.Deletes, &rec.Applied, &rec.StartedAt, &rec.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectFileRecoveryRecord{}, false, nil
	}
	if err != nil {
		return ProjectFileRecoveryRecord{}, false, err
	}
	return rec, true, nil
}

// recoveryGate is the admission half of the lifecycle entry point. Absence means the sweep
// never reported this root, which is the ordinary case and must not lock a pack out of its
// own files. Only a verdict that has not been reached yet refuses, and it refuses before the
// per-path guard so a caller sees the recovery rather than a phantom conflict on its path.
func (j *ProjectFileJournal) recoveryGate(ctx context.Context, r *Repository) error {
	var status string
	err := r.db.QueryRowContext(ctx, `SELECT status FROM project_file_recovery WHERE pack_id=? AND root_id=?`, j.packID, j.rootID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	switch status {
	case "clear":
		return nil
	case "blocked":
		return resourcefs.ErrRecoveryConflict
	case "reconciling":
		return ErrProjectFileRecoveryRequired
	default:
		return fmt.Errorf("%w: unknown project file recovery status %q", ErrInvalidArgument, status)
	}
}
