package store

import "context"

const modCatalogRefreshEvent = "mod.catalog.refresh"

// RecordModCatalogRefresh persists a change for a pack that has used or
// requested mod analysis. Built-in Minecraft resources alone do not opt in.
func (r *Repository) RecordModCatalogRefresh(ctx context.Context, packID, modID, eventID string, at int64) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO outbox_events(id,pack_id,aggregate_type,aggregate_id,event_type,payload,next_attempt_at,created_at)
SELECT ?,id,'pack_mod',?,?,'{}',?,?
FROM packs p
WHERE p.id=? AND p.status='active' AND (
  EXISTS(SELECT 1 FROM catalog_generations g
    JOIN catalog_generation_sources b ON b.pack_id=g.pack_id AND b.generation_id=g.id
    JOIN pack_content_sources s ON s.pack_id=b.pack_id AND s.id=b.source_id
    JOIN pack_mod_selections v ON v.pack_id=s.pack_id AND v.id=s.selection_id
    JOIN pack_mods m ON m.pack_id=v.pack_id AND m.id=v.pack_mod_id
    WHERE g.pack_id=p.id AND g.status IN ('ready','superseded') AND b.run_id IS NOT NULL AND m.origin<>'builtin')
  OR EXISTS(SELECT 1 FROM pack_mod_selections v
    JOIN pack_content_sources s ON s.pack_id=v.pack_id AND s.selection_id=v.id
    JOIN parse_runs r ON r.pack_id=s.pack_id AND r.source_id=s.id
    WHERE v.pack_id=p.id AND v.pack_mod_id=? AND r.execution_status='succeeded')
  OR EXISTS(SELECT 1 FROM tasks t WHERE t.pack_id=p.id AND t.kind='parse_mod_content' AND t.status<>'canceled'
    AND coalesce(json_extract(t.payload,'$.selection_refresh'),0)=0
    AND (json_extract(t.payload,'$.modId')=? OR
      (json_extract(t.payload,'$.batch')=1 AND (
        coalesce(json_array_length(t.payload,'$.mod_ids'),0)=0 OR
        EXISTS(SELECT 1 FROM json_each(t.payload,'$.mod_ids') j WHERE j.value=?)))))
)`, eventID, modID, modCatalogRefreshEvent, at, at, packID, modID, modID, modID)
	return err
}

// ModCatalogRefresh groups the pending selection changes for one current pack revision.
type ModCatalogRefresh struct {
	PackID         string
	ConfigRevision int64
}

const listModCatalogRefreshesSQL = `
SELECT p.id,p.config_revision FROM (
 SELECT DISTINCT pack_id FROM outbox_events INDEXED BY idx_mod_catalog_refresh_pending WHERE event_type='mod.catalog.refresh' AND delivered_at IS NULL
) pending JOIN packs p ON p.id=pending.pack_id
WHERE p.status='active'
 AND NOT EXISTS(SELECT 1 FROM tasks t WHERE t.pack_id=p.id AND t.status IN ('queued','leased','running','paused')
   AND (t.kind='catalog_init' OR (t.kind='parse_mod_content' AND json_extract(t.payload,'$.selection_refresh')=1)))
ORDER BY p.id LIMIT ?`

func (r *Repository) ListModCatalogRefreshes(ctx context.Context, limit int) ([]ModCatalogRefresh, error) {
	rows, err := r.db.QueryContext(ctx, listModCatalogRefreshesSQL, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var targets []ModCatalogRefresh
	for rows.Next() {
		var target ModCatalogRefresh
		if err := rows.Scan(&target.PackID, &target.ConfigRevision); err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	return targets, rows.Err()
}

func (r *Repository) PendingModCatalogRefreshIDs(ctx context.Context, packID string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT DISTINCT aggregate_id FROM outbox_events INDEXED BY idx_mod_catalog_refresh_pending
WHERE pack_id=? AND event_type='mod.catalog.refresh' AND delivered_at IS NULL ORDER BY aggregate_id`, packID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var modIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		modIDs = append(modIDs, id)
	}
	return modIDs, rows.Err()
}

// AcknowledgeModCatalogRefresh protects a dispatch snapshot against a concurrent
// selection change. It must run in the transaction that inserts the parse task.
func (r *Repository) AcknowledgeModCatalogRefresh(ctx context.Context, target ModCatalogRefresh, at int64) error {
	var revision int64
	var status string
	if err := r.db.QueryRowContext(ctx, `SELECT config_revision,status FROM packs WHERE id=?`, target.PackID).Scan(&revision, &status); err != nil {
		return err
	}
	if revision != target.ConfigRevision || status != "active" {
		return ErrConflict
	}
	_, err := r.db.ExecContext(ctx, `
UPDATE outbox_events INDEXED BY idx_mod_catalog_refresh_pending SET delivered_at=?, last_attempt_at=?, attempts=attempts+1
WHERE pack_id=? AND event_type='mod.catalog.refresh' AND delivered_at IS NULL`, at, at, target.PackID)
	return err
}

func (r *Repository) ModCatalogRefreshPending(ctx context.Context, packID string) (bool, error) {
	var pending bool
	err := r.db.QueryRowContext(ctx, `
SELECT EXISTS(SELECT 1 FROM outbox_events INDEXED BY idx_mod_catalog_refresh_pending WHERE pack_id=? AND event_type='mod.catalog.refresh' AND delivered_at IS NULL)`, packID).Scan(&pending)
	return pending, err
}

func (r *Repository) OwnsModCatalogRefresh(ctx context.Context, packID string, fence TaskFence) (bool, error) {
	var owns bool
	err := r.db.QueryRowContext(ctx, `
SELECT EXISTS(SELECT 1 FROM tasks t JOIN packs p ON p.id=t.pack_id
WHERE p.id=? AND p.status='active' AND t.id=? AND t.kind='parse_mod_content' AND t.status='running'
 AND t.lease_owner=? AND t.lease_epoch=? AND t.lease_expires_at>?)`, packID, fence.ID, fence.Owner, fence.Epoch, fence.At).Scan(&owns)
	return owns, err
}
