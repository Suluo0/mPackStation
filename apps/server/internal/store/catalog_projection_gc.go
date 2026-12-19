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
  AND (EXISTS(SELECT 1 FROM catalog_entries e WHERE e.pack_id=g.pack_id AND e.generation_id=g.id)
       OR EXISTS(SELECT 1 FROM catalog_term_bases b WHERE b.pack_id=g.pack_id AND b.generation_id=g.id))
ORDER BY g.finished_at,g.pack_id,g.id LIMIT 1`, cutoff).Scan(&pack, &generation)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return r.releaseProjectionRows(ctx, pack, generation)
}

// PruneSupersededCatalogProjection retains diagnostics and source identities.
// Retire a cursor atomically with the first batch, never return a partial page.
// A building or published child keeps its entire base available.
func (r *Repository) PruneSupersededCatalogProjection(ctx context.Context, cutoff, now int64) (int64, error) {
	if _, ok := r.db.(*sql.Tx); !ok {
		var n int64
		err := r.WithTx(ctx, func(tx *Repository) error {
			var err error
			n, err = tx.PruneSupersededCatalogProjection(ctx, cutoff, now)
			return err
		})
		return n, err
	}
	var pack, generation string
	err := r.db.QueryRowContext(ctx, `SELECT g.pack_id,g.id FROM catalog_generations g JOIN packs p ON p.id=g.pack_id
WHERE g.status='superseded' AND g.superseded_at<=? AND g.id<>COALESCE(p.current_generation_id,'')
 AND NOT EXISTS(SELECT 1 FROM catalog_term_bases b WHERE b.pack_id=g.pack_id AND b.base_id=g.id)
 AND (g.retired_at IS NULL OR EXISTS(SELECT 1 FROM catalog_entries e WHERE e.pack_id=g.pack_id AND e.generation_id=g.id))
ORDER BY g.superseded_at,g.pack_id,g.id LIMIT 1`, cutoff).Scan(&pack, &generation)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if _, err = r.db.ExecContext(ctx, `UPDATE catalog_generations SET retired_at=COALESCE(retired_at,?) WHERE pack_id=? AND id=?`, now, pack, generation); err != nil {
		return 0, err
	}
	return r.releaseProjectionRows(ctx, pack, generation)
}

// PruneReleasedRecipeBodies only removes bodies that have lost their final
// binding. During publication body registration may precede its binding.
func (r *Repository) PruneReleasedRecipeBodies(ctx context.Context, cutoff int64) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM catalog_recipe_bodies WHERE sha256 IN (
 SELECT c.sha256 FROM catalog_recipe_body_gc c WHERE c.released_at<=?
 AND NOT EXISTS(SELECT 1 FROM catalog_generations WHERE status='building')
 AND NOT EXISTS(SELECT 1 FROM catalog_recipe_body_bindings b WHERE b.sha256=c.sha256)
 ORDER BY c.released_at,c.sha256 LIMIT 256)`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repository) releaseProjectionRows(ctx context.Context, pack, generation string) (int64, error) {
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
			return fmt.Errorf("release projection rows in %s: %w", table, err)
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
	for _, table := range []string{"catalog_query_name_orders", "catalog_query_terms", "catalog_query_recipe_refs", "catalog_entries"} {
		if err := removeRows(table); err != nil {
			return 0, err
		}
	}
	if _, err := r.db.ExecContext(ctx, `DELETE FROM catalog_term_bases WHERE pack_id=? AND generation_id=? AND NOT EXISTS(SELECT 1 FROM catalog_entries e WHERE e.pack_id=? AND e.generation_id=?)`, pack, generation, pack, generation); err != nil {
		return 0, err
	}
	return budget - remaining, nil
}
