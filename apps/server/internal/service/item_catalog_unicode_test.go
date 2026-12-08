package service

import (
	"encoding/json"
	"testing"
)

func TestRecipeUnicodeSymbolsUseCharacterSlots(t *testing.T) {
	// Actual Twilight Forest pattern which previously collided at slots 4/6.
	payload := json.RawMessage(`{"type":"minecraft:crafting_shaped","key":{"#":{"item":"twilightforest:encased_towerwood"},"^":{"item":"twilightforest:fire_jet"},"u":{"item":"minecraft:lava_bucket"},"∴":{"tag":"c:dusts/redstone"}},"pattern":["#∴#","∴^∴","uuu"],"result":{"count":1,"id":"twilightforest:encased_fire_jet"}}`)
	b := newCatalogBuilder()
	b.addRecipe("twilightforest:encased_fire_jet", catalogResource{source: "test", path: "data/twilightforest/recipe/encased_fire_jet.json", payload: payload})
	recipe := b.recipes["twilightforest:encased_fire_jet"]
	if recipe == nil || len(recipe.Refs) != 10 {
		t.Fatalf("refs: %#v", recipe)
	}
	seen := map[int]bool{}
	for _, ref := range recipe.Refs {
		if ref.Role != "input" {
			continue
		}
		if seen[ref.Slot] || ref.Slot < 0 || ref.Slot > 8 {
			t.Fatalf("invalid/duplicate slot: %#v", ref)
		}
		seen[ref.Slot] = true
		if ref.ID == "twilightforest:fire_jet" && ref.Slot != 4 {
			t.Fatalf("center moved: %#v", ref)
		}
	}
	if len(seen) != 9 {
		t.Fatal("lost recipe cells", seen)
	}
}
