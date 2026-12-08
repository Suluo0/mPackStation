package store

import (
	"context"
	"database/sql"
	"errors"
)

// CatalogResourceRef pins a legacy resource-id API to the exact published
// resource key and generation before the caller reads its detail/body/icon.
type CatalogResourceRef struct {
	Generation, Completeness, KeyID, ID, Kind, Registry string
	Stale                                               bool
}

// ReadCatalogResourceTagIDs returns only confirmed reverse edges for one
// published resource key. Possible memberships are deliberately not exposed as
// ordinary legacy tags.
func (r *Repository) ReadCatalogResourceTagIDs(ctx context.Context, packID, generation, memberKeyID string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT t.resource_id FROM catalog_tag_members m JOIN catalog_query_entries t ON t.pack_id=m.pack_id AND t.generation_id=m.generation_id AND t.key_id=m.tag_key_id WHERE m.pack_id=? AND m.generation_id=? AND m.member_key_id=? AND m.certainty='confirmed' ORDER BY t.registry,t.resource_id`, packID, generation, memberKeyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ResolveCatalogResourceRef resolves one legacy public ID in the current
// generation. Callers must pass Generation to every subsequent read so a
// publication racing this lookup cannot mix two snapshots.
func (r *Repository) ResolveCatalogResourceRef(ctx context.Context, packID, requested, kind, registry, id string) (result CatalogResourceRef, err error) {
	if kind == "" || registry == "" || id == "" {
		return result, ErrInvalidArgument
	}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		g, e := tx.queryGeneration(ctx, packID, requested)
		if e != nil {
			return e
		}
		result.Generation, result.Completeness, result.Stale = g.id, g.completeness, g.stale
		e = tx.db.QueryRowContext(ctx, `SELECT key_id,resource_id,kind,registry FROM catalog_query_entries WHERE pack_id=? AND generation_id=? AND kind=? AND registry=? AND resource_id=? ORDER BY sort_key,key_id LIMIT 1`, packID, g.id, kind, registry, id).
			Scan(&result.KeyID, &result.ID, &result.Kind, &result.Registry)
		if errors.Is(e, sql.ErrNoRows) {
			return ErrCatalogKeyNotFound
		}
		return e
	})
	if err != nil {
		return CatalogResourceRef{}, err
	}
	return result, nil
}
