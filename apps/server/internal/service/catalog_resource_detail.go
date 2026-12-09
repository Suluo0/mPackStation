package service

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/store"
)

// CatalogResourceDetailView is one published key's summary at a pinned
// generation. It embeds the page's own summary type, so a detail response cannot
// rename or reinterpret a field the list already showed.
type CatalogResourceDetailView struct {
	CatalogResourceSummary
	Generation      string                           `json:"generation"`
	Stale           bool                             `json:"stale"`
	Completeness    string                           `json:"completeness"`
	Locale          string                           `json:"locale"`
	Recipe          *store.CatalogRecipePresentation `json:"recipe"`
	DefinitionState *store.CatalogDefinitionState    `json:"definitionState"`
}

// CatalogIconStatus reports what the generation actually recorded about an
// inventory icon. It never carries image bytes.
type CatalogIconStatus struct {
	Status          string `json:"status"`
	Mime            string `json:"mime"`
	Width           int    `json:"width"`
	Height          int    `json:"height"`
	RendererVersion string `json:"rendererVersion"`
	InputSHA256     string `json:"inputSha256"`
	Reason          string `json:"reason"`
}

// CatalogNameResolution is one requested resource ID of one generation.
type CatalogNameResolution struct {
	ID             string            `json:"id"`
	KeyID          string            `json:"keyId"`
	DisplayName    string            `json:"displayName"`
	ResolvedLocale string            `json:"resolvedLocale"`
	Icon           CatalogIconStatus `json:"icon"`
}

// CatalogNamesResponse resolves a bounded ID list inside a single generation.
// Resolved keeps the caller's request order; Missing lists the IDs that
// generation does not publish for this kind and registry.
type CatalogNamesResponse struct {
	Generation   string                  `json:"generation"`
	Stale        bool                    `json:"stale"`
	Completeness string                  `json:"completeness"`
	Locale       string                  `json:"locale"`
	Kind         string                  `json:"kind"`
	Registry     string                  `json:"registry"`
	Resolved     []CatalogNameResolution `json:"resolved"`
	Missing      []string                `json:"missing"`
}

// ParseCatalogNames splits the ids parameter into resource IDs. Every segment has
// to be a complete MC ID: an empty or malformed segment is a bad request instead
// of something to skip, because silently dropping an ID would make a preview show
// a gap that the caller never asked for.
func ParseCatalogNames(raw string) ([]string, error) {
	if raw == "" || len(raw) > 65536 || !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return nil, ErrInvalidArgument
	}
	parts := strings.Split(raw, ",")
	if len(parts) > 200 {
		return nil, ErrInvalidArgument
	}
	ids := make([]string, 0, len(parts))
	for _, part := range parts {
		if !catalogIDPattern.MatchString(part) {
			return nil, ErrInvalidArgument
		}
		ids = append(ids, part)
	}
	return ids, nil
}

// catalogIconStatus turns the store's raw row into the documented status. An absent
// catalog_icons row is 'none': the publisher records a row only for an icon attempt it
// really made, so 'none' never claims a failure. A status this service does not know is
// forwarded verbatim rather than relabelled as missing.
func catalogIconStatus(item store.CatalogNameItem) CatalogIconStatus {
	if item.IconStatus == "" {
		return CatalogIconStatus{Status: "none"}
	}
	return CatalogIconStatus{Status: item.IconStatus, Mime: item.IconMime, Width: item.IconWidth, Height: item.IconHeight, RendererVersion: item.IconRenderer, InputSHA256: item.IconSHA256, Reason: item.IconReason}
}

func catalogDetailLocale(locale string) (string, error) {
	locale = catalogLocale(locale)
	if !catalogLocalePattern.MatchString(locale) {
		return "", ErrInvalidArgument
	}
	return locale, nil
}

// catalogDetailGeneration bounds the optional version selector the same way the
// page query does, before any SQL sees it.
func catalogDetailGeneration(generation string) error {
	if len(generation) > 256 || strings.ContainsRune(generation, 0) {
		return ErrInvalidArgument
	}
	return nil
}

