package store

import "context"

// ListRecipeOverrideFiles returns registered file identities from the active instance.
func (r *Repository) ListRecipeOverrideFiles(ctx context.Context, packID string) ([]ProjectFileEntryRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+projectFileEntryColumns+`
 FROM project_file_entries e
 JOIN file_objects f ON f.id=e.file_id
 JOIN project_roots p ON p.pack_id=e.pack_id AND p.id=e.root_id
 JOIN packs ON packs.id=e.pack_id AND packs.instance_dir=p.directory
 WHERE e.pack_id=? AND e.path GLOB 'kubejs/data/*/recipe/*.json'
 ORDER BY e.path LIMIT 4097`, packID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []ProjectFileEntryRecord
	for rows.Next() {
		row, err := scanProjectFileEntry(rows)
		if err != nil {
			return nil, err
		}
		if len(result) == 4096 {
			return nil, ErrInvalidArgument
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

// RecipeCatalogPublication identifies one project edit group awaiting a published catalog.
type RecipeCatalogPublication struct {
	PackID         string
	ConfigRevision int64
}

// ListRecipeCatalogPublications reads a bounded page where the current instance
// has a parsed recipe edit or committed deletion newer than its last generation.
func (r *Repository) ListRecipeCatalogPublications(ctx context.Context, keyPrefix string, limit int) ([]RecipeCatalogPublication, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT p.id,p.config_revision FROM packs p
 JOIN project_roots root ON root.pack_id=p.id AND root.directory=p.instance_dir
 LEFT JOIN catalog_generations g ON g.pack_id=p.id AND g.id=p.current_generation_id
 WHERE p.status='active' AND coalesce(g.config_revision,0)<p.config_revision
 AND p.mc_version='1.21.1' AND p.loader='neoforge' AND p.loader_version GLOB '21.1.*'
 AND EXISTS(SELECT 1 FROM pack_mods pm WHERE pm.pack_id=p.id AND pm.status='installed' AND pm.current_selection_id IS NOT NULL
   AND pm.mod_id='kubejs' AND pm.file_name GLOB 'kubejs-neoforge-2101.*.jar')
 AND EXISTS(
   SELECT 1 FROM project_file_changes c WHERE c.pack_id=p.id AND c.root_id=root.id AND c.parse_run_id IS NOT NULL
     AND c.status<>'superseded' AND c.path GLOB 'kubejs/data/*/recipe/*.json' AND c.created_at>=coalesce(g.started_at,0)
   UNION ALL
   SELECT 1 FROM project_file_deletes d WHERE d.pack_id=p.id AND d.root_id=root.id AND d.status='complete'
     AND d.path GLOB 'kubejs/data/*/recipe/*.json' AND d.completed_at>=coalesce(g.started_at,0)
 )
 AND NOT EXISTS(SELECT 1 FROM project_file_changes c JOIN project_file_entries e
   ON e.pack_id=c.pack_id AND e.root_id=c.root_id AND e.path=c.path AND e.file_id=c.file_id
   WHERE c.pack_id=p.id AND c.root_id=root.id AND c.status='pending' AND c.parse_run_id IS NULL
     AND c.path GLOB 'kubejs/data/*/recipe/*.json')
 AND NOT EXISTS(SELECT 1 FROM tasks t WHERE t.pack_id=p.id AND t.kind='catalog_init' AND
   (t.status IN ('queued','leased','running','paused') OR t.idempotency_key=?||p.config_revision))
 ORDER BY p.id LIMIT ?`, keyPrefix, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []RecipeCatalogPublication
	for rows.Next() {
		var target RecipeCatalogPublication
		if err := rows.Scan(&target.PackID, &target.ConfigRevision); err != nil {
			return nil, err
		}
		result = append(result, target)
	}
	return result, rows.Err()
}
