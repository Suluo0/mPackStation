package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrLauncherAlreadyAdmitted refuses automatic replay even when the previous
// task epoch ended. The retained operation/session must be reconciled first.
var ErrLauncherAlreadyAdmitted = fmt.Errorf("%w: launcher operation already admitted", ErrConflict)

type LauncherOperationRecord struct {
	TaskID, Kind, PackID, InputVersion, MinecraftDir, VersionID string
	SessionID                                                   sql.NullString
	Status                                                      string
	AdmittedAt, UpdatedAt                                       int64
}

// AdmitLauncherOperation must share the caller's fenced business transaction.
// A launch's starting session is inserted in that same transaction first.
func (r *Repository) AdmitLauncherOperation(ctx context.Context, rec LauncherOperationRecord) error {
	result, err := r.db.ExecContext(ctx, `INSERT INTO launcher_operations
		(task_id,kind,pack_id,input_version,minecraft_dir,version_id,session_id,status,admitted_at,updated_at)
		VALUES(?,?,?,?,?,?,?,'admitted',?,?) ON CONFLICT(task_id) DO NOTHING`,
		rec.TaskID, rec.Kind, rec.PackID, rec.InputVersion, rec.MinecraftDir, rec.VersionID, rec.SessionID, rec.AdmittedAt, rec.UpdatedAt)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrLauncherAlreadyAdmitted
	}
	return nil
}

func (r *Repository) GetLauncherOperation(ctx context.Context, taskID string) (LauncherOperationRecord, error) {
	var rec LauncherOperationRecord
	err := r.db.QueryRowContext(ctx, `SELECT task_id,kind,pack_id,input_version,minecraft_dir,version_id,session_id,status,admitted_at,updated_at
		FROM launcher_operations WHERE task_id=?`, taskID).Scan(&rec.TaskID, &rec.Kind, &rec.PackID, &rec.InputVersion, &rec.MinecraftDir, &rec.VersionID, &rec.SessionID, &rec.Status, &rec.AdmittedAt, &rec.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return rec, ErrNotFound
	}
	return rec, err
}

// ObserveLauncherOperation belongs to the admitted operation, not to a task
// lease. Its terminal proof may arrive after the queue stopped observing it.
// Unknown cannot erase an already proven start or completed installation.
func (r *Repository) ObserveLauncherOperation(ctx context.Context, taskID, status string, at int64) error {
	if status != "started" && status != "succeeded" && status != "unknown" {
		return ErrInvalidArgument
	}
	_, err := r.db.ExecContext(ctx, `UPDATE launcher_operations SET status=?,updated_at=?
		WHERE task_id=? AND (status='admitted' OR (status='unknown' AND ? IN ('started','succeeded')))`, status, at, taskID, status)
	return err
}

// PendingLauncherInstall is durable admission without a verified install result.
type PendingLauncherInstall struct {
	TaskID, PackID, InputVersion, MinecraftDir, TaskStatus string
}

func (r *Repository) ListPendingLauncherInstalls(ctx context.Context) ([]PendingLauncherInstall, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT o.task_id,o.pack_id,o.input_version,o.minecraft_dir,t.status
		FROM launcher_operations AS o JOIN tasks AS t ON t.id=o.task_id
		WHERE o.kind='launcher_install' AND o.status IN ('admitted','unknown')
		ORDER BY o.admitted_at DESC,o.task_id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PendingLauncherInstall{}
	for rows.Next() {
		var item PendingLauncherInstall
		if err := rows.Scan(&item.TaskID, &item.PackID, &item.InputVersion, &item.MinecraftDir, &item.TaskStatus); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
