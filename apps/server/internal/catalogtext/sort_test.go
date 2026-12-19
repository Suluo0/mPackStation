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

func TestResourceIDMatchesFullCollation(t *testing.T) {
	s := NewSorter()
	check := func(id string) {
		t.Helper()
		if actual, want := s.ResourceNameKey(id), string(s.NameKeyBytes(id)); actual != want {
			t.Fatalf("name %q got %x want %x", id, actual, want)
		}
		if actual, want := s.ResourceIDKey(id), string(s.IDKeyBytes(id)); actual != want {
			t.Fatalf("id %q got %x want %x", id, actual, want)
		}
	}
	for _, a := range resourceAlphabet {
		if asciiWeights[a] == nil || asciiNameWeights[a] == nil {
			t.Fatalf("no ASCII weight for %q: %x", a, s.IDKeyBytes(string(a)))
		}
		for _, b := range resourceAlphabet {
			check(string([]rune{a, b}))
		}
	}
	for _, id := range []string{"demo:iron_ore", "Vanilla:钟", resourceAlphabet, "a:b/12.3"} {
		check(id)
	}
}
