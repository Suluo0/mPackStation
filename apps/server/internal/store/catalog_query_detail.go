package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// ErrCatalogKeyNotFound means the requested key is absent from that exact
// published generation. Callers must not retry against the latest catalog.
var ErrCatalogKeyNotFound = fmt.Errorf("%w: catalog key is not published in this generation", ErrNotFound)

// CatalogResourceDetail is one published key's summary at a pinned generation.
type CatalogResourceDetail struct {
	Generation      string
	Completeness    string
	Stale           bool
	Resource        resourcefs.Resource
	Recipe          *CatalogRecipePresentation
	DefinitionState *CatalogDefinitionState
}

// DefinitionState is recorded by the selected immutable parser run, never
// inferred from the presence/absence of relation edges or availability.
type CatalogDefinitionState struct {
	ParseStatus   string          `json:"parseStatus"`
	RuntimeStatus string          `json:"runtimeStatus"`
	Diagnostics   json.RawMessage `json:"diagnostics"`
	SourceFile    string          `json:"sourceFile,omitempty"`
}

// CatalogNameItem is one requested resource ID resolved inside one generation.
// The shared projection also carries availability and definition identity; this
// read keeps only what the published name/icon contract exposes.
type CatalogNameItem struct {
	ID           string
	KeyID        string
	Name         string
	NameLocale   string
	SourceName   string
	IconStatus   string
	IconMime     string
	IconWidth    int
	IconHeight   int
	IconRenderer string
	IconSHA256   string
	IconReason   string
}

// CatalogNameBatch resolves a bounded ID list inside one generation. Missing
// holds the requested IDs that generation does not publish for this scope.
type CatalogNameBatch struct {
	Generation   string
	Completeness string
	Stale        bool
	Items        []CatalogNameItem
	Missing      []string
}

// catalogDisplayArgs binds the shared projection's three named parameters plus
// the caller's own placeholders, which the driver matches by name.
func catalogDisplayArgs(pack, generation, locale string) []any {
	return []any{sql.Named("pack", pack), sql.Named("generation", generation), sql.Named("locale", locale)}
}

// ReadCatalogResourceDetail reads exactly one published key from a specified
// generation. It shares the page projection SQL, so a detail row cannot drift
// from the list row that linked to it, and it never falls back to a newer
// generation or to the mutable compatibility catalog.
func (r *Repository) ReadCatalogResourceDetail(ctx context.Context, packID, requested, keyID, locale string) (result CatalogResourceDetail, err error) {

	if keyID == "" || len(keyID) > 256 || strings.ContainsRune(keyID, 0) || !utf8.ValidString(keyID) || !utf8.ValidString(locale) || strings.ContainsRune(locale, 0) {
		return result, ErrInvalidArgument
	}
	if m, e := r.mount(ctx, packID, requested, locale); e != nil {
		return result, e
	} else if m != nil {
		return m.detail(keyID)
	}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		g, err := tx.queryGeneration(ctx, packID, requested)
		if err != nil {
			return err
		}
		result.Generation, result.Completeness, result.Stale = g.id, g.completeness, g.stale
		args := append(catalogDisplayArgs(packID, g.id, locale), sql.Named("key", keyID))
		rows, err := tx.db.QueryContext(ctx, `SELECT `+catalogQueryDisplayColumns()+catalogQueryDisplayFrom()+` WHERE q.pack_id=:pack AND q.generation_id=:generation AND q.key_id=:key`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		if !rows.Next() {
			if err = rows.Err(); err != nil {
				return err
			}
			return ErrCatalogKeyNotFound
		}
		res, err := scanCatalogDisplayRow(rows)
		if err != nil {
			return err
		}
		if err = rows.Err(); err != nil {
			return err
		}
		res.Relations = []resourcefs.Relation{}
		// queryRecipeRelations appends into the slice it is given, so the single
		// detail row must be read back out of that slice rather than left behind.
		relations := []resourcefs.Resource{res}
		if err = tx.queryRecipeRelations(ctx, packID, g.id, relations); err != nil {
			return err
		}
		result.Resource = relations[0]
		if res.Kind == "recipe" {
			var raw string
			err = tx.db.QueryRowContext(ctx, `SELECT p.presentation FROM catalog_query_entries q JOIN catalog_recipe_presentations p
 ON p.pack_id=q.pack_id AND p.generation_id=COALESCE(q.term_owner,q.generation_id) AND p.key_id=q.key_id
 WHERE q.pack_id=? AND q.generation_id=? AND q.key_id=?`, packID, g.id, keyID).Scan(&raw)
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if err == nil {
				var presentation CatalogRecipePresentation
				if err = json.Unmarshal([]byte(raw), &presentation); err != nil {
					return err
				}
				result.Recipe = &presentation
			}
		}
		if res.DefinitionID != "" {
			var state CatalogDefinitionState
			var diagnostics, logicalPath string
			if err = tx.db.QueryRowContext(ctx, `SELECT d.parse_status,d.runtime_status,d.diagnostics,i.logical_path
 FROM content_definitions d JOIN parse_run_inputs i
 ON i.pack_id=d.pack_id AND i.run_id=d.run_id AND i.input_no=d.input_no
 WHERE d.pack_id=? AND d.id=?`, packID, res.DefinitionID).Scan(&state.ParseStatus, &state.RuntimeStatus, &diagnostics, &logicalPath); err != nil {
				return err
			}
			state.Diagnostics = json.RawMessage(diagnostics)
			if name := path.Base(strings.ReplaceAll(logicalPath, "\\", "/")); name != "." && name != "/" {
				state.SourceFile = name
			}
			result.DefinitionState = &state
		}
		return nil
	})
	return result, err
}

