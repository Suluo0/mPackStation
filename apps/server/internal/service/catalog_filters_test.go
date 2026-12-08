package service

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func TestCatalogFilterWireAndConceptsMatchProductionFrontend(t *testing.T) {
	body, err := os.ReadFile("../store/testdata/frontend-filters.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Wire  struct{ Q, F, Fmode, NS string }
			Query resourcefs.Query
		}
	}
	if err = json.Unmarshal(body, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) < 1000 {
		t.Fatal("incomplete wire oracle")
	}
	for _, test := range fixture.Cases {
		filters, err := ParseCatalogFilters(test.Wire.F)
		if err != nil {
			t.Fatal(test.Wire, err)
		}
		query := catalogExpandFilterConcepts(resourcefs.Query{Text: test.Wire.Q, Namespace: test.Wire.NS, FilterMode: test.Wire.Fmode, Filters: filters})
		if len(query.Filters) != len(test.Query.Filters) || !slices.Equal(query.Aliases, test.Query.Aliases) {
			t.Fatal(test.Wire, query, test.Query)
		}
		for i, filter := range query.Filters {
			want := test.Query.Filters[i]
			if filter.Field != want.Field || filter.Text != want.Text || !slices.Equal(filter.Aliases, want.Aliases) {
				t.Fatal(test.Wire, filter, want)
			}
		}
	}
}

func TestCatalogFilterInputBudgetAndNoCallerMutation(t *testing.T) {
	for _, raw := range []string{strings.Repeat("x", 4097), string([]byte{0xff}), "tag\x00:1", strings.Repeat("#tools:1,", 17)} {
		if _, err := ParseCatalogFilters(raw); !errors.Is(err, ErrInvalidArgument) {
			t.Fatal(raw, err)
		}
	}
	original := resourcefs.Query{Text: "#tools", Filters: []resourcefs.Filter{{Field: "tag", Text: "doors", Aliases: []string{"untrusted:value"}}}}
	expanded := catalogExpandFilterConcepts(original)
	if len(expanded.Aliases) != 5 || len(expanded.Filters[0].Aliases) != 0 || original.Filters[0].Aliases[0] != "untrusted:value" {
		t.Fatal("concept normalization changed caller", original, expanded)
	}
}
