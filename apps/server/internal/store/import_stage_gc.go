package store

import "context"

type ImportStageForGC struct {
	ID, Path, SHA256 string
}

const collectibleImportStage = `p.input_fixed=1 AND p.staged_path<>''
 AND (p.result_completed_at<=? OR (p.consumed_at IS NULL AND p.expires_at<=?))
 AND NOT EXISTS(SELECT 1 FROM import_previews other
  WHERE other.id<>p.id AND other.staged_path=p.staged_path
  AND NOT (other.input_fixed=1 AND (COALESCE(other.result_completed_at<=?,0)
    OR (other.consumed_at IS NULL AND other.expires_at<=?))))`

// ListCollectibleImportStages identifies service-owned copies past their grace
// period. Consumed previews whose task can still resume keep their input.
func (r *Repository) ListCollectibleImportStages(ctx context.Context, cutoff int64) ([]ImportStageForGC, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT p.id,p.staged_path,p.input_hash FROM import_previews p
 WHERE `+collectibleImportStage+` ORDER BY COALESCE(p.result_completed_at,p.expires_at),p.id LIMIT 64`, cutoff, cutoff, cutoff, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var stages []ImportStageForGC
	for rows.Next() {
		var stage ImportStageForGC
		if err := rows.Scan(&stage.ID, &stage.Path, &stage.SHA256); err != nil {
			return nil, err
		}
		stages = append(stages, stage)
	}
	return stages, rows.Err()
}

// ImportStageStillCollectible rechecks the receipt, grace period and all
// references while the worker owns the SQLite writer.
func (r *Repository) ImportStageStillCollectible(ctx context.Context, stage ImportStageForGC, cutoff int64) (bool, error) {
	var eligible bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM import_previews p
 WHERE p.id=? AND p.staged_path=? AND p.input_hash=? AND `+collectibleImportStage+`)`,
		stage.ID, stage.Path, stage.SHA256, cutoff, cutoff, cutoff, cutoff).Scan(&eligible)
	return eligible, err
}

// ForgetCollectedImportStage clears the reclaimed path while retaining the
// preview's input identity, task and outcome for replay and provenance.
func (r *Repository) ForgetCollectedImportStage(ctx context.Context, stage ImportStageForGC, cutoff int64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE import_previews AS p SET staged_path=''
 WHERE p.id=? AND p.staged_path=? AND p.input_hash=? AND `+collectibleImportStage, stage.ID, stage.Path, stage.SHA256, cutoff, cutoff, cutoff, cutoff)
	return err
}
