package service

import (
	"context"
	"regexp"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/store"
)

// catalogScopePattern accepts published kind and registry names only. Counts use
// exact equality, so no wildcard or path separator reaches the SQL predicate.
var catalogScopePattern = regexp.MustCompile(`^[a-z0-9_.-]{1,64}$`)

// CatalogStats carries the whole-generation counts the index header needs.
// These are scope totals, not the current page size and not the filtered total.
type CatalogStats struct {
	Generation     string `json:"generation"`
	Stale          bool   `json:"stale"`
	Completeness   string `json:"completeness"`
	Items          int64  `json:"items"`
	Recipes        int64  `json:"recipes"`
	CraftableItems int64  `json:"craftableItems"`
}

// CatalogNamespaceItem is one namespace with its published resource count.
type CatalogNamespaceItem struct {
	NS    string `json:"ns"`
	Count int64  `json:"count"`
}

// CatalogNamespaceListing is one bounded namespace page for one generation.
type CatalogNamespaceListing struct {
	Generation   string                 `json:"generation"`
	Stale        bool                   `json:"stale"`
	Completeness string                 `json:"completeness"`
	Kind         string                 `json:"kind"`
	Registry     string                 `json:"registry"`
	Prefix       string                 `json:"prefix"`
	NextCursor   string                 `json:"nextCursor"`
	Namespaces   []CatalogNamespaceItem `json:"namespaces"`
}

// CatalogTagSuggestionItem is one tag ID with confirmed membership size.
type CatalogTagSuggestionItem struct {
	KeyID   string `json:"keyId"`
	ID      string `json:"id"`
	Members int64  `json:"members"`
}

// CatalogTagSuggestions is the bounded tag suggestion list.
type CatalogTagSuggestions struct {
	Generation   string                     `json:"generation"`
	Stale        bool                       `json:"stale"`
	Completeness string                     `json:"completeness"`
	Registry     string                     `json:"registry"`
	Tags         []CatalogTagSuggestionItem `json:"tags"`
}

// CatalogFilterCondition is one enabled condition and its independent count.
type CatalogFilterCondition struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
}

// CatalogFilterCountResult counts each enabled condition and the combined group.
type CatalogFilterCountResult struct {
	Generation   string                   `json:"generation"`
	Stale        bool                     `json:"stale"`
	Completeness string                   `json:"completeness"`
	Kind         string                   `json:"kind"`
	Registry     string                   `json:"registry"`
	Combined     int64                    `json:"combined"`
	Conditions   []CatalogFilterCondition `json:"conditions"`
}

func catalogMetadataScope(kind, registry, defaultKind, defaultRegistry string) (string, string, error) {
	if kind == "" {
		kind = defaultKind
	}
	if registry == "" {
		registry = defaultRegistry
	}
	if !catalogScopePattern.MatchString(kind) || !catalogScopePattern.MatchString(registry) {
		return "", "", ErrInvalidArgument
	}
	return kind, registry, nil
}

// catalogMetadataRegistry defaults and validates a tag registry name.
func catalogMetadataRegistry(registry string) (string, error) {
	if registry == "" {
		registry = "item"
	}
	if !catalogScopePattern.MatchString(registry) {
		return "", ErrInvalidArgument
	}
	return registry, nil
}

func catalogMetadataLimit(limit, def, max int) (int, error) {
	if limit == 0 {
		limit = def
	}
	if limit < 1 || limit > max {
		return 0, ErrInvalidArgument
	}
	return limit, nil
}

// GetCatalogStats reads the global item, recipe and craftable counts of one
// published generation. It never builds a catalog and never falls back to the
// full compatibility snapshot.
func (a *API) GetCatalogStats(ctx context.Context, packID, generation string) (CatalogStats, error) {
	return a.GetCatalogStatsForLocale(ctx, packID, generation, "")
}

// GetCatalogStatsForLocale pins the language before a client requests its
// first page, so totals, rows, icons and reverse lookups use the same version.
func (a *API) GetCatalogStatsForLocale(ctx context.Context, packID, generation, locale string) (CatalogStats, error) {
	if locale != "" {
		locale = catalogLocale(locale)
		if !catalogLocalePattern.MatchString(locale) {
			return CatalogStats{}, ErrInvalidArgument
		}
	}
	var result CatalogStats
	if err := a.ready(); err != nil {
		return result, err
	}
	if len(generation) > 256 || strings.ContainsRune(generation, 0) {
		return result, ErrInvalidArgument
	}
	// Minecraft meaning stays here: items are item_model/item, recipes are
	// recipe/recipe, and craftable counts distinct item outputs of that version.
	counts, err := a.repo.CountCatalogResources(ctx, packID, generation, store.CatalogCountRequest{Locale: locale,
		Scopes:   []store.CatalogScope{{Kind: "item_model", Registry: "item"}, {Kind: "recipe", Registry: "recipe"}},
		Relation: &store.CatalogRelationCount{Role: "output", RefKind: "item"},
	})
	if err != nil {
		return result, catalogQueryFailure(err)
	}
	result = CatalogStats{Generation: counts.Generation, Stale: counts.Stale, Completeness: counts.Completeness, Items: counts.Totals[0], Recipes: counts.Totals[1], CraftableItems: counts.Relation}
	return result, nil
}