// GetCatalogResourceDetail reads one key's summary and relation evidence from the
// requested generation. A key that generation never published is a 404: reading
// the newest catalog instead would splice an old page onto a new detail.
func (a *API) GetCatalogResourceDetail(ctx context.Context, packID, generation, keyID, locale string) (CatalogResourceDetailView, error) {
	defer a.beginIndexForeground()()
	var result CatalogResourceDetailView
	if err := a.ready(); err != nil {
		return result, err
	}
	if keyID == "" || len(keyID) > 256 || strings.ContainsRune(keyID, 0) {
		return result, ErrInvalidArgument
	}
	locale, err := catalogDetailLocale(locale)
	if err != nil {
		return result, err
	}
	if err := catalogDetailGeneration(generation); err != nil {
		return result, err
	}
	detail, err := a.repo.ReadCatalogResourceDetail(ctx, packID, generation, keyID, locale)
	if err != nil {
		return result, catalogQueryFailure(err)
	}
	result = CatalogResourceDetailView{Generation: detail.Generation, Stale: detail.Stale, Completeness: detail.Completeness, Locale: locale, CatalogResourceSummary: catalogResourceSummary(detail.Resource)}
	result.Recipe, result.DefinitionState = detail.Recipe, detail.DefinitionState
	return result, nil
}

// ResolveCatalogNames turns relation target IDs into display names and icon
// status for one generation. It reads published rows only, so it neither opens a
// directory nor falls back to the mutable compatibility snapshot.
func (a *API) ResolveCatalogNames(ctx context.Context, packID string, ids []string, kind, registry, locale, generation string) (CatalogNamesResponse, error) {
	defer a.beginIndexForeground()()
	var result CatalogNamesResponse
	if err := a.ready(); err != nil {
		return result, err
	}
	if len(ids) < 1 || len(ids) > 200 {
		return result, ErrInvalidArgument
	}
	for _, id := range ids {
		if !catalogIDPattern.MatchString(id) {
			return result, ErrInvalidArgument
		}
	}
	kind, registry, err := catalogMetadataScope(kind, registry, "item_model", "item")
	if err != nil {
		return result, err
	}
	if locale, err = catalogDetailLocale(locale); err != nil {
		return result, err
	}
	if err := catalogDetailGeneration(generation); err != nil {
		return result, err
	}
	batch, err := a.repo.ResolveCatalogNames(ctx, packID, ids, kind, registry, locale, generation)
	if err != nil {
		return result, catalogQueryFailure(err)
	}
	result = CatalogNamesResponse{Generation: batch.Generation, Stale: batch.Stale, Completeness: batch.Completeness, Locale: locale, Kind: kind, Registry: registry, Resolved: []CatalogNameResolution{}, Missing: batch.Missing}
	for _, item := range batch.Items {
		// A published resource always has a display value: the shared projection
		// falls back to the ID, so an empty name here would be a bug, not a state.
		result.Resolved = append(result.Resolved, CatalogNameResolution{ID: item.ID, KeyID: item.KeyID, DisplayName: item.Name, ResolvedLocale: item.NameLocale, Icon: catalogIconStatus(item)})
	}
	return result, nil
}

// catalogResourceSummary maps one published projection row into the page DTO.
// validatePath keeps historical absolute import paths out of the API while the
// generation-pinned definition path stays visible.
func catalogResourceSummary(res resourcefs.Resource) CatalogResourceSummary {
	path := res.DefinitionPath
	if resourcefs.ValidatePath(path) != nil {
		path = ""
	}
	item := CatalogResourceSummary{KeyID: res.KeyID, ID: res.ID, Kind: res.Kind, Registry: res.Registry, DisplayName: res.Name, ResolvedLocale: res.NameLocale, Type: res.Type, Availability: res.Availability, SourceID: res.SourceID, SourceName: res.SourceName, DefinitionID: res.DefinitionID, DefinitionPath: path, Relations: []CatalogResourceRelation{}}
	for _, ref := range res.Relations {
		item.Relations = append(item.Relations, CatalogResourceRelation{Role: ref.Role, Kind: ref.Kind, ID: ref.Target, Slot: ref.Slot, Alternative: ref.Alternative, Count: ref.Count, Certainty: ref.Certainty})
	}
	return item
}
