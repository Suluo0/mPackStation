package store

import "context"

type NativeBuildFile struct {
	Path, SHA256 string
	Size         int64
}

// ListNativeBuildFiles reads only explicit entries in the bound project's
// resource trees. Unregistered files have no assembly authority.
func (r *Repository) ListNativeBuildFiles(ctx context.Context, packID string, limit int) ([]NativeBuildFile, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT e.path,f.sha256,f.size_bytes
 FROM project_file_entries e JOIN file_objects f ON f.id=e.file_id
 JOIN project_roots root ON root.pack_id=e.pack_id AND root.id=e.root_id
 JOIN packs p ON p.id=e.pack_id AND p.instance_dir=root.directory
 WHERE e.pack_id=? AND (e.path GLOB 'data/*' OR e.path GLOB 'assets/*'
 OR e.path GLOB 'datapacks/*' OR e.path GLOB 'kubejs/data/*' OR e.path GLOB 'kubejs/assets/*')
 ORDER BY e.path LIMIT ?`, packID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []NativeBuildFile
	for rows.Next() {
		var file NativeBuildFile
		if err := rows.Scan(&file.Path, &file.SHA256, &file.Size); err != nil {
			return nil, err
		}
		result = append(result, file)
	}
	return result, rows.Err()
}
