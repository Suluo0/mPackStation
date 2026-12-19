package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

const (
	catalogMetadataScopes    = 16
	catalogNamespaceMaxLimit = 200
	catalogTagMaxLimit       = 100
)

// CatalogGenerationView pins every metadata number to one published generation.
type CatalogGenerationView struct {
	Generation   string `json:"generation"`
	Stale        bool   `json:"stale"`
	Completeness string `json:"completeness"`
}

// CatalogScope is a generic kind/registry range. Minecraft meaning stays in service.
type CatalogScope struct{ Kind, Registry string }

// CatalogRelationCount counts distinct relation targets for one role and ref kind.
type CatalogRelationCount struct{ Role, RefKind string }

// CatalogCountRequest asks for several totals inside one read snapshot.
type CatalogCountRequest struct {
	Locale   string
	Scopes   []CatalogScope
	Relation *CatalogRelationCount
}

// CatalogCounts carries scope totals in request order plus the optional relation count.
type CatalogCounts struct {
	CatalogGenerationView
	Totals      []int64 `json:"totals"`
	Relation    int64   `json:"relation"`
	HasRelation bool    `json:"-"`
}

// CatalogNamespace is one namespace and its resource count in a generation.
type CatalogNamespace struct {
	Namespace string `json:"ns"`
	Count     int64  `json:"count"`
}

// CatalogNamespaceQuery pages namespaces by count, then namespace.
type CatalogNamespaceQuery struct {
	Kind, Registry, Prefix, Generation, Cursor string
	Limit                                      int
}

// CatalogNamespacePage is one bounded namespace page.
type CatalogNamespacePage struct {
	CatalogGenerationView
	Kind       string             `json:"kind"`
	Registry   string             `json:"registry"`
	Prefix     string             `json:"prefix"`
	NextCursor string             `json:"nextCursor"`
	Namespaces []CatalogNamespace `json:"namespaces"`
}

// CatalogTagSuggestion is one tag ID with its confirmed member count.
type CatalogTagSuggestion struct {
	KeyID   string `json:"keyId"`
	ID      string `json:"id"`
	Members int64  `json:"members"`
}

// CatalogTagSuggestionQuery filters tags by ID substring.
type CatalogTagSuggestionQuery struct {
	Registry, Needle, Generation string
	Limit                        int
}

// CatalogTagSuggestionPage is the bounded suggestion list.
type CatalogTagSuggestionPage struct {
	CatalogGenerationView
	Registry string                 `json:"registry"`
	Tags     []CatalogTagSuggestion `json:"tags"`
}

// CatalogConditionCount is one enabled filter and its independent hit count.
type CatalogConditionCount struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
}

// CatalogFilterCounts carries per-condition and combined counts in one snapshot.
type CatalogFilterCounts struct {
	CatalogGenerationView
	Kind       string                  `json:"kind"`
	Registry   string                  `json:"registry"`
	Combined   int64                   `json:"combined"`
	Conditions []CatalogConditionCount `json:"conditions"`
}

func catalogMetadataView(g queryGeneration) CatalogGenerationView {
	return CatalogGenerationView{Generation: g.id, Stale: g.stale, Completeness: g.completeness}
}

// catalogMetadataText applies the existing search-text budget to helper filters.
func catalogMetadataText(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) || utf8.RuneCountInString(value) > 160 {
		return "", ErrInvalidArgument
	}
	return catalogQueryNormalize(value), nil
}

func catalogMetadataScope(kind, registry string) error {
	if kind == "" || registry == "" || len(kind) > 64 || len(registry) > 128 || !utf8.ValidString(kind) || !utf8.ValidString(registry) {
		return ErrInvalidArgument
	}
	return nil
}

