package service

import (
	"context"
	"errors"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/store"
)

// CatalogResourceSummary contains one page's display data and small relations;
// original bodies and all translations/tag members are separate requests.
type CatalogResourceSummary struct {
	KeyID          string                    `json:"keyId"`
	ID             string                    `json:"id"`
	Kind           string                    `json:"kind"`
	Registry       string                    `json:"registry"`
	DisplayName    string                    `json:"displayName"`
	ResolvedLocale string                    `json:"resolvedLocale"`
	Type           string                    `json:"type"`
	Availability   string                    `json:"availability"`
	SourceID       string                    `json:"sourceId"`
	SourceName     string                    `json:"sourceName"`
	DefinitionID   string                    `json:"definitionId"`
	DefinitionPath string                    `json:"definitionPath"`
	Relations      []CatalogResourceRelation `json:"relations"`
}

// CatalogResourceRelation preserves the parser's slot and certainty evidence.
type CatalogResourceRelation struct {
	Role        string `json:"role"`
	Kind        string `json:"kind"`
	ID          string `json:"id"`
	Slot        int    `json:"slot"`
	Alternative int    `json:"alternative"`
	Count       int    `json:"count"`
	Certainty   string `json:"certainty"`
}

// CatalogResourcePage is one bounded page of a published generation.
type CatalogResourcePage struct {
	Generation     string                   `json:"generation"`
	Stale          bool                     `json:"stale"`
	Completeness   string                   `json:"completeness"`
	Locale         string                   `json:"locale"`
	NextCursor     string                   `json:"nextCursor"`
	PreviousCursor string                   `json:"previousCursor"`
	Total          *int64                   `json:"total,omitempty"`
	Start          *int                     `json:"start,omitempty"`
	SelectionIndex *int                     `json:"selectionIndex,omitempty"`
	Resources      []CatalogResourceSummary `json:"resources"`
}

// CatalogDefinitionView contains exactly one immutable winning definition.
type CatalogDefinitionView struct {
	Generation     string `json:"generation"`
	Stale          bool   `json:"stale"`
	KeyID          string `json:"keyId"`
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Registry       string `json:"registry"`
	DefinitionID   string `json:"definitionId"`
	DefinitionPath string `json:"definitionPath"`
	SourceID       string `json:"sourceId"`
	Revision       string `json:"revision"`
	Origin         string `json:"origin"`
	// RawText preserves an invalid/custom definition without requiring the HTTP
	// serializer to interpret it as valid JSON or discard unrecognized fields.
	RawText string `json:"rawText"`
}

func catalogQueryFailure(err error) error {
	switch {
	case errors.Is(err, store.ErrCatalogCursorConflict):
		return &DomainError{Status: 409, Code: "catalog_cursor_conflict", Message: "目录版本或筛选条件已变化，请重新读取"}
	case errors.Is(err, store.ErrCatalogQueryNotBuilt):
		return &DomainError{Status: 409, Code: "catalog_query_not_built", Message: "目录查询索引尚未准备好，请重建目录"}
	case errors.Is(err, store.ErrCatalogDefinitionNotFound):
		return NotFoundError("catalog_definition_not_found", "这个版本没有可读取的原始定义")
	case errors.Is(err, store.ErrCatalogKeyNotFound):
		// This key is absent from the pinned generation. It must not be reported as
		// a missing pack, and the caller must not retry against the latest catalog.
		return NotFoundError("catalog_key_not_found", "这个目录版本没有发布这个 key")
	case errors.Is(err, store.ErrCatalogQueryTooLarge):
		return &DomainError{Status: 413, Code: "catalog_query_too_large", Message: "这次请求的数据过多，请减小查询范围"}
	case errors.Is(err, store.ErrCatalogDefinitionIntegrity):
		return &DomainError{Status: 500, Code: "catalog_definition_integrity_failed", Message: "这份配方定义无法完整读取，请重建工作台内容后重试"}
	case errors.Is(err, store.ErrCatalogSearchBudget):
		return &DomainError{Status: 422, Code: "catalog_search_budget_exceeded", Message: "搜索范围过大，请使用更具体的条件"}
	case errors.Is(err, store.ErrInvalidArgument), errors.Is(err, resourcefs.ErrPath):
		return ErrInvalidArgument
	default:
		if mapped := catalogReadFailure(err); mapped != nil {
			return mapped
		}
		return err
	}
}

// QueryCatalogResources calls the independent read-only View. It never opens a
// directory, builds the catalog or falls back to downloading a full snapshot.
func (a *API) QueryCatalogResources(ctx context.Context, packID string, q resourcefs.Query) (CatalogResourcePage, error) {
	defer a.beginIndexForeground()()
	var result CatalogResourcePage
	if err := a.ready(); err != nil {
		return result, err
	}
	q.Locale = catalogLocale(q.Locale)
	if !catalogLocalePattern.MatchString(q.Locale) || strings.ContainsRune(q.Text, 0) {
		return result, ErrInvalidArgument
	}
	switch q.Kind {
	case "", "item_model", "recipe", "tag", "advancement", "worldgen", "structure", "loot_table", "lang":
	default:
		return result, ErrInvalidArgument
	}
	if q.RelatedTo != "" {
		if !catalogIDPattern.MatchString(q.RelatedTo) {
			return result, ErrInvalidArgument
		}
		if q.Kind == "" {
			q.Kind = "recipe"
		}
		if q.Registry == "" {
			q.Registry = "recipe"
		}
		if q.RelatedRegistry == "" {
			q.RelatedRegistry = "item"
		}
		if q.Limit == 0 {
			q.Limit = 30
		}
	}
	q = catalogExpandFilterConcepts(q)
	view, err := resourcefs.NewView(packID, store.NewCatalogIndexReader(a.repo))
	if err != nil {
		return result, catalogQueryFailure(err)
	}
	page, err := view.Query(ctx, q)
	if err != nil {
		return result, catalogQueryFailure(err)
	}
	result = CatalogResourcePage{Generation: page.Generation, Stale: page.Stale, Completeness: page.Completeness, Locale: q.Locale, NextCursor: page.NextCursor, PreviousCursor: page.PreviousCursor, Total: page.Total, Start: page.Start, SelectionIndex: page.SelectionIndex, Resources: []CatalogResourceSummary{}}
	for _, res := range page.Resources {
		result.Resources = append(result.Resources, catalogResourceSummary(res))
	}
	return result, nil
}

// GetCatalogDefinition reads one exact winning definition and input version.
func (a *API) GetCatalogDefinition(ctx context.Context, packID, generation, keyID string) (CatalogDefinitionView, error) {
	defer a.beginIndexForeground()()
	var result CatalogDefinitionView
	if err := a.ready(); err != nil {
		return result, err
	}
	view, err := resourcefs.NewView(packID, store.NewCatalogIndexReader(a.repo))
	if err != nil {
		return result, catalogQueryFailure(err)
	}
	def, err := view.ReadDefinition(ctx, generation, keyID)
	if err != nil {
		return result, catalogQueryFailure(err)
	}
	path := def.Resource.DefinitionPath
	if resourcefs.ValidatePath(path) != nil {
		path = ""
	}
	return CatalogDefinitionView{Generation: def.Generation, Stale: def.Stale, KeyID: keyID, ID: def.Resource.ID, Kind: def.Resource.Kind, Registry: def.Resource.Registry, DefinitionID: def.Resource.DefinitionID, DefinitionPath: path, SourceID: def.Resource.SourceID, Revision: def.Resource.File.Revision, Origin: def.Origin, RawText: string(def.Body)}, nil
}
