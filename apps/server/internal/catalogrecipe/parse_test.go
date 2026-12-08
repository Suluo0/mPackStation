package catalogrecipe

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestShapedSlotsAndAlternativesPreserveSpacesAndUnicode(t *testing.T) {
	r, err := Parse([]byte(`{"type":"minecraft:crafting_shaped","pattern":[" •","• "],"key":{"•":[{"item":"demo:ore"},{"tag":"demo:ores"}]},"result":{"id":"demo:ingot","count":3}}`))
	if err != nil || r.Status != "parsed" || len(r.References) != 5 {
		t.Fatal(r, err)
	}
	for i, want := range []int{1, 1, 3, 3, 0} {
		if r.References[i].Slot != want {
			t.Fatal(r.References)
		}
	}
	if r.References[1].Kind != "item_tag" || r.References[1].Alternative != 1 || r.References[4].Count != 3 {
		t.Fatal(r)
	}
}
func TestUnsupportedRecipeDoesNotGuessEdgesAndConditionalRemainsPartial(t *testing.T) {
	r, err := Parse([]byte(`{"type":"unknown:machine","ingredients":["demo:ore"],"result":"demo:ingot"}`))
	if err != nil || r.Status != "unsupported" || len(r.References) != 0 {
		t.Fatal(r, err)
	}
	r, err = Parse([]byte(`{"type":"minecraft:smelting","ingredient":"demo:ore","result":"demo:ingot","conditions":[]}`))
	if err != nil || r.Status != "partial" || len(r.References) != 2 {
		t.Fatal(r, err)
	}
}
func TestReferenceBudgetRejectsTheWholeInterpretation(t *testing.T) {
	body := fmt.Sprintf(`{"type":"minecraft:crafting_shapeless","ingredients":[%s],"result":"demo:ingot"}`, strings.TrimSuffix(strings.Repeat(`"demo:ore",`, MaxReferences+1), ","))
	if _, err := Parse([]byte(body)); !errors.Is(err, ErrBudget) {
		t.Fatal(err)
	}
}

func TestMalformedTermDoesNotBecomeAConfirmedQuantity(t *testing.T) {
	r, err := Parse([]byte(`{"type":"minecraft:crafting_shapeless","ingredients":[{"item":"demo:ore","count":0},{"custom":"demo:ore"}],"result":"demo:ingot"}`))
	if err != nil || r.Status != "partial" || len(r.References) != 1 || r.References[0].Role != "output" {
		t.Fatal(r, err)
	}
	r, err = Parse([]byte(`{"type":"minecraft:smelting","ingredient":"demo:ore","result":"demo:ingot","neoforge:conditions":[{}]}`))
	if err != nil || r.Status != "partial" {
		t.Fatal(r, err)
	}
}
