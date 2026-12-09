package service

import (
	"context"
	"slices"
)

// ModSearchSource locates an installed member for direct archive search.
type ModSearchSource struct {
	ID           string   `json:"id"`
	PackID       string   `json:"packId"`
	NamespaceIDs []string `json:"namespaceIds"`
	DisplayName  string   `json:"displayName"`
	NameZh       string   `json:"nameZh"`
	FileName     string   `json:"fileName"`
	Status       string   `json:"status"`
	Origin       string   `json:"origin"`
}

// ListModSearchSources supports the search picker using local metadata only.
func (a *API) ListModSearchSources(ctx context.Context, packID string) ([]ModSearchSource, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	defer a.beginIndexForeground()()
	if _, err := a.repo.GetPack(ctx, packID); err != nil {
		return nil, err
	}
	rows, err := a.repo.ListModSearchSources(ctx, packID)
	if err != nil {
		return nil, err
	}
	items := make([]ModSearchSource, 0, len(rows))
	for _, row := range rows {
		nameZh := zhNameForSlug(row.ProjectSlug)
		if row.ModID == "minecraft" {
			nameZh = "我的世界"
		}
		ids := make([]string, 0, 1+len(row.DeclaredModIDs))
		for _, id := range append([]string{row.ModID}, row.DeclaredModIDs...) {
			if normalized := normalizeDeclaredModID(id); normalized != "" && !slices.Contains(ids, normalized) {
				ids = append(ids, normalized)
			}
		}
		items = append(items, ModSearchSource{
			ID: row.ID, PackID: row.PackID, NamespaceIDs: ids, DisplayName: row.DisplayName,
			NameZh: nameZh, FileName: row.FileName, Status: row.Status, Origin: row.Origin,
		})
	}
	return items, nil
}
