package store

import (
	"context"
	"encoding/json"
)

// ModSearchSource is a lightweight row for matching an installed archive.
type ModSearchSource struct {
	ID, PackID, ModID, DisplayName, FileName, Status, Origin, ProjectSlug string
	DeclaredModIDs                                                        []string
}

// ListModSearchSources reads selected membership and cached JAR declarations.
func (r *Repository) ListModSearchSources(ctx context.Context, packID string) ([]ModSearchSource, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT m.id,m.pack_id,coalesce(m.mod_id,''),m.display_name,m.file_name,m.status,m.origin,
  coalesce(nullif(p.slug,''),q.slug,''),coalesce(j.mod_ids,'[]')
FROM pack_mods m
LEFT JOIN jar_index j ON j.sha1=m.sha1
LEFT JOIN platform_projects p ON p.platform=m.source AND p.external_project_id=m.project_id
LEFT JOIN platform_projects q ON q.platform=m.mirror_source AND q.external_project_id=m.mirror_project_id
WHERE m.pack_id=? AND (m.status='installed' OR (m.mod_id='minecraft' AND m.status='pending'))
ORDER BY m.display_name COLLATE NOCASE,m.id`, packID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ModSearchSource{}
	for rows.Next() {
		var item ModSearchSource
		var declared string
		if err := rows.Scan(&item.ID, &item.PackID, &item.ModID, &item.DisplayName, &item.FileName, &item.Status, &item.Origin, &item.ProjectSlug, &declared); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(declared), &item.DeclaredModIDs) != nil {
			item.DeclaredModIDs = nil
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