// CountCatalogResources totals the requested scopes and one relation target set.
// All numbers come from a single generation read snapshot; no bodies or full
// catalogs load into Go, and an empty result stays distinguishable from 409.
func (r *Repository) CountCatalogResources(ctx context.Context, packID, generation string, req CatalogCountRequest) (CatalogCounts, error) {

	var out CatalogCounts
	if len(req.Scopes) == 0 || len(req.Scopes) > catalogMetadataScopes {
		return out, ErrInvalidArgument
	}
	for _, scope := range req.Scopes {
		if err := catalogMetadataScope(scope.Kind, scope.Registry); err != nil {
			return out, err
		}
	}
	if req.Relation != nil && (req.Relation.Role == "" || req.Relation.RefKind == "" || len(req.Relation.Role) > 16 || len(req.Relation.RefKind) > 32) {
		return out, ErrInvalidArgument
	}
	if m, e := r.mount(ctx, packID, generation, req.Locale); e != nil {
		return CatalogCounts{}, e
	} else if m != nil {
		out := CatalogCounts{CatalogGenerationView: m.CatalogGenerationView, HasRelation: req.Relation != nil}
		if rel := req.Relation; rel != nil {
			if rel.Role == "output" && rel.RefKind == "item" {
				out.Relation = m.craftable
			} else {
				found := map[string]bool{}
				for _, recipe := range m.Data.Recipes {
					for _, ref := range recipe.Refs {
						if ref.Role == rel.Role && ref.Kind == rel.RefKind {
							found[ref.ID] = true
						}
					}
				}
				out.Relation = int64(len(found))
			}
		}
		for _, scope := range req.Scopes {
			out.Totals = append(out.Totals, int64(len(m.scopes[scope])))
		}
		return out, nil
	}
	err := r.WithReadTx(ctx, func(tx *Repository) error {
		g, err := tx.queryGeneration(ctx, packID, generation)
		if err != nil {
			return err
		}
		out.CatalogGenerationView = catalogMetadataView(g)
		out.Totals = make([]int64, len(req.Scopes))
		for i, scope := range req.Scopes {
			var total int64
			// The browse index already covers pack, generation, kind and registry.
			if err = tx.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM catalog_query_entries q WHERE q.pack_id=:pack AND q.generation_id=:generation AND q.kind=:kind AND q.registry=:registry`,
				sql.Named("pack", packID), sql.Named("generation", g.id), sql.Named("kind", scope.Kind), sql.Named("registry", scope.Registry)).Scan(&total); err != nil {
				return err
			}
			out.Totals[i] = total
		}
		if req.Relation == nil {
			return nil
		}
		var total int64
		if err = tx.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT ref.target_id) FROM catalog_query_entries q CROSS JOIN catalog_query_recipe_refs ref
 ON ref.pack_id=q.pack_id AND ref.generation_id=COALESCE(q.term_owner,q.generation_id) AND ref.recipe_key_id=q.key_id
 WHERE q.pack_id=? AND q.generation_id=? AND q.kind='recipe' AND ref.role=? AND ref.ref_kind=?`,
			packID, g.id, req.Relation.Role, req.Relation.RefKind).Scan(&total); err != nil {
			return err
		}
		out.Relation, out.HasRelation = total, true
		return nil
	})
	if err != nil {
		return CatalogCounts{}, err
	}
	return out, nil
}

type catalogNamespaceCursor struct {
	Version    int    `json:"v"`
	Generation string `json:"g"`
	Scope      string `json:"s"`
	Count      int64  `json:"c"`
	Namespace  string `json:"n"`
}

// catalogNamespaceFingerprint binds a cursor to pack, scope, prefix and page size.
func catalogNamespaceFingerprint(pack string, q CatalogNamespaceQuery) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{pack, q.Kind, q.Registry, q.Prefix, strconv.Itoa(q.Limit)}, "\x00")))
	return hex.EncodeToString(sum[:])
}

func decodeCatalogNamespaceCursor(value, fingerprint, generation string) (catalogNamespaceCursor, error) {
	var c catalogNamespaceCursor
	if len(value) > 65536 {
		return c, ErrInvalidArgument
	}
	body, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return c, ErrInvalidArgument
	}
	if err = json.Unmarshal(body, &c); err != nil || c.Version != 1 || c.Scope != fingerprint || c.Count < 0 || !utf8.ValidString(c.Namespace) || len(c.Namespace) > 256 {
		return c, ErrInvalidArgument
	}
	if generation != "" && generation != c.Generation {
		return c, ErrCatalogCursorConflict
	}
	return c, nil
}

func encodeCatalogNamespaceCursor(c catalogNamespaceCursor) string {
	body, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(body)
}

