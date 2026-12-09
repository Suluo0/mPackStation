package service

import (
	"context"
	"mpackstation/internal/store"
)

func (a *API) GetCatalogAnnotations(ctx context.Context, pack, generation, key, view, cursor string, limit int) (store.CatalogAnnotationPage, error) {
	defer a.beginIndexForeground()()
	if err := a.ready(); err != nil {
		return store.CatalogAnnotationPage{}, err
	}
	result, err := a.repo.ReadCatalogAnnotations(ctx, pack, generation, key, view, cursor, limit)
	if err != nil {
		return result, catalogQueryFailure(err)
	}
	return result, nil
}
