package service

import (
	"errors"
	"testing"

	"mpackstation/internal/store"
)

func TestCatalogQueryExecutionBudgetMapsToActionableError(t *testing.T) {
	var domain *DomainError
	if err := catalogQueryFailure(store.ErrCatalogSearchBudget); !errors.As(err, &domain) || domain.Status != 422 || domain.Code != "catalog_search_budget_exceeded" || domain.Message == "" {
		t.Fatal(err)
	}
}