// ListCatalogNamespaces groups the published projection by the ID namespace
// segment. Counting covers the whole generation before paging, so a later page
// cannot shift because only the first candidates were measured.
func (r *Repository) ListCatalogNamespaces(ctx context.Context, packID string, query CatalogNamespaceQuery) (CatalogNamespacePage, error) {

	var page CatalogNamespacePage
	q := query
	if err := catalogMetadataScope(q.Kind, q.Registry); err != nil {
		return page, err
	}
	prefix, err := catalogMetadataText(q.Prefix)
	if err != nil {
		return page, err
	}
	q.Prefix = prefix
	if q.Limit == 0 {
		q.Limit = 50
	}
	if q.Limit < 1 || q.Limit > catalogNamespaceMaxLimit {
		return page, ErrInvalidArgument
	}
	if m, e := r.mount(ctx, packID, query.Generation, ""); e != nil {
		return CatalogNamespacePage{}, e
	} else if m != nil {
		return m.namespaces(q)
	}
	fingerprint := catalogNamespaceFingerprint(packID, q)
	cursor := catalogNamespaceCursor{Count: -1}
	if q.Cursor != "" {
		if cursor, err = decodeCatalogNamespaceCursor(q.Cursor, fingerprint, q.Generation); err != nil {
			return page, err
		}
	}
	page.Namespaces = []CatalogNamespace{}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		g, err := tx.queryGeneration(ctx, packID, q.Generation)
		if err != nil {
			return err
		}
		if q.Cursor != "" {
			q.Generation = g.id
			if g.id != cursor.Generation {
				return ErrCatalogCursorConflict
			}
		}
		page.CatalogGenerationView = catalogMetadataView(g)
		page.Kind, page.Registry, page.Prefix = q.Kind, q.Registry, q.Prefix
		// Namespaces come from the ID segment; ids without a colon group under the
		// empty string but still match on their whole ID, as the old helpers did.
		rows, err := tx.db.QueryContext(ctx, `WITH scoped AS (
  SELECT CASE WHEN instr(q.resource_id,':')>0 THEN substr(q.resource_id,1,instr(q.resource_id,':')-1) ELSE '' END AS ns,
    CASE WHEN instr(q.resource_id,':')>0 THEN substr(q.resource_id,1,instr(q.resource_id,':')-1) ELSE q.resource_id END AS match_ns
  FROM catalog_query_entries q WHERE q.pack_id=:pack AND q.generation_id=:generation AND q.kind=:kind AND q.registry=:registry)
 SELECT ns, COUNT(*) FROM scoped WHERE :prefix='' OR instr(lower(match_ns),:prefix)>0
 GROUP BY ns HAVING :aftercount=-1 OR COUNT(*)<:aftercount OR (COUNT(*)=:aftercount AND ns>:afterns)
 ORDER BY COUNT(*) DESC, ns ASC LIMIT :limit`,
			sql.Named("pack", packID), sql.Named("generation", g.id), sql.Named("kind", q.Kind), sql.Named("registry", q.Registry),
			sql.Named("prefix", q.Prefix), sql.Named("aftercount", cursor.Count), sql.Named("afterns", cursor.Namespace), sql.Named("limit", q.Limit+1))
		if err != nil {
			return err
		}
		defer rows.Close()
		extra := false
		for rows.Next() {
			var item CatalogNamespace
			if err = rows.Scan(&item.Namespace, &item.Count); err != nil {
				return err
			}
			if len(page.Namespaces) == q.Limit {
				extra = true
				break
			}
			page.Namespaces = append(page.Namespaces, item)
		}
		if err = errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		if extra && len(page.Namespaces) > 0 {
			last := page.Namespaces[len(page.Namespaces)-1]
			page.NextCursor = encodeCatalogNamespaceCursor(catalogNamespaceCursor{Version: 1, Generation: g.id, Scope: fingerprint, Count: last.Count, Namespace: last.Namespace})
		}
		return nil
	})
	if err != nil {
		return CatalogNamespacePage{}, err
	}
	return page, nil
}

