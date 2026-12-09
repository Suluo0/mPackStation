package store

import (
	"context"
	"database/sql"
	"errors"
)

// CatalogSearchCoverage describes the published coverage of the installed mod
// selections. A source can be covered even when its runtime behavior is unknown.
type CatalogSearchCoverage struct {
	ConfigRevision int64
	Active         bool
	Current        bool
	MissingMods    bool
}

// ReadCatalogSearchCoverage checks membership and source bindings only. No
// parsed resource rows are read on the foreground admission path.
func (r *Repository) ReadCatalogSearchCoverage(ctx context.Context, packID string, parser CatalogSourceExpectation) (CatalogSearchCoverage, error) {
	var result CatalogSearchCoverage
	err := r.db.QueryRowContext(ctx, `
SELECT p.config_revision,p.status='active',
  coalesce(g.status='ready' AND g.config_revision=p.config_revision AND st.source_revision=st.built_revision,0),
  EXISTS(
    SELECT 1 FROM pack_mods m WHERE m.pack_id=p.id AND m.status='installed' AND m.origin<>'builtin'
      AND NOT EXISTS(
        SELECT 1 FROM pack_content_sources s
        JOIN catalog_generation_sources b ON b.pack_id=s.pack_id AND b.source_id=s.id AND b.generation_id=g.id
        JOIN parse_runs run ON run.pack_id=b.pack_id AND run.source_id=b.source_id AND run.id=b.run_id
        WHERE s.pack_id=m.pack_id AND s.selection_id=m.current_selection_id
          AND run.execution_status='succeeded' AND (
            (run.parser_version=? AND run.environment_sha256=?) OR
            (run.parser_version=? AND run.environment_sha256=?)
          )
      )
  )
FROM packs p
LEFT JOIN catalog_generations g ON g.pack_id=p.id AND g.id=p.current_generation_id
LEFT JOIN pack_catalog_state st ON st.pack_id=p.id
WHERE p.id=?`, parser.ParserVersion, parser.EnvironmentSHA256,
		parser.CompatibleParserVersion, parser.CompatibleEnvironmentSHA256, packID).
		Scan(&result.ConfigRevision, &result.Active, &result.Current, &result.MissingMods)
	if errors.Is(err, sql.ErrNoRows) {
		return result, ErrNotFound
	}
	return result, err
}

// CatalogSearchWorkPending reports an active task that covers the requested
// work, including a manually submitted whole-pack parse.
func (r *Repository) CatalogSearchWorkPending(ctx context.Context, packID, exceptTaskID string, missingMods bool) (bool, error) {
	var pending bool
	err := r.db.QueryRowContext(ctx, `
SELECT EXISTS(SELECT 1 FROM tasks t WHERE t.pack_id=? AND t.id<>? AND t.status IN ('queued','leased','running','paused') AND (
  (t.kind='parse_mod_content' AND json_extract(t.payload,'$.batch')=1 AND coalesce(json_array_length(t.payload,'$.mod_ids'),0)=0)
  OR (NOT ? AND t.kind='catalog_init')
))`, packID, exceptTaskID, missingMods).Scan(&pending)
	return pending, err
}

// CatalogSearchAttempted reads the durable submission receipt, including
// attempts that ended unsuccessfully or have since lost their task row.
func (r *Repository) CatalogSearchAttempted(ctx context.Context, key string) (bool, error) {
	var exists bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM task_idem_keys WHERE idempotency_key=?)`, key).Scan(&exists)
	return exists, err
}
