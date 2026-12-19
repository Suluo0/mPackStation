package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// ErrCatalogQueryNotBuilt requires an explicit rebuild after projection upgrade.
var ErrCatalogQueryNotBuilt = fmt.Errorf("%w: query projection requires rebuild", ErrConflict)

// ErrCatalogCursorConflict prevents cross-scope/filter/generation pagination.
var ErrCatalogCursorConflict = fmt.Errorf("%w: catalog cursor scope or filters changed", ErrConflict)

// ErrCatalogDefinitionNotFound means a published key has no readable winner.
var ErrCatalogDefinitionNotFound = fmt.Errorf("%w: catalog definition unavailable", ErrNotFound)

// ErrCatalogQueryTooLarge refuses a body or page exceeding its declared budget.
var ErrCatalogQueryTooLarge = errors.New("catalog query result exceeds body or relation budget")

// CatalogIndexReader adapts the existing published SQL model to a root-free
// library View. It starts no indexing and retains no per-project body cache.
type CatalogIndexReader struct{ repo *Repository }

var _ resourcefs.IndexReader = (*CatalogIndexReader)(nil)
var _ resourcefs.DefinitionReader = (*CatalogIndexReader)(nil)

// NewCatalogIndexReader reuses the process repository and its bounded WAL pool.
func NewCatalogIndexReader(repo *Repository) *CatalogIndexReader {
	return &CatalogIndexReader{repo: repo}
}
func (a *CatalogIndexReader) Query(ctx context.Context, scope string, q resourcefs.Query) (resourcefs.Page, error) {
	return a.repo.QueryCatalogResources(ctx, scope, q)
}
func (a *CatalogIndexReader) ReadDefinition(ctx context.Context, scope, generation, key string) (resourcefs.Definition, error) {
	return a.repo.ReadCatalogDefinition(ctx, scope, generation, key)
}

type queryGeneration struct {
	id, completeness, termBase string
	stale                      bool
	presentationReady          bool
	legacyTerms                bool
}