// ListCatalogTagSuggestions ranks tags by confirmed membership inside one
// generation. Membership rows already belong to the published view, so this
// reads no definitions and no compatibility tag tables.
func (r *Repository) ListCatalogTagSuggestions(ctx context.Context, packID string, query CatalogTagSuggestionQuery) (CatalogTagSuggestionPage, error) {

	var page CatalogTagSuggestionPage
	q := query
	if err := catalogMetadataScope("tag", q.Registry); err != nil {
		return page, err
	}
	needle, err := catalogMetadataText(q.Needle)
	if err != nil {
		return page, err
	}
	q.Needle = needle
	if q.Limit == 0 {
		q.Limit = 20
	}
	if q.Limit < 1 || q.Limit > catalogTagMaxLimit {
		return page, ErrInvalidArgument
	}
	page.Tags = []CatalogTagSuggestion{}
	if m, e := r.mount(ctx, packID, query.Generation, ""); e != nil {
		return CatalogTagSuggestionPage{}, e
	} else if m != nil {
		return m.suggestions(q)
	}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		g, err := tx.queryGeneration(ctx, packID, q.Generation)
		if err != nil {
			return err
		}
		page.CatalogGenerationView = catalogMetadataView(g)
		page.Registry = q.Registry
		rows, err := tx.db.QueryContext(ctx, `SELECT q.key_id,q.resource_id,COUNT(tm.member_key_id) FROM catalog_query_entries q
 LEFT JOIN catalog_tag_members tm ON tm.pack_id=q.pack_id AND tm.generation_id=COALESCE(q.term_owner,q.generation_id) AND tm.tag_key_id=q.key_id AND tm.certainty='confirmed'
 WHERE q.pack_id=:pack AND q.generation_id=:generation AND q.kind='tag' AND q.registry=:registry AND (:needle='' OR instr(lower(q.resource_id),:needle)>0)
 GROUP BY q.key_id,q.resource_id ORDER BY COUNT(tm.member_key_id) DESC, q.resource_id ASC LIMIT :limit`,
			sql.Named("pack", packID), sql.Named("generation", g.id), sql.Named("registry", q.Registry), sql.Named("needle", q.Needle), sql.Named("limit", q.Limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item CatalogTagSuggestion
			if err = rows.Scan(&item.KeyID, &item.ID, &item.Members); err != nil {
				return err
			}
			page.Tags = append(page.Tags, item)
		}
		return errors.Join(rows.Err(), rows.Close())
	})
	if err != nil {
		return CatalogTagSuggestionPage{}, err
	}
	return page, nil
}

// CountCatalogFilters measures each enabled condition independently and the
// whole group once, using the same predicates, budgets and regex session as
// /catalog/resources, so a condition cannot report two different numbers.
func (r *Repository) CountCatalogFilters(ctx context.Context, packID string, query resourcefs.Query) (CatalogFilterCounts, error) {

	var out CatalogFilterCounts
	if query.Cursor != "" || query.Seek != "" || query.Text != "" || query.Namespace != "" || query.Source != "" || query.RelatedTo != "" {
		return out, ErrInvalidArgument
	}
	q, err := normalizeCatalogQuery(query)
	if err != nil {
		return out, err
	}
	if len(q.Filters) == 0 {
		return out, ErrInvalidArgument
	}
	if m, e := r.mount(ctx, packID, query.Generation, ""); e != nil {
		return CatalogFilterCounts{}, e
	} else if m != nil {
		return m.filterCounts(ctx, query)
	}
	session, err := newCatalogRegexSession(ctx, q)
	if err != nil {
		return out, err
	}
	if session != nil {
		defer session.close()
		ctx = session.ctx
	}
	out.Kind, out.Registry = q.Kind, q.Registry
	out.Conditions = []CatalogConditionCount{}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		g, err := tx.queryGeneration(ctx, packID, q.Generation)
		if err != nil {
			return err
		}
		out.CatalogGenerationView = catalogMetadataView(g)
		count := func(scope resourcefs.Query) (int64, error) {
			statement, args := catalogQueryPlanForGeneration(packID, g, scope, queryCursor{}, session, true)
			var total int64
			if err := tx.db.QueryRowContext(ctx, statement, args...).Scan(&total); err != nil {
				return 0, err
			}
			return total, nil
		}
		for _, filter := range q.Filters {
			single := q
			single.Filters = []resourcefs.Filter{filter}
			single.FilterMode = "and"
			total, err := count(single)
			if err != nil {
				return err
			}
			out.Conditions = append(out.Conditions, CatalogConditionCount{Value: filter.Text, Count: total})
		}
		total, err := count(q)
		if err != nil {
			return err
		}
		out.Combined = total
		return nil
	})
	if session != nil {
		err = session.failure(err)
	}
	if err != nil {
		return CatalogFilterCounts{}, err
	}
	return out, nil
}
