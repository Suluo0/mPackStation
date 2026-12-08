package catalogtext

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestSortKeysMatchProductionOrdering(t *testing.T) {
	body, err := os.ReadFile("../store/testdata/frontend-sort.json")
	if err != nil {
		t.Fatal(err)
	}
	var oracle struct {
		Items []struct{ ID, DisplayName string }
		Cases []struct {
			Sort, Dir string
			IDs       []string
		}
	}
	if err = json.Unmarshal(body, &oracle); err != nil {
		t.Fatal(err)
	}
	sorter := NewSorter()
	for _, test := range oracle.Cases {
		items := append([]struct{ ID, DisplayName string }(nil), oracle.Items...)
		key := func(i int) string {
			switch test.Sort {
			case "name":
				return sorter.NameKey(items[i].DisplayName)
			case "id":
				return sorter.IDKey(items[i].ID)
			case "type":
				prefix := "1"
				if strings.HasSuffix(items[i].ID, "_spawn_egg") {
					prefix = "0"
				}
				return prefix + sorter.IDKey(items[i].ID)
			default:
				return items[i].ID
			}
		}
		sort.SliceStable(items, func(i, j int) bool { return key(i) < key(j) })
		ids := make([]string, len(items))
		for i, item := range items {
			ids[i] = item.ID
		}
		if test.Dir == "desc" {
			for i, j := 0, len(ids)-1; i < j; i, j = i+1, j-1 {
				ids[i], ids[j] = ids[j], ids[i]
			}
		}
		if !reflect.DeepEqual(ids, test.IDs) {
			t.Fatal(test.Sort, test.Dir, ids, test.IDs)
		}
	}
}