func (r *Repository) queryGeneration(ctx context.Context, packID, requested string) (queryGeneration, error) {
	var current sql.NullString
	var config int64
	err := r.db.QueryRowContext(ctx, `SELECT p.current_generation_id,p.config_revision FROM packs p WHERE p.id=?`, packID).Scan(&current, &config)
	if errors.Is(err, sql.ErrNoRows) {
		return queryGeneration{}, ErrNotFound
	}
	if err != nil {
		return queryGeneration{}, err
	}
	if requested == "" {
		requested = current.String
	}
	if requested == "" {
		// A never-built pack has no current generation and built_revision < 0.
		// A config/source change may deliberately clear the pointer while an old
		// generation exists; preserve that stale-vs-not-built distinction for
		// generation-backed legacy adapters.
		var historical int
		if err = r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM catalog_generations WHERE pack_id=? AND status IN('ready','superseded'))`, packID).Scan(&historical); err != nil {
			return queryGeneration{}, err
		}
		if historical != 0 {
			return queryGeneration{}, ErrConflict
		}
		return queryGeneration{}, ErrCatalogNotBuilt
	}
	var g queryGeneration
	var status, version, presentationVersion string
	var revision int64
	err = r.db.QueryRowContext(ctx, `SELECT id,status,config_revision,completeness,query_version,recipe_presentation_version,COALESCE((SELECT b.base_id FROM catalog_term_bases b WHERE b.pack_id=g.pack_id AND b.generation_id=g.id),'') FROM catalog_generations g WHERE pack_id=? AND id=? AND retired_at IS NULL`, packID, requested).Scan(&g.id, &status, &revision, &g.completeness, &version, &presentationVersion, &g.termBase)
	if errors.Is(err, sql.ErrNoRows) {
		return g, ErrCatalogCursorConflict
	}
	if err != nil {
		return g, err
	}
	if status != "ready" && status != "superseded" {
		return g, ErrCatalogCursorConflict
	}
	g.legacyTerms = version == legacyCatalogQueryVersion
	if version != catalogQueryVersion && !g.legacyTerms {
		return g, ErrCatalogQueryNotBuilt
	}
	var source, built int64
	if err = r.db.QueryRowContext(ctx, `SELECT COALESCE(source_revision,0),COALESCE(built_revision,-1) FROM pack_catalog_state WHERE pack_id=?`, packID).Scan(&source, &built); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return g, err
	}
	g.stale = g.id != current.String || revision != config || source != built
	g.presentationReady = presentationVersion == "recipe-display-v1"
	return g, nil
}

type queryCursor struct {
	Version    int    `json:"v"`
	Generation string `json:"g"`
	Filter     string `json:"f"`
	Score      int    `json:"s"`
	Sort       string `json:"o"`
	Key        string `json:"k"`
	Tie        string `json:"t,omitempty"`
	Before     bool   `json:"b,omitempty"`
}

func catalogQueryFingerprint(pack string, q resourcefs.Query) string {
	q.Cursor, q.Generation = "", ""
	q.Seek, q.WithTotal = "", false
	q.Position, q.AtKey = nil, ""
	parts := []any{pack, q}
	if catalogQueryHasRegex(q) {
		parts = append(parts, catalogRegexFingerprintVersion())
	}
	body, _ := json.Marshal(parts)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
func decodeQueryCursor(value string) (queryCursor, error) {
	var c queryCursor
	if len(value) > 65536 {
		return c, ErrInvalidArgument
	}
	body, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return c, ErrInvalidArgument
	}
	if err = json.Unmarshal(body, &c); err != nil || c.Version != 1 || c.Generation == "" || c.Filter == "" || c.Key == "" || c.Sort == "" || c.Score < 0 || c.Score > 7 || !utf8.ValidString(c.Sort) {
		return c, ErrInvalidArgument
	}
	return c, nil
}

func normalizeCatalogQuery(q resourcefs.Query) (resourcefs.Query, error) {
	if !utf8.ValidString(q.OutputText) || strings.ContainsRune(q.OutputText, 0) || utf8.RuneCountInString(q.OutputText) > 160 {
		return q, ErrInvalidArgument
	}
	q.OutputText = catalogNormalizeSearchText(q.OutputText)
	if q.OutputText != "" && (q.Kind != "recipe" || q.Registry != "recipe") {
		return q, ErrInvalidArgument
	}
	switch q.Sort {
	case "", "def", "id", "name", "type":
	default:
		return q, ErrInvalidArgument
	}
	if q.Order == "" {
		q.Order = "asc"
	}
	if (q.Order != "asc" && q.Order != "desc") || (q.Seek != "" && q.Seek != "last") || (q.Seek != "" && q.Cursor != "") {
		return q, ErrInvalidArgument
	}
	if !utf8.ValidString(q.Text) {
		return q, ErrInvalidArgument
	}
	q.Text = catalogNormalizeSearchText(q.Text)
	if strings.HasPrefix(q.Text, "#") {
		q.Text = "#" + strings.TrimSpace(q.Text[1:])
	}
	// The item-grid predicate treats a bare prefix as an unfinished filter.
	// Search-preview callers can avoid issuing a request until it has a value.
	if q.Text == "#" || q.Text == "@" {
		q.Text = ""
	}
	if !utf8.ValidString(q.Namespace) || strings.ContainsRune(q.Namespace, 0) || utf8.RuneCountInString(q.Namespace) > 160 || len(q.Filters) > 16 {
		return q, ErrInvalidArgument
	}
	q.Namespace = catalogQueryNormalize(q.Namespace)
	if q.FilterMode == "" {
		q.FilterMode = "and"
	}
	if q.FilterMode != "and" && q.FilterMode != "or" {
		return q, ErrInvalidArgument
	}
	q.Filters = append([]resourcefs.Filter(nil), q.Filters...)
	for i, filter := range q.Filters {
		if !utf8.ValidString(filter.Text) || strings.ContainsRune(filter.Text, 0) || utf8.RuneCountInString(filter.Text) > 160 {
			return q, ErrInvalidArgument
		}
		if filter.Field == "namespace" {
			filter.Text = strings.ToLower(filter.Text)
		} else if filter.Field == "text" {
			filter.Text = catalogNormalizeSearchText(filter.Text)
		} else {
			filter.Text = catalogQueryNormalize(filter.Text)
		}
		if filter.Text == "" {
			return q, ErrInvalidArgument
		}
		switch filter.Field {
		case "text", "tag", "namespace":
		default:
			return q, ErrInvalidArgument
		}
		q.Filters[i] = filter
	}
	for _, aliases := range append([][]string{q.Aliases}, catalogFilterAliases(q.Filters)...) {
		if len(aliases) > 16 {
			return q, ErrInvalidArgument
		}
		for _, alias := range aliases {
			if alias == "" || !utf8.ValidString(alias) || strings.ContainsRune(alias, 0) || len(alias) > 1024 {
				return q, ErrInvalidArgument
			}
		}
	}
	if q.Limit == 0 {
		q.Limit = 60
	}
	if q.Locale == "" {
		q.Locale = "zh_cn"
	}
	if q.Limit < 1 || q.Limit > 200 || !utf8.ValidString(q.Text) || utf8.RuneCountInString(q.Text) > 160 || len(q.Kind) > 64 || len(q.Registry) > 128 || len(q.Source) > 256 || len(q.RelatedTo) > 1024 || len(q.RelatedRegistry) > 128 || len(q.Locale) > 24 || len(q.Generation) > 256 {
		return q, ErrInvalidArgument
	}
	if q.ParseState != "" && (q.ParseState != "unparsed" || q.Kind != "recipe" || q.Registry != "recipe") {
		return q, ErrInvalidArgument
	}
	if q.RelatedTo != "" {
		if q.Kind != "recipe" || q.Registry != "recipe" || q.RelatedRegistry != "item" || (q.Role != "input" && q.Role != "output" && q.Role != "mention" && q.Role != "all") || q.Limit > 100 {
			return q, ErrInvalidArgument
		}
	} else if q.Role != "" || q.RelatedRegistry != "" {
		return q, ErrInvalidArgument
	}
	if q.Position != nil || q.AtKey != "" {
		if q.Generation == "" || q.RelatedTo == "" || q.Cursor != "" || q.Seek != "" ||
			(q.Sort != "" && q.Sort != "def") || q.Order != "asc" || q.Text != "" || len(q.Filters) != 0 ||
			len(q.AtKey) > 128 || strings.ContainsRune(q.AtKey, 0) ||
			(q.Position != nil && (*q.Position < 0 || q.AtKey != "")) {
			return q, ErrInvalidArgument
		}
		q.WithTotal = true
	}
	return q, nil
}

// QueryCatalogResources searches the whole published index and loads summaries
// only. Filtering, seek pagination and relation selection run inside one WAL
// snapshot; bodies and complete name/tag catalogs are never loaded here.
func (r *Repository) QueryCatalogResources(ctx context.Context, packID string, query resourcefs.Query) (page resourcefs.Page, err error) {

	q, err := normalizeCatalogQuery(query)
	if err != nil {
		return page, err
	}
	if m, e := r.mount(ctx, packID, query.Generation, query.Locale); e != nil {
		return page, e
	} else if m != nil {
		return m.query(ctx, query)
	}
	fingerprint := catalogQueryFingerprint(packID, q)
	var cursor queryCursor
	if q.Cursor != "" {
		cursor, err = decodeQueryCursor(q.Cursor)
		if err != nil {
			return page, err
		}
		if cursor.Filter != fingerprint || (q.Generation != "" && q.Generation != cursor.Generation) {
			return page, ErrCatalogCursorConflict
		}
		if !catalogQueryUsesRanking(q) && cursor.Score != 0 {
			return page, ErrCatalogCursorConflict
		}
		q.Generation = cursor.Generation
	}
	page.Resources = []resourcefs.Resource{}
	regexSession, err := newCatalogRegexSession(ctx, q)
	if err != nil {
		return page, err
	}
	if regexSession != nil {
		defer regexSession.close()
		ctx = regexSession.ctx
	}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		g, err := tx.queryGeneration(ctx, packID, q.Generation)
		if err != nil {
			return err
		}
		if (q.Role == "mention" || q.Role == "all" || q.ParseState != "") && !g.presentationReady {
			return ErrCatalogQueryNotBuilt
		}
		page.Generation, page.Completeness, page.Stale = g.id, g.completeness, g.stale
		statement, args := catalogQueryPlanForGeneration(packID, g, q, cursor, regexSession, false)
		if q.Position != nil || q.AtKey != "" {
			position, err := tx.catalogRecipeLocation(ctx, q, statement, args)
			if err != nil {
				return err
			}
			start := position - position%q.Limit
			page.Start, page.SelectionIndex = &start, &position
			statement += " OFFSET :page_start"
			args = append(args, sql.Named("page_start", start))
		}
		rows, err := tx.db.QueryContext(ctx, statement, args...)
		if err != nil {
			return err
		}
		anchors := make([]queryCursor, 0, q.Limit)
		extra := false
		for rows.Next() {
			var resource resourcefs.Resource
			var sort string
			var tie string
			var rank int
			if err = rows.Scan(&resource.KeyID, &resource.ID, &resource.Kind, &resource.Registry, &resource.Type, &resource.Availability, &resource.SourceName, &resource.SourceID, &resource.DefinitionID, &resource.DefinitionPath, &resource.File.Path, &resource.File.Revision, &resource.File.Size, &resource.Name, &resource.NameLocale, &sort, &rank, &tie); err != nil {
				rows.Close()
				return err
			}
			if len(page.Resources) == q.Limit {
				extra = true
				break
			}
			resource.Relations = []resourcefs.Relation{}
			page.Resources = append(page.Resources, resource)
			anchors = append(anchors, queryCursor{Version: 1, Generation: g.id, Filter: fingerprint, Score: rank, Sort: sort, Tie: tie, Key: resource.KeyID})
		}
		err = errors.Join(rows.Err(), rows.Close())
		if err != nil {
			return err
		}
		if q.Seek == "last" || cursor.Before {
			for i, j := 0, len(page.Resources)-1; i < j; i, j = i+1, j-1 {
				page.Resources[i], page.Resources[j] = page.Resources[j], page.Resources[i]
				anchors[i], anchors[j] = anchors[j], anchors[i]
			}
		}
		if len(anchors) > 0 {
			previous, next := q.Cursor != "" || (page.Start != nil && *page.Start > 0), extra
			if q.Seek == "last" {
				previous, next = extra, false
			} else if cursor.Before {
				previous, next = extra, true
			}
			encode := func(c queryCursor, before bool) string {
				c.Before = before
				body, _ := json.Marshal(c)
				return base64.RawURLEncoding.EncodeToString(body)
			}
			if next {
				page.NextCursor = encode(anchors[len(anchors)-1], false)
			}
			if previous {
				page.PreviousCursor = encode(anchors[0], true)
			}
		}
		if q.WithTotal {
			statement, args := catalogQueryPlanForGeneration(packID, g, q, queryCursor{}, regexSession, true)
			var total int64
			if err = tx.db.QueryRowContext(ctx, statement, args...).Scan(&total); err != nil {
				return err
			}
			page.Total = &total
		}
		if page.SelectionIndex != nil && (page.Total == nil || int64(*page.SelectionIndex) >= *page.Total) {
			return ErrCatalogKeyNotFound
		}
		if len(page.Resources) > 0 {
			return tx.queryRecipeRelations(ctx, packID, g.id, page.Resources)
		}
		return nil
	})
	if regexSession != nil {
		err = regexSession.failure(err)
	}
	if err != nil {
		// A canceled or budget-limited query must not expose an incomplete page.
		return resourcefs.Page{}, err
	}
	return page, err
}

// catalogRecipeLocation computes an ordinal in the same ordered relation
// set and database snapshot used for the page. A linked key cannot resolve to
// some other neighbor just because the generation changed.
func (r *Repository) catalogRecipeLocation(ctx context.Context, q resourcefs.Query, pageSQL string, args []any) (int, error) {
	if q.Position != nil {
		return *q.Position, nil
	}
	ordered := strings.TrimSuffix(pageSQL, " LIMIT :limit")
	statement := `SELECT ordinal FROM (
		SELECT query_key, ROW_NUMBER() OVER (ORDER BY query_sort,query_key)-1 AS ordinal FROM (` + ordered + `)
	) WHERE query_key=:target_key`
	var ordinal int
	err := r.db.QueryRowContext(ctx, statement, append(args, sql.Named("target_key", q.AtKey))...).Scan(&ordinal)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrCatalogKeyNotFound
	}
	return ordinal, err
}

func (r *Repository) queryRecipeRelations(ctx context.Context, pack, generation string, resources []resourcefs.Resource) error {
	args := []any{pack, generation}
	holders := make([]string, len(resources))
	positions := map[string]int{}
	for i, res := range resources {
		if res.Kind != "recipe" {
			continue
		}
		holders[len(positions)] = "?"
		args = append(args, res.KeyID)
		positions[res.KeyID] = i
	}
	if len(positions) == 0 {
		return nil
	}
	holders = holders[:len(positions)]
	rows, err := r.db.QueryContext(ctx, `SELECT ref.recipe_key_id,ref.role,ref.ref_kind,ref.target_id,ref.slot,ref.alternative,ref.count,ref.certainty FROM catalog_query_entries active
 CROSS JOIN catalog_query_recipe_refs ref ON ref.pack_id=active.pack_id AND ref.generation_id=COALESCE(active.term_owner,active.generation_id) AND ref.recipe_key_id=active.key_id
 WHERE active.pack_id=? AND active.generation_id=? AND active.key_id IN (`+strings.Join(holders, ",")+`) ORDER BY recipe_key_id,ref_no LIMIT 10001`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var key string
		var ref resourcefs.Relation
		if err = rows.Scan(&key, &ref.Role, &ref.Kind, &ref.Target, &ref.Slot, &ref.Alternative, &ref.Count, &ref.Certainty); err != nil {
			return err
		}
		count++
		if count > 10000 {
			return ErrCatalogQueryTooLarge
		}
		i := positions[key]
		resources[i].Relations = append(resources[i].Relations, ref)
	}
	return rows.Err()
}

// ReadCatalogDefinition reads exactly one winning immutable definition from a
// specified generation, never a newer mutable compatibility payload.
func (r *Repository) ReadCatalogDefinition(ctx context.Context, packID, generation, key string) (result resourcefs.Definition, err error) {

	if packID == "" || generation == "" || key == "" || len(key) > 256 || len(generation) > 256 {
		return result, ErrInvalidArgument
	}
	if m, e := r.mount(ctx, packID, generation, ""); e != nil {
		return result, e
	} else if m != nil {
		return m.definition(key)
	}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		g, err := tx.queryGeneration(ctx, packID, generation)
		if err != nil {
			return err
		}
		result.Generation, result.Stale = g.id, g.stale
		var size int64
		err = tx.db.QueryRowContext(ctx, `SELECT length(CAST(d.raw_text AS BLOB)),d.id,d.archive_path,k.resource_key,k.kind,k.registry,pr.source_id,ri.logical_path,f.sha256,f.size_bytes FROM catalog_entries e JOIN content_keys k ON k.pack_id=e.pack_id AND k.id=e.key_id JOIN content_definitions d ON d.pack_id=e.pack_id AND d.id=e.winner_definition_id JOIN parse_runs pr ON pr.pack_id=d.pack_id AND pr.id=d.run_id JOIN parse_run_inputs ri ON ri.pack_id=d.pack_id AND ri.run_id=d.run_id AND ri.input_no=d.input_no JOIN file_objects f ON f.id=ri.file_id WHERE e.pack_id=? AND e.generation_id=? AND e.key_id=? AND d.raw_text IS NOT NULL`, packID, g.id, key).Scan(&size, &result.Resource.DefinitionID, &result.Resource.DefinitionPath, &result.Resource.ID, &result.Resource.Kind, &result.Resource.Registry, &result.Resource.SourceID, &result.Resource.File.Path, &result.Resource.File.Revision, &result.Resource.File.Size)
		if errors.Is(err, sql.ErrNoRows) {
			return tx.readPublishedRecipeBody(ctx, packID, g.id, key, &result)
		}
		if err != nil {
			return err
		}
		if size > 16*1024*1024 {
			return ErrCatalogQueryTooLarge
		}
		result.Resource.KeyID = key
		result.Origin = "selected_definition"
		return tx.db.QueryRowContext(ctx, `SELECT raw_text FROM content_definitions WHERE pack_id=? AND id=?`, packID, result.Resource.DefinitionID).Scan(&result.Body)
	})
	return result, err
}

func catalogQueryStatement(packID, generation string, q resourcefs.Query, cursor queryCursor) (string, []any) {
	return catalogQueryStatementWithRegex(packID, generation, q, cursor, nil)
}

// catalogQueryDisplayColumns and catalogQueryDisplayFrom hold the one shared
// summary projection. The paged browse, the single-key detail and the bounded
// name batch must resolve availability, definition identity and the display
// name fallback (locale -> en_us -> resource id) from the same SQL text, so a
// detail read can never drift from what the page that linked to it showed.
func catalogQueryDisplayColumns() string {
	return `q.key_id AS query_key,q.resource_id,q.kind,q.registry,q.resource_type,e.availability,q.source_name,COALESCE(pr.source_id,''),COALESCE(d.id,''),COALESCE(d.archive_path,q.path),
    COALESCE(ri.logical_path,''),COALESCE(f.sha256,''),COALESCE(f.size_bytes,0),
    COALESCE((SELECT value FROM catalog_query_terms t WHERE t.pack_id=q.pack_id AND t.generation_id=COALESCE(q.term_owner,q.generation_id) AND t.key_id=q.key_id AND t.role='name' AND t.locale=:locale),
      (SELECT value FROM catalog_query_terms t WHERE t.pack_id=q.pack_id AND t.generation_id=COALESCE(q.term_owner,q.generation_id) AND t.key_id=q.key_id AND t.role='name' AND t.locale='en_us'),q.resource_id),
    COALESCE((SELECT locale FROM catalog_query_terms t WHERE t.pack_id=q.pack_id AND t.generation_id=COALESCE(q.term_owner,q.generation_id) AND t.key_id=q.key_id AND t.role='name' AND t.locale=:locale),
      (SELECT locale FROM catalog_query_terms t WHERE t.pack_id=q.pack_id AND t.generation_id=COALESCE(q.term_owner,q.generation_id) AND t.key_id=q.key_id AND t.role='name' AND t.locale='en_us'),'')`
}

func catalogQueryDisplayFrom() string {
	return ` FROM catalog_query_entries q JOIN catalog_entries e ON e.pack_id=q.pack_id AND e.generation_id=q.generation_id AND e.key_id=q.key_id
    LEFT JOIN content_definitions d ON d.pack_id=e.pack_id AND d.id=e.winner_definition_id
    LEFT JOIN parse_runs pr ON pr.pack_id=d.pack_id AND pr.id=d.run_id
    LEFT JOIN parse_run_inputs ri ON ri.pack_id=d.pack_id AND ri.run_id=d.run_id AND ri.input_no=d.input_no
    LEFT JOIN file_objects f ON f.id=ri.file_id `
}

// catalogDisplayScanTargets binds one shared projection row to a Resource. The
// caller must pass the address of the variable it reads back, because a returned
// struct would only copy the pre-scan zeros.
func catalogDisplayScanTargets(res *resourcefs.Resource) []any {
	return []any{&res.KeyID, &res.ID, &res.Kind, &res.Registry, &res.Type, &res.Availability, &res.SourceName, &res.SourceID, &res.DefinitionID, &res.DefinitionPath, &res.File.Path, &res.File.Revision, &res.File.Size, &res.Name, &res.NameLocale}
}

func scanCatalogDisplayRow(rows interface{ Scan(...any) error }) (resourcefs.Resource, error) {
	var res resourcefs.Resource
	err := rows.Scan(catalogDisplayScanTargets(&res)...)
	return res, err
}

func catalogQueryStatementWithRegex(packID, generation string, q resourcefs.Query, cursor queryCursor, regexSession *catalogRegexSession) (string, []any) {
	return catalogQueryPlan(packID, generation, q, cursor, regexSession, false)
}

func catalogQueryUsesRanking(q resourcefs.Query) bool {
	return q.Sort == "" && catalogQueryRanked(q.Text)
}

func catalogQueryReversed(q resourcefs.Query, cursor queryCursor) bool {
	return (q.Order == "desc") != (q.Seek == "last" || cursor.Before)
}

func catalogQueryPlan(packID, generation string, q resourcefs.Query, cursor queryCursor, regexSession *catalogRegexSession, count bool) (string, []any) {
	return catalogQueryPlanForGeneration(packID, queryGeneration{id: generation}, q, cursor, regexSession, count)
}

func catalogQueryPlanForGeneration(packID string, g queryGeneration, q resourcefs.Query, cursor queryCursor, regexSession *catalogRegexSession, count bool) (string, []any) {
	generation, base := g.id, g.termBase
	args := []any{sql.Named("pack", packID), sql.Named("generation", generation), sql.Named("locale", q.Locale), sql.Named("kind", q.Kind), sql.Named("registry", q.Registry), sql.Named("source", q.Source), sql.Named("limit", q.Limit+1)}
	prefix, join, score := "", "", "0"
	if base != "" {
		args = append(args, sql.Named("term_base", base))
	}
	builder := catalogMatchBuilder{legacyTerms: g.legacyTerms, pack: packID, generation: generation, base: base, args: &args, regexSession: regexSession}
	if catalogQueryRanked(q.Text) {
		statement := ""
		if strings.HasPrefix(q.Text, "#") {
			statement = builder.tag(q.Text[1:], q.Aliases)
		} else {
			statement = builder.text(q.Text)
		}
		prefix = "WITH query_matches AS (" + statement + ") "
		join = " JOIN query_matches m ON m.key_id=q.key_id "
		if catalogQueryUsesRanking(q) {
			score = "m.score"
		}
	}
	where := `q.pack_id=:pack AND q.generation_id=:generation`
	if q.OutputText != "" {
		matches := builder.text(q.OutputText)
		predicate := `target.key_id IN(SELECT key_id FROM (` + matches + `))`
		if !strings.HasPrefix(q.OutputText, "/") {
			predicate += ` OR instr(lower(ref.target_id),` + builder.bind("output_text", q.OutputText) + `)>0`
		} else {
			predicate += " OR " + builder.regexValue(q.OutputText, "ref.target_id")
		}
		where += ` AND q.key_id IN(SELECT ref.recipe_key_id FROM catalog_query_recipe_refs ref LEFT JOIN catalog_query_entries target ON target.pack_id=ref.pack_id AND target.generation_id=:generation AND target.registry='item' AND target.resource_id=ref.target_id AND target.kind=CASE WHEN ref.ref_kind='item_tag' THEN 'tag' ELSE 'item_model' END WHERE ref.pack_id=:pack AND ` + builder.projectionOwner("ref", "recipe_key_id") + ` AND ref.role='output' AND ref.ref_kind IN('item','item_tag') AND (` + predicate + `))`
	}
	if q.ParseState == "unparsed" {
		where += ` AND EXISTS(SELECT 1 FROM catalog_recipe_presentations rp WHERE rp.pack_id=q.pack_id AND rp.generation_id=COALESCE(q.term_owner,q.generation_id) AND rp.key_id=q.key_id AND json_extract(rp.presentation,'$.parseStatus')<>'parsed')`
	}
	if q.Kind != "" {
		where += ` AND q.kind=:kind`
	}
	if q.Registry != "" {
		where += ` AND q.registry=:registry`
	}
	if q.Source != "" {
		where += ` AND pr.source_id=:source`
	}
	if strings.HasPrefix(q.Text, "@") {
		where += " AND " + builder.namespacePrefix(q.Text[1:])
	}
	if q.Namespace != "" {
		where += " AND (" + builder.idPrefix(q.Namespace+":") + ")"
	}
	conditions := make([]string, 0, len(q.Filters))
	for _, filter := range q.Filters {
		condition := ""
		switch filter.Field {
		case "namespace":
			condition = builder.namespacePrefix(filter.Text)
		case "tag":
			condition = "q.key_id IN (SELECT key_id FROM (" + builder.tag(filter.Text, filter.Aliases) + "))"
		case "text":
			condition = "q.key_id IN (SELECT key_id FROM (" + builder.text(filter.Text) + "))"
		}
		conditions = append(conditions, "("+condition+")")
	}
	if len(conditions) > 0 {
		op := " AND "
		if q.FilterMode == "or" {
			op = " OR "
		}
		where += " AND (" + strings.Join(conditions, op) + ")"
	}
	if q.RelatedTo != "" {
		args = append(args, sql.Named("related", q.RelatedTo), sql.Named("role", q.Role))
		where += ` AND q.key_id IN (
    SELECT ref.recipe_key_id FROM catalog_query_recipe_refs ref INDEXED BY catalog_query_recipe_reverse WHERE ref.pack_id=:pack AND ` + builder.projectionOwner("ref", "recipe_key_id") + ` AND ref.ref_kind='item' AND ref.target_id=:related AND (ref.role=:role OR (:role='all' AND ref.role IN('input','output','mention')))
    UNION SELECT ref.recipe_key_id FROM content_keys item CROSS JOIN catalog_tag_members tm INDEXED BY catalog_query_tag_reverse ON tm.pack_id=item.pack_id AND tm.member_key_id=item.id AND ` + builder.projectionOwner("tm", "tag_key_id") + ` AND tm.certainty='confirmed'
     CROSS JOIN content_keys tag ON tag.pack_id=tm.pack_id AND tag.id=tm.tag_key_id AND tag.kind='tag' AND tag.registry='item'
     CROSS JOIN catalog_query_recipe_refs ref INDEXED BY catalog_query_recipe_reverse ON ref.pack_id=:pack AND ` + builder.projectionOwner("ref", "recipe_key_id") + ` AND ref.ref_kind='item_tag' AND ref.target_id=tag.resource_key AND (ref.role=:role OR (:role='all' AND ref.role IN('input','output','mention')))
     WHERE item.pack_id=:pack AND item.kind='item_model' AND item.registry='item' AND item.resource_key=:related
   )`
	}
	from := catalogQueryDisplayFrom() + join
	if count {
		return prefix + `SELECT COUNT(*)` + from + ` WHERE ` + where, args
	}
	sortKey, tieKey, key := "q.sort_key", "", "q.key_id"
	switch q.Sort {
	case "id":
		sortKey, tieKey = "q.id_order", "q.sort_key"
	case "type":
		sortKey, tieKey = "q.type_order", "q.sort_key"
	case "name":
		// Merge two indexed order streams: explicit translations and the shared
		// fallback excluding those overrides. Dense historical projections also
		// satisfy this rule, so their existing cursors retain the same order.
		from += ` JOIN catalog_query_name_orders n ON n.pack_id=q.pack_id AND n.generation_id=COALESCE(q.term_owner,q.generation_id) AND n.key_id=q.key_id `
		where += ` AND n.pack_id=:pack`
		if q.Kind != "" {
			where += ` AND n.kind=:kind`
		}
		if q.Registry != "" {
			where += ` AND n.registry=:registry`
		}
		sortKey, tieKey, key = "n.name_order", "n.base_order", "n.key_id"
	}
	columns, values := []string{sortKey}, []string{":lastsort"}
	if catalogQueryUsesRanking(q) {
		columns, values = append([]string{score}, columns...), append([]string{":lastscore"}, values...)
	}
	if tieKey != "" {
		columns, values = append(columns, tieKey), append(values, ":lasttie")
	}
	columns, values = append(columns, key), append(values, ":lastkey")
	reversed := catalogQueryReversed(q, cursor)
	if q.Cursor != "" {
		args = append(args, sql.Named("lastscore", cursor.Score), sql.Named("lastsort", cursor.Sort), sql.Named("lasttie", cursor.Tie), sql.Named("lastkey", cursor.Key))
		op := ">"
		if reversed {
			op = "<"
		}
		where += ` AND (` + strings.Join(columns, ",") + `)` + op + `(` + strings.Join(values, ",") + `)`
	}
	order := strings.Join(columns, ",")
	if reversed {
		order = strings.Join(columns, " DESC,") + " DESC"
	}
	tieProjection := tieKey
	if tieProjection == "" {
		tieProjection = "q.sort_key"
	}
	projection := `SELECT ` + catalogQueryDisplayColumns() + `,` + sortKey + ` AS query_sort,` + score + ` AS query_score,` + tieProjection + ` AS query_tie` + from + ` WHERE ` + where
	statement := prefix + projection + ` ORDER BY ` + order + ` LIMIT :limit`
	if q.Sort == "name" {
		// Keep the union outside the joins. SQLite can merge both index streams
		// directly rather than materializing all candidates and sorting a temp
		// table before answering a bounded page.
		aliases := []string{"query_sort", "query_tie", "query_key"}
		if catalogQueryUsesRanking(q) {
			aliases = append([]string{"query_score"}, aliases...)
		}
		compoundOrder := strings.Join(aliases, ",")
		if reversed {
			compoundOrder = strings.Join(aliases, " DESC,") + " DESC"
		}
		streams := func(owner string) string {
			source := projection + " AND n.generation_id=" + owner
			return source + ` AND n.locale=:locale AND :locale<>'' UNION ALL ` + source + ` AND n.locale='' AND NOT EXISTS(SELECT 1 FROM catalog_query_name_orders override WHERE override.pack_id=:pack AND override.generation_id=n.generation_id AND override.key_id=n.key_id AND override.locale=:locale AND :locale<>'')`
		}
		statement = prefix + streams(":generation")
		if base != "" {
			statement += " UNION ALL " + streams(":term_base")
		}
		statement += " ORDER BY " + compoundOrder + " LIMIT :limit"
	}
	return statement, args
}