// ListCatalogNamespaces returns per-namespace resource counts for one generation,
// ordered by count then namespace. The prefix form matches the old cross-source
// hint: a case-insensitive substring of the namespace segment.
func (a *API) ListCatalogNamespaces(ctx context.Context, packID string, kind, registry, prefix, generation, cursor string, limit int) (CatalogNamespaceListing, error) {
	defer a.beginIndexForeground()()
	var result CatalogNamespaceListing
	if err := a.ready(); err != nil {
		return result, err
	}
	kind, registry, err := catalogMetadataScope(kind, registry, "item_model", "item")
	if err != nil {
		return result, err
	}
	if len(generation) > 256 || strings.ContainsRune(generation, 0) {
		return result, ErrInvalidArgument
	}
	if limit, err = catalogMetadataLimit(limit, 50, 200); err != nil {
		return result, err
	}
	page, err := a.repo.ListCatalogNamespaces(ctx, packID, store.CatalogNamespaceQuery{Kind: kind, Registry: registry, Prefix: prefix, Generation: generation, Cursor: cursor, Limit: limit})
	if err != nil {
		return result, catalogQueryFailure(err)
	}
	result = CatalogNamespaceListing{Generation: page.Generation, Stale: page.Stale, Completeness: page.Completeness, Kind: page.Kind, Registry: page.Registry, Prefix: page.Prefix, NextCursor: page.NextCursor, Namespaces: []CatalogNamespaceItem{}}
	for _, item := range page.Namespaces {
		result.Namespaces = append(result.Namespaces, CatalogNamespaceItem{NS: item.Namespace, Count: item.Count})
	}
	return result, nil
}

// SuggestCatalogTags ranks tags by confirmed membership in one generation.
func (a *API) SuggestCatalogTags(ctx context.Context, packID, registry, needle, generation string, limit int) (CatalogTagSuggestions, error) {
	defer a.beginIndexForeground()()
	var result CatalogTagSuggestions
	if err := a.ready(); err != nil {
		return result, err
	}
	registry, err := catalogMetadataRegistry(registry)
	if err != nil {
		return result, err
	}
	if len(generation) > 256 || strings.ContainsRune(generation, 0) {
		return result, ErrInvalidArgument
	}
	if limit, err = catalogMetadataLimit(limit, 20, 100); err != nil {
		return result, err
	}
	page, err := a.repo.ListCatalogTagSuggestions(ctx, packID, store.CatalogTagSuggestionQuery{Registry: registry, Needle: needle, Generation: generation, Limit: limit})
	if err != nil {
		return result, catalogQueryFailure(err)
	}
	result = CatalogTagSuggestions{Generation: page.Generation, Stale: page.Stale, Completeness: page.Completeness, Registry: page.Registry, Tags: []CatalogTagSuggestionItem{}}
	for _, item := range page.Tags {
		result.Tags = append(result.Tags, CatalogTagSuggestionItem{KeyID: item.KeyID, ID: item.ID, Members: item.Members})
	}
	return result, nil
}

// CountCatalogFilters reports the workbench's advanced-filter condition counts.
// Conditions run through the same SQL predicates as the resource page query, so
// a condition cannot show two different numbers in two panels.
func (a *API) CountCatalogFilters(ctx context.Context, packID string, q resourcefs.Query) (CatalogFilterCountResult, error) {
	defer a.beginIndexForeground()()
	var result CatalogFilterCountResult
	if err := a.ready(); err != nil {
		return result, err
	}
	kind, registry, err := catalogMetadataScope(q.Kind, q.Registry, "item_model", "item")
	if err != nil {
		return result, err
	}
	q.Kind, q.Registry = kind, registry
	if len(q.Generation) > 256 || strings.ContainsRune(q.Generation, 0) {
		return result, ErrInvalidArgument
	}
	if len(q.Filters) == 0 {
		return result, ErrInvalidArgument
	}
	q = catalogExpandFilterConcepts(q)
	counts, err := a.repo.CountCatalogFilters(ctx, packID, q)
	if err != nil {
		return result, catalogQueryFailure(err)
	}
	result = CatalogFilterCountResult{Generation: counts.Generation, Stale: counts.Stale, Completeness: counts.Completeness, Kind: counts.Kind, Registry: counts.Registry, Combined: counts.Combined, Conditions: []CatalogFilterCondition{}}
	for _, item := range counts.Conditions {
		result.Conditions = append(result.Conditions, CatalogFilterCondition{Value: item.Value, Count: item.Count})
	}
	return result, nil
}