// ResolveCatalogNames turns a bounded list of MC resource IDs into the display
// rows a preview or recipe graph needs, inside one pinned generation. IDs are
// scoped by kind and registry, so the same ID in two registries stays apart, and
// an ID this generation does not publish is reported as missing rather than
// guessed from a newer catalog. One row per requested ID is enforced by
// content_keys' UNIQUE(pack_id,kind,registry,resource_key,qualifier) together
// with the publisher writing an empty qualifier, so the scan is bounded by the
// request length rather than by the size of the catalog.
func (r *Repository) ResolveCatalogNames(ctx context.Context, packID string, ids []string, kind, registry, locale, requested string) (result CatalogNameBatch, err error) {

	if len(ids) < 1 || len(ids) > 200 || !utf8.ValidString(locale) || strings.ContainsRune(locale, 0) || !utf8.ValidString(kind) || !utf8.ValidString(registry) {
		return result, ErrInvalidArgument
	}
	for _, id := range ids {
		if id == "" || len(id) > 1024 || !utf8.ValidString(id) || strings.ContainsRune(id, 0) {
			return result, ErrInvalidArgument
		}
	}
	seen := make(map[string]struct{}, len(ids))
	unique := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if m, e := r.mount(ctx, packID, requested, locale); e != nil {
		return result, e
	} else if m != nil {
		return m.names(unique, kind, registry)
	}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		g, err := tx.queryGeneration(ctx, packID, requested)
		if err != nil {
			return err
		}
		result.Generation, result.Completeness, result.Stale = g.id, g.completeness, g.stale
		placeholders := make([]string, len(unique))
		args := catalogDisplayArgs(packID, g.id, locale)
		args = append(args, sql.Named("kind", kind), sql.Named("registry", registry))
		for i, id := range unique {
			name := fmt.Sprintf("id%d", i)
			placeholders[i] = ":" + name
			args = append(args, sql.Named(name, id))
		}
		statement := `SELECT ` + catalogQueryDisplayColumns() + `,COALESCE(ic.status,''),COALESCE(ic.mime,''),COALESCE(ic.width,0),COALESCE(ic.height,0),COALESCE(ic.renderer_version,''),COALESCE(ic.input_sha256,''),COALESCE(ic.reason,'')` +
			catalogQueryDisplayFrom() + ` LEFT JOIN catalog_icons ic ON ic.pack_id=q.pack_id AND ic.generation_id=q.generation_id AND ic.key_id=q.key_id AND ic.view_kind='inventory'` +
			` WHERE q.pack_id=:pack AND q.generation_id=:generation AND q.kind=:kind AND q.registry=:registry AND q.resource_id IN (` + strings.Join(placeholders, ",") + `)` +
			` ORDER BY q.resource_id,q.sort_key,q.key_id`
		rows, err := tx.db.QueryContext(ctx, statement, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		taken := make(map[string]struct{}, len(unique))
		for rows.Next() {
			var item CatalogNameItem
			var res resourcefs.Resource
			targets := append(catalogDisplayScanTargets(&res), &item.IconStatus, &item.IconMime, &item.IconWidth, &item.IconHeight, &item.IconRenderer, &item.IconSHA256, &item.IconReason)
			if err = rows.Scan(targets...); err != nil {
				return err
			}
			if _, ok := taken[res.ID]; ok {
				continue
			}
			taken[res.ID] = struct{}{}
			item.ID, item.KeyID, item.Name, item.NameLocale, item.SourceName = res.ID, res.KeyID, res.Name, res.NameLocale, res.SourceName
			result.Items = append(result.Items, item)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		for _, id := range unique {
			if _, ok := taken[id]; !ok {
				result.Missing = append(result.Missing, id)
			}
		}
		if result.Items == nil {
			result.Items = []CatalogNameItem{}
		}
		if result.Missing == nil {
			result.Missing = []string{}
		}
		return nil
	})
	if err != nil {
		return CatalogNameBatch{}, err
	}
	// Request order is the caller's, so a preview list keeps its own ordering
	// instead of SQLite's resource_id collation.
	position := make(map[string]int, len(unique))
	for i, id := range unique {
		position[id] = i
	}
	sort.SliceStable(result.Items, func(i, j int) bool { return position[result.Items[i].ID] < position[result.Items[j].ID] })
	return result, nil
}
