package store

import "context"

type AdvancementSourceMatch struct {
	Record     ModContentRecord
	SourceName string
}

func (r *Repository) LocateAdvancementSources(ctx context.Context, packID, key, exclude string, limit int) ([]AdvancementSourceMatch, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT c.id,c.pack_id,c.mod_id,c.modid,c.version,c.kind,c.path,c.key,c.payload,c.is_dynamic,
		c.parse_error,c.parsed_at,m.display_name
		FROM mod_content c JOIN pack_mods m ON m.pack_id=c.pack_id AND m.id=c.mod_id
		WHERE c.pack_id=? AND c.kind='advancement' AND c.key=? AND c.mod_id<>?
		AND m.status NOT IN ('removed','disabled')
		ORDER BY m.display_name,m.id,c.id LIMIT ?`, packID, key, exclude, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []AdvancementSourceMatch
	for rows.Next() {
		var row AdvancementSourceMatch
		c := &row.Record
		if err := rows.Scan(&c.ID, &c.PackID, &c.ModID, &c.Modid, &c.Version, &c.Kind, &c.Path, &c.Key, &c.Payload, &c.IsDynamic,
			&c.ParseError, &c.ParsedAt, &row.SourceName); err != nil {
			return nil, err
		}
		found = append(found, row)
	}
	return found, rows.Err()
}
