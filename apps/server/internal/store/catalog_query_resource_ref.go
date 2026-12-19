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

// Seek both indexed membership ranges, then discard removed tags and
// stale edges by checking the owning generation on the live tag.
const catalogMemberTagsFrom = ` FROM catalog_tag_members m INDEXED BY catalog_query_tag_reverse
 JOIN catalog_query_entries t ON t.pack_id=m.pack_id AND t.generation_id=?2 AND t.key_id=m.tag_key_id
 AND COALESCE(t.term_owner,t.generation_id)=m.generation_id
 WHERE m.pack_id=?1 AND m.generation_id IN (?2,(SELECT base_id FROM catalog_term_bases WHERE pack_id=?1 AND generation_id=?2))
 AND m.member_key_id=?3 `

// ReadCatalogResourceTagIDs returns only confirmed reverse edges for one
// published resource key. Possible memberships are deliberately not exposed as
// ordinary legacy tags.
func (r *Repository) ReadCatalogResourceTagIDs(ctx context.Context, packID, generation, memberKeyID string) ([]string, error) {

	if m, e := r.mount(ctx, packID, generation, ""); e != nil {
		return nil, e
	} else if m != nil {
		row := m.byKey(memberKeyID)
		if row == nil {
			return nil, ErrCatalogKeyNotFound
		}
		return row.tags, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT t.resource_id`+catalogMemberTagsFrom+` AND m.certainty='confirmed' ORDER BY t.registry,t.resource_id`, packID, generation, memberKeyID)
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

	if m, e := r.mount(ctx, packID, requested, ""); e != nil {
		return result, e
	} else if m != nil {
		row := m.find(kind, registry, id)
		if row == nil {
			return result, ErrCatalogKeyNotFound
		}
		return CatalogResourceRef{Generation: m.Generation, Completeness: m.Completeness, Stale: m.Stale, KeyID: row.key, ID: id, Kind: kind, Registry: registry}, nil
	}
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
