package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"strings"
)

type CatalogTranslation struct {
	Locale string `json:"locale"`
	Name   string `json:"name"`
	Source string `json:"source"`
}
type CatalogMembership struct {
	KeyID     string `json:"keyId"`
	ID        string `json:"id"`
	Certainty string `json:"certainty"`
}
type CatalogAnnotationPage struct {
	CatalogGenerationView
	KeyID      string                `json:"keyId"`
	View       string                `json:"view"`
	Limit      int                   `json:"limit"`
	Total      int64                 `json:"total"`
	NextCursor string                `json:"nextCursor"`
	Names      *[]CatalogTranslation `json:"names"`
	Tags       *[]CatalogMembership  `json:"tags"`
}
type annotationCursor struct {
	Pack, Generation, Key, View, Last, Tie string
	Limit                                  int
}

// One resource's small annotations, not a complete catalog or tag-member drain.
func (r *Repository) ReadCatalogAnnotations(ctx context.Context, pack, generation, key, view, cursor string, limit int) (result CatalogAnnotationPage, err error) {
	if limit == 0 {
		limit = 20
	}
	if generation == "" || key == "" || len(generation) > 256 || len(key) > 256 || strings.ContainsRune(key, 0) || (view != "names" && view != "tags") || limit < 1 || limit > 200 || len(cursor) > 8192 {
		return result, ErrInvalidArgument
	}

	if m, e := r.mount(ctx, pack, generation, ""); e != nil {
		return result, e
	} else if m != nil {
		return m.annotations(key, view, cursor, limit)
	}
	var position annotationCursor
	if cursor != "" {
		bytes, e := base64.RawURLEncoding.DecodeString(cursor)
		if e != nil || json.Unmarshal(bytes, &position) != nil {
			return result, ErrInvalidArgument
		}
		if position.Pack != pack || position.Generation != generation || position.Key != key || position.View != view || position.Limit != limit {
			return result, ErrCatalogCursorConflict
		}
	}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		g, e := tx.queryGeneration(ctx, pack, generation)
		if e != nil {
			return e
		}
		var kind, registry, owner string
		e = tx.db.QueryRowContext(ctx, `SELECT kind,registry,COALESCE(term_owner,generation_id) FROM catalog_query_entries WHERE pack_id=? AND generation_id=? AND key_id=?`, pack, g.id, key).Scan(&kind, &registry, &owner)
		if e == sql.ErrNoRows {
			return ErrCatalogKeyNotFound
		}
		if e != nil {
			return e
		}
		result.CatalogGenerationView = CatalogGenerationView{Generation: g.id, Stale: g.stale, Completeness: g.completeness}
		result.KeyID, result.View, result.Limit = key, view, limit
		if view == "names" {
			e = tx.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM catalog_query_terms WHERE pack_id=? AND generation_id=? AND key_id=? AND role='name'`, pack, owner, key).Scan(&result.Total)
			if e != nil {
				return e
			}
			query := `SELECT locale,value,source_name FROM catalog_query_terms WHERE pack_id=? AND generation_id=? AND key_id=? AND role='name'`
			args := []any{pack, owner, key}
			if cursor != "" {
				query += ` AND locale>?`
				args = append(args, position.Last)
			}
			rows, e := tx.db.QueryContext(ctx, query+` ORDER BY locale LIMIT ?`, append(args, limit+1)...)
			if e != nil {
				return e
			}
			defer rows.Close()
			values := []CatalogTranslation{}
			for rows.Next() {
				var value CatalogTranslation
				if e = rows.Scan(&value.Locale, &value.Name, &value.Source); e != nil {
					return e
				}
				values = append(values, value)
			}
			if e = rows.Err(); e != nil {
				return e
			}
			if len(values) > limit {
				values = values[:limit]
				position.Last = values[len(values)-1].Locale
				result.NextCursor = "pending"
			}
			result.Names = &values
		} else {
			if kind != "item_model" || registry != "item" {
				return ErrInvalidArgument
			}
			from := catalogMemberTagsFrom + ` AND t.kind='tag' AND t.registry='item'`
			if e = tx.db.QueryRowContext(ctx, `SELECT COUNT(*)`+from, pack, g.id, key).Scan(&result.Total); e != nil {
				return e
			}
			args := []any{pack, g.id, key}
			if cursor != "" {
				from += ` AND (t.resource_id,t.key_id)>(?,?)`
				args = append(args, position.Last, position.Tie)
			}
			rows, e := tx.db.QueryContext(ctx, `SELECT t.key_id,t.resource_id,m.certainty`+from+` ORDER BY t.resource_id,t.key_id LIMIT ?`, append(args, limit+1)...)
			if e != nil {
				return e
			}
			defer rows.Close()
			values := []CatalogMembership{}
			for rows.Next() {
				var value CatalogMembership
				if e = rows.Scan(&value.KeyID, &value.ID, &value.Certainty); e != nil {
					return e
				}
				values = append(values, value)
			}
			if e = rows.Err(); e != nil {
				return e
			}
			if len(values) > limit {
				values = values[:limit]
				last := values[len(values)-1]
				position.Last, position.Tie = last.ID, last.KeyID
				result.NextCursor = "pending"
			}
			result.Tags = &values
		}
		if result.NextCursor != "" {
			position.Pack, position.Generation, position.Key, position.View, position.Limit = pack, g.id, key, view, limit
			bytes, _ := json.Marshal(position)
			result.NextCursor = base64.RawURLEncoding.EncodeToString(bytes)
		}
		return nil
	})
	return result, err
}
