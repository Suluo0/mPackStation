package store

import "context"

// ProjectCatalogPublication identifies a pack with changed project resource inputs.
type ProjectCatalogPublication struct {
	PackID         string
	ConfigRevision int64
}

// ListProjectCatalogPublications compares accepted parses and live entries
// with the current generation. A move or deletion remains discoverable even
// if the process stopped before queueing a new generation.
func (r *Repository) ListProjectCatalogPublications(ctx context.Context, keyPrefix string, limit int) ([]ProjectCatalogPublication, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT p.id,p.config_revision FROM packs p
 JOIN project_roots root ON root.pack_id=p.id AND root.directory=p.instance_dir
 LEFT JOIN catalog_generations g ON g.pack_id=p.id AND g.id=p.current_generation_id
 WHERE p.status='active' AND coalesce(g.config_revision,0)<p.config_revision
 AND (
   EXISTS(SELECT 1 FROM project_file_entries e
     JOIN pack_content_sources s ON s.pack_id=e.pack_id AND s.id=e.source_id
     JOIN project_file_changes c ON c.pack_id=e.pack_id AND c.root_id=e.root_id AND c.path=e.path AND c.file_id=e.file_id
     LEFT JOIN catalog_generation_sources b ON b.pack_id=e.pack_id AND b.generation_id=g.id AND b.source_id=e.source_id
     WHERE e.pack_id=p.id AND e.root_id=root.id AND s.kind='document'
       AND json_extract(s.descriptor,'$.resource_indexed')=1 AND c.status<>'superseded'
       AND c.parse_run_id IS NOT NULL AND c.parse_run_id IS NOT b.run_id)
   OR EXISTS(SELECT 1 FROM catalog_generation_sources b
     JOIN pack_content_sources s ON s.pack_id=b.pack_id AND s.id=b.source_id
     WHERE b.pack_id=p.id AND b.generation_id=g.id AND s.kind='document'
     AND NOT EXISTS(SELECT 1 FROM project_file_entries e WHERE e.pack_id=s.pack_id
       AND e.root_id=root.id AND e.source_id=s.id AND json_extract(s.descriptor,'$.resource_indexed')=1))
 )
 AND NOT EXISTS(SELECT 1 FROM project_file_changes c
   JOIN project_file_entries e ON e.pack_id=c.pack_id AND e.root_id=c.root_id AND e.path=c.path AND e.file_id=c.file_id
   JOIN pack_content_sources s ON s.pack_id=e.pack_id AND s.id=e.source_id
   WHERE c.pack_id=p.id AND c.root_id=root.id AND c.status='pending' AND c.parse_run_id IS NULL
     AND json_extract(s.descriptor,'$.resource_indexed')=1)
 AND NOT EXISTS(SELECT 1 FROM outbox_events o INDEXED BY idx_mod_catalog_refresh_pending WHERE o.pack_id=p.id AND o.event_type='mod.catalog.refresh' AND o.delivered_at IS NULL)
 AND NOT EXISTS(SELECT 1 FROM tasks t WHERE t.pack_id=p.id AND (
   (t.status IN ('queued','leased','running','paused')
     AND (t.kind='catalog_init' OR (t.kind='parse_mod_content' AND json_extract(t.payload,'$.selection_refresh')=1)))
   OR (t.kind='catalog_init' AND t.idempotency_key=?||p.id||':'||p.config_revision)))
 ORDER BY p.id LIMIT ?`, keyPrefix, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []ProjectCatalogPublication
	for rows.Next() {
		var target ProjectCatalogPublication
		if err := rows.Scan(&target.PackID, &target.ConfigRevision); err != nil {
			return nil, err
		}
		result = append(result, target)
	}
	return result, rows.Err()
}
