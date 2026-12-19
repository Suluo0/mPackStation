package store

import (
	"context"
)

const catalogResourceNameMax = 512

// ReadCatalogResourceNames returns every published locale name for one key in
// one pinned generation. The bound keeps a malformed projection from turning a
// single-resource detail request into an unbounded scan/response.
func (r *Repository) ReadCatalogResourceNames(ctx context.Context, packID, generation, keyID string) (names []CatalogName, err error) {

	if m, e := r.mount(ctx, packID, generation, ""); e != nil {
		return nil, e
	} else if m != nil {
		row := m.byKey(keyID)
		if row == nil {
			return nil, ErrCatalogKeyNotFound
		}
		return row.names, nil
	}
	names = []CatalogName{}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		g, e := tx.queryGeneration(ctx, packID, generation)
		if e != nil {
			return e
		}
		rows, e := tx.db.QueryContext(ctx, `SELECT t.locale,t.value,q.source_name FROM catalog_query_terms t JOIN catalog_query_entries q ON q.pack_id=t.pack_id AND COALESCE(q.term_owner,q.generation_id)=t.generation_id AND q.key_id=t.key_id WHERE q.pack_id=? AND q.generation_id=? AND q.key_id=? AND t.role='name' ORDER BY t.locale LIMIT ?`, packID, g.id, keyID, catalogResourceNameMax+1)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			if len(names) == catalogResourceNameMax {
				return ErrCatalogQueryTooLarge
			}
			var name CatalogName
			if e = rows.Scan(&name.Locale, &name.Name, &name.Source); e != nil {
				return e
			}
			name.Key = keyID
			names = append(names, name)
		}
		return rows.Err()
	})
	return names, err
}
