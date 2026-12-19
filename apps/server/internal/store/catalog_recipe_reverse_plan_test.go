package store

import (
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func TestRecipeReversePlanStartsWithExactItemAndMatchingMembership(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	for _, base := range []string{"", "prior-generation"} {
		for _, role := range []string{"input", "output", "mention", "all"} {
			q := resourcefs.Query{Kind: "recipe", Registry: "recipe", RelatedRegistry: "item", RelatedTo: "minecraft:bamboo_door", Role: role, Locale: "zh_cn", Limit: 20, Sort: "def"}
			for _, count := range []bool{false, true} {
				statement, args := catalogQueryPlanForGeneration("journal-pack", queryGeneration{id: "fixture-generation", termBase: base}, q, queryCursor{}, nil, count)
				rows, err := f.db.Query("EXPLAIN QUERY PLAN "+statement, args...)
				if err != nil {
					t.Fatal(err)
				}
				var lines []string
				for rows.Next() {
					var a, b, c int
					var detail string
					if err = rows.Scan(&a, &b, &c, &detail); err != nil {
						rows.Close()
						t.Fatal(err)
					}
					lines = append(lines, detail)
				}
				err = rows.Err()
				rows.Close()
				if err != nil {
					t.Fatal(err)
				}
				plan := strings.Join(lines, "\n")
				for _, lookup := range []string{
					"catalog_query_recipe_reverse (pack_id=? AND generation_id=? AND ref_kind=? AND target_id=?)",
					"catalog_query_tag_reverse (pack_id=? AND generation_id=? AND member_key_id=?)",
					"(pack_id=? AND kind=? AND registry=? AND resource_key=?)",
				} {
					if !strings.Contains(plan, lookup) {
						t.Fatal(role, count, "reverse query lost point lookup", lookup, plan)
					}
				}
			}
		}
	}
}
