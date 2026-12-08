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
