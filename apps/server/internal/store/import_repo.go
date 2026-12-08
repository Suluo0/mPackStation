package store

import (
	"context"
	"database/sql"
	"fmt"
)

type ImportPreviewRecord struct {
	ID, TokenHash, InputHash, Source, StagedPath        string
	ConsumedTaskID, ResultPackID                        string
	InputFixed                                          bool
	ExpiresAt, ConsumedAt, CreatedAt, ResultCompletedAt sql.NullInt64
}

const importPreviewCols = `id,token_hash,input_hash,source,staged_path,expires_at,consumed_at,created_at,consumed_task_id,input_fixed,result_pack_id,result_completed_at`

func (r *Repository) CreateImportPreview(ctx context.Context, p ImportPreviewRecord) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO import_previews(id,token_hash,input_hash,source,staged_path,expires_at,consumed_at,created_at,input_fixed)
		VALUES(?,?,?,?,?,?,?,?,?)`, p.ID, p.TokenHash, p.InputHash, p.Source, p.StagedPath, p.ExpiresAt.Int64, nullInt64Arg(p.ConsumedAt), p.CreatedAt.Int64, p.InputFixed)
	if err != nil {
		return fmt.Errorf("create import preview: %w", err)
	}
	return nil
}

func (r *Repository) GetImportPreview(ctx context.Context, id string) (ImportPreviewRecord, error) {
	var p ImportPreviewRecord
	err := r.db.QueryRowContext(ctx, `SELECT `+importPreviewCols+` FROM import_previews WHERE id=?`, id).Scan(
		&p.ID, &p.TokenHash, &p.InputHash, &p.Source, &p.StagedPath, &p.ExpiresAt, &p.ConsumedAt,
		&p.CreatedAt, &p.ConsumedTaskID, &p.InputFixed, &p.ResultPackID, &p.ResultCompletedAt)
	if err == sql.ErrNoRows {
		return ImportPreviewRecord{}, ErrNotFound
	}
	if err != nil {
		return ImportPreviewRecord{}, fmt.Errorf("get import preview: %w", err)
	}
	return p, nil
}

// BindImportPreviewTask runs in the task submission transaction. Replaying the
// same task is safe, but competing task IDs must roll back their submission.
func (r *Repository) BindImportPreviewTask(ctx context.Context, id, tokenHash, inputHash, taskID string, now int64) error {
	res, err := r.db.ExecContext(ctx, `UPDATE import_previews SET consumed_at=COALESCE(consumed_at,?), consumed_task_id=?
		WHERE id=? AND token_hash=? AND input_hash=? AND
			((consumed_at IS NULL AND expires_at>?) OR consumed_task_id=?)`, now, taskID, id, tokenHash, inputHash, now, taskID)
	if err != nil {
		return fmt.Errorf("bind import task: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return nil
}

func (r *Repository) BindImportResult(ctx context.Context, previewID, taskID, packID string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE import_previews SET result_pack_id=?
		WHERE id=? AND consumed_task_id=? AND result_pack_id IN ('',?)`, packID, previewID, taskID, packID)
	if err != nil {
		return fmt.Errorf("bind import result: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return nil
}

func (r *Repository) CompleteImportResult(ctx context.Context, previewID, taskID, packID string, now int64) error {
	res, err := r.db.ExecContext(ctx, `UPDATE import_previews SET result_completed_at=?
		WHERE id=? AND consumed_task_id=? AND result_pack_id=? AND result_completed_at IS NULL`, now, previewID, taskID, packID)
	if err != nil {
		return fmt.Errorf("complete import: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return nil
}

func (r *Repository) LegacyImportResult(ctx context.Context, taskID string) (string, error) {
	var packID string
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(pack_id,'') FROM audit_events
		WHERE request_id=? AND action='pack.create' ORDER BY created_at,id LIMIT 1`, "task:"+taskID).Scan(&packID)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if packID == "" {
		return "", ErrNotFound
	}
	return packID, nil
}

func nullInt64Arg(v sql.NullInt64) any {
	if v.Valid {
		return v.Int64
	}
	return nil
}

// HasOriginalImportDigest decides only whether the stored operation binds
// this exact archive to this pack. A legacy path-and-size hash cannot match
// the SHA-256 of newly read archive bytes.
func (r *Repository) HasOriginalImportDigest(ctx context.Context, packID, digest string) (bool, error) {
	var matched bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM import_previews p WHERE p.source='local_zip' AND p.input_hash=?
		AND p.consumed_task_id<>'' AND (
			p.result_pack_id=? OR (p.result_pack_id='' AND EXISTS (
				SELECT 1 FROM audit_events a WHERE a.pack_id=? AND a.action='pack.create'
				AND a.request_id='task:'||p.consumed_task_id))
		)
	)`, digest, packID, packID).Scan(&matched)
	return matched, err
}
