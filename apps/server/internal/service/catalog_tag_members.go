package service

import (
	"context"
	"strings"

	"mpackstation/internal/store"
)

const catalogTagMemberMaxLimit = 200

// CatalogTagMemberEvidenceView names the definition that put one member into one
// tag in one generation. An empty evidence list on a member means that generation
// recorded the membership without a definition behind it, which is a published
// fact rather than a value this endpoint failed to load.
type CatalogTagMemberEvidenceView struct {
	DefinitionID   string `json:"definitionId"`
	DefinitionPath string `json:"definitionPath"`
	SourceID       string `json:"sourceId"`
	SourceName     string `json:"sourceName"`
	EntryOrdinal   int    `json:"entryOrdinal"`
	NestedPath     string `json:"nestedPath"`
}

// CatalogTagMemberView carries the same display fields the page and the detail
// read emit, minus relations: relation evidence is a separate request against the
// member's own key, so this response never shows an empty list that would read as
// "this member has no relations".
type CatalogTagMemberView struct {
	KeyID             string                         `json:"keyId"`
	ID                string                         `json:"id"`
	Kind              string                         `json:"kind"`
	Registry          string                         `json:"registry"`
	DisplayName       string                         `json:"displayName"`
	ResolvedLocale    string                         `json:"resolvedLocale"`
	Type              string                         `json:"type"`
	Availability      string                         `json:"availability"`
	SourceID          string                         `json:"sourceId"`
	SourceName        string                         `json:"sourceName"`
	DefinitionID      string                         `json:"definitionId"`
	DefinitionPath    string                         `json:"definitionPath"`
	Certainty         string                         `json:"certainty"`
	Icon              CatalogIconStatus              `json:"icon"`
	Evidence          []CatalogTagMemberEvidenceView `json:"evidence"`
	EvidenceTruncated bool                           `json:"evidenceTruncated"`
}

// CatalogTagMemberPage is one bounded page of a tag's members at a pinned
// generation. Total only appears when the caller asked for it.
type CatalogTagMemberPage struct {
	Generation   string                 `json:"generation"`
	Stale        bool                   `json:"stale"`
	Completeness string                 `json:"completeness"`
	Locale       string                 `json:"locale"`
	TagKeyID     string                 `json:"tagKeyId"`
	TagID        string                 `json:"tagId"`
	Kind         string                 `json:"kind"`
	Registry     string                 `json:"registry"`
	Limit        int                    `json:"limit"`
	NextCursor   string                 `json:"nextCursor"`
	Total        *int64                 `json:"total,omitempty"`
	Members      []CatalogTagMemberView `json:"members"`
}

// catalogTagMemberIcon shares the icon semantics of /catalog/names: an absent
// catalog_icons row is 'none', a recorded failure carries its own reason, and any
// status a future publisher records is forwarded instead of being relabelled.
func catalogTagMemberIcon(m store.CatalogTagMember) CatalogIconStatus {
	if m.IconStatus == "" {
		return CatalogIconStatus{Status: "none"}
	}
	return CatalogIconStatus{Status: m.IconStatus, Mime: m.IconMime, Width: m.IconWidth, Height: m.IconHeight, RendererVersion: m.IconRenderer, InputSHA256: m.IconSHA256, Reason: m.IconReason}
}

// catalogTagMemberView builds one member row from the page's own summary mapping,
// so a member's display fields are the same values the browse page and the detail
// read emit for the same key in the same generation.
func catalogTagMemberView(m store.CatalogTagMember) CatalogTagMemberView {
	summary := catalogResourceSummary(m.Resource)
	evidence := make([]CatalogTagMemberEvidenceView, len(m.Evidence))
	for i, ev := range m.Evidence {
		evidence[i] = CatalogTagMemberEvidenceView{DefinitionID: ev.DefinitionID, DefinitionPath: ev.DefinitionPath, SourceID: ev.SourceID, SourceName: ev.SourceName, EntryOrdinal: ev.EntryOrdinal, NestedPath: ev.NestedPath}
	}
	return CatalogTagMemberView{KeyID: summary.KeyID, ID: summary.ID, Kind: summary.Kind, Registry: summary.Registry, DisplayName: summary.DisplayName,
		ResolvedLocale: summary.ResolvedLocale, Type: summary.Type, Availability: summary.Availability, SourceID: summary.SourceID, SourceName: summary.SourceName,
		DefinitionID: summary.DefinitionID, DefinitionPath: summary.DefinitionPath, Certainty: m.Certainty, Icon: catalogTagMemberIcon(m),
		Evidence: evidence, EvidenceTruncated: m.EvidenceTruncated}
}

// ListCatalogTagMembers pages one tag's members inside one pinned generation.
// The tag is addressed by key ID, never by resource ID, so a caller cannot get a
// same-named tag from another registry or a newer generation by accident.
func (a *API) ListCatalogTagMembers(ctx context.Context, packID, generation, tagKeyID, locale, cursor string, limit int, wantTotal bool) (CatalogTagMemberPage, error) {
	defer a.beginIndexForeground()()
	var result CatalogTagMemberPage
	if err := a.ready(); err != nil {
		return result, err
	}
	if tagKeyID == "" || len(tagKeyID) > 256 || strings.ContainsRune(tagKeyID, 0) {
		return result, ErrInvalidArgument
	}
	if limit < 0 || limit > catalogTagMemberMaxLimit {
		return result, ErrInvalidArgument
	}
	if len(cursor) > 65536 || strings.ContainsRune(cursor, 0) {
		return result, ErrInvalidArgument
	}
	locale, err := catalogDetailLocale(locale)
	if err != nil {
		return result, err
	}
	if err := catalogDetailGeneration(generation); err != nil {
		return result, err
	}
	page, err := a.repo.ReadCatalogTagMembers(ctx, packID, generation, tagKeyID, locale, cursor, limit, wantTotal)
	if err != nil {
		return result, catalogQueryFailure(err)
	}
	result = CatalogTagMemberPage{Generation: page.Generation, Stale: page.Stale, Completeness: page.Completeness, Locale: locale,
		TagKeyID: page.TagKeyID, TagID: page.TagID, Kind: page.Kind, Registry: page.Registry, Limit: page.Limit, NextCursor: page.NextCursor,
		Members: []CatalogTagMemberView{}}
	if page.HasTotal {
		total := page.Total
		result.Total = &total
	}
	for _, member := range page.Members {
		result.Members = append(result.Members, catalogTagMemberView(member))
	}
	return result, nil
}
