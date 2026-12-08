package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// FailInterruptedCatalogPublications runs during exclusive host startup,
// before the worker can open a new generation. A process crash cannot run the
// publisher's normal deferred failure handler.
func (r *Repository) FailInterruptedCatalogPublications(ctx context.Context, now int64) (int64, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE catalog_generations
SET status='failed',finished_at=?,diagnostics=json_set(diagnostics,'$.failure','interrupted_before_publish')
WHERE status='building' AND NOT EXISTS(
 SELECT 1 FROM packs WHERE packs.id=catalog_generations.pack_id AND packs.current_generation_id=catalog_generations.id)`, now)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

// PruneFailedCatalogProjection releases one bounded batch of derived rows
// from a failed, unpublished generation. The generation's source inputs and
// diagnostics remain available for incident diagnosis.
func (r *Repository) PruneFailedCatalogProjection(ctx context.Context, cutoff int64) (int64, error) {
	var pack, generation string
	err := r.db.QueryRowContext(ctx, `
SELECT g.pack_id,g.id FROM catalog_generations g JOIN packs p ON p.id=g.pack_id
WHERE g.status='failed' AND g.finished_at<=?
  AND g.id<>COALESCE(p.current_generation_id,'')
  AND EXISTS(SELECT 1 FROM catalog_entries e WHERE e.pack_id=g.pack_id AND e.generation_id=g.id)
ORDER BY g.finished_at,g.pack_id,g.id LIMIT 1`, cutoff).Scan(&pack, &generation)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	const budget int64 = 4096
	remaining := budget
	removeRows := func(table string) error {
		if remaining <= 0 {
			return nil
		}
		result, err := r.db.ExecContext(ctx, `DELETE FROM `+table+` WHERE rowid IN (
SELECT rowid FROM `+table+` WHERE pack_id=? AND generation_id=? ORDER BY rowid LIMIT ?)`,
			pack, generation, remaining)
		if err != nil {
			return fmt.Errorf("release failed generation rows in %s: %w", table, err)
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		remaining -= count
		return nil
	}
	for _, table := range catalogProjectionCleanup {
		if err := removeRows(table); err != nil {
			return 0, err
		}
	}
	if err := removeRows("catalog_entries"); err != nil {
		return 0, err
	}
	return budget - remaining, nil
}
