package store

import (
	"context"
	"database/sql"
)

// RunSessionRecord is one launch of the game. It outlives the launch task by
// design: the task finishes as soon as the process is up, the session lives
// until the game exits (migrations/0031).
type RunSessionRecord struct {
	ID           string
	PackID       string
	MinecraftDir string
	VersionID    string
	PID          int
	Status       string // starting | running | exited | failed
	StartedAt    int64
	EndedAt      *int64
	ExitCode     *int
	Error        string
}

// CreateRunSession inserts a fresh session in the starting state.
func (r *Repository) CreateRunSession(ctx context.Context, rec RunSessionRecord) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO run_sessions(id,pack_id,minecraft_dir,version_id,pid,status,started_at,ended_at,exit_code,error)
		VALUES(?,?,?,?,?,?,?,?,?,?)`,
		rec.ID, rec.PackID, rec.MinecraftDir, rec.VersionID, rec.PID, rec.Status,
		rec.StartedAt, rec.EndedAt, rec.ExitCode, rec.Error)
	return err
}

// UpdateRunSessionStatus advances status, pid, exit code and error in one go.
func (r *Repository) UpdateRunSessionStatus(ctx context.Context, id, status string, pid int, exitCode *int, endedAt *int64, errText string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE run_sessions SET status=?, pid=?, exit_code=?, ended_at=?, error=? WHERE id=?`,
		status, pid, exitCode, endedAt, errText, id)
	return err
}

// GetRunSession reads one session by id.
func (r *Repository) GetRunSession(ctx context.Context, id string) (RunSessionRecord, error) {
	return r.queryRunSession(ctx, `WHERE id=?`, id)
}

// ListRunSessions returns sessions for a pack, newest first. Empty packID means
// "every session", which is what the run bar falls back to when no pack is open.
func (r *Repository) ListRunSessions(ctx context.Context, packID string, limit int) ([]RunSessionRecord, error) {
	if limit <= 0 {
		limit = 20
	}
	clause := "WHERE 1=1"
	args := []any{}
	if packID != "" {
		clause += " AND pack_id=?"
		args = append(args, packID)
	}
	clause += " ORDER BY started_at DESC LIMIT ?"
	args = append(args, limit)
	return r.queryRunSessions(ctx, clause, args...)
}

func (r *Repository) queryRunSession(ctx context.Context, clause string, args ...any) (RunSessionRecord, error) {
	rows, err := r.queryRunSessions(ctx, clause, args...)
	if err != nil {
		return RunSessionRecord{}, err
	}
	if len(rows) == 0 {
		return RunSessionRecord{}, ErrNotFound
	}
	return rows[0], nil
}

func (r *Repository) queryRunSessions(ctx context.Context, clause string, args ...any) ([]RunSessionRecord, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id,pack_id,minecraft_dir,version_id,pid,status,started_at,ended_at,exit_code,error
		 FROM run_sessions `+clause, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunSessionRecord{}
	for rows.Next() {
		var rec RunSessionRecord
		var ended sql.NullInt64
		var code sql.NullInt64
		if err := rows.Scan(&rec.ID, &rec.PackID, &rec.MinecraftDir, &rec.VersionID, &rec.PID,
			&rec.Status, &rec.StartedAt, &ended, &code, &rec.Error); err != nil {
			return nil, err
		}
		if ended.Valid {
			v := ended.Int64
			rec.EndedAt = &v
		}
		if code.Valid {
			v := int(code.Int64)
			rec.ExitCode = &v
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}
