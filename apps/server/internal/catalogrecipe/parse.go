// Package catalogrecipe supplies the host's MC recipe interpretation. It has no
// filesystem, SQL, task or UI dependency and is not part of generic resourcefs.
package catalogrecipe

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

var ErrBudget = errors.New("recipe interpretation budget exceeded")
var resourceID = regexp.MustCompile(`^[a-z0-9_.-]+:[a-z0-9_./-]+$`)

const MaxReferences = 10000

type Reference struct {
	Role, Kind, ID           string
	Slot, Alternative, Count int
	Raw                      json.RawMessage
}
type Recipe struct {
	Type, Status string
	Diagnostics  []string
	References   []Reference
}

// Parse interprets only known recipe layouts. Other types retain their body as
// opaque evidence; callers may separately index mentions, never guessed edges.
func Parse(body json.RawMessage) (Recipe, error) {
	return parse(body, false)
}

// ParseArchiveRelations includes known archive-only layouts while callers of
// Parse retain their versioned semantic output.
func ParseArchiveRelations(body json.RawMessage) (Recipe, error) {
	return parse(body, true)
}

func parse(body json.RawMessage, archiveLayouts bool) (Recipe, error) {
	result := Recipe{Status: "parsed", Diagnostics: []string{}, References: []Reference{}}
	if len(body) > 16<<20 {
		return result, ErrBudget
	}
	var root map[string]json.RawMessage
	if json.Unmarshal(body, &root) != nil || root == nil {
		result.Status = "invalid"
		result.Diagnostics = append(result.Diagnostics, "配方JSON格式错误")
		return result, nil
	}
	if json.Unmarshal(root["type"], &result.Type) != nil || !resourceID.MatchString(result.Type) {
		result.Status = "invalid"
		result.Diagnostics = append(result.Diagnostics, "配方缺少有效类型")
		return result, nil
	}
	partial := func() {
		result.Status = "partial"
		if len(result.Diagnostics) == 0 {
			result.Diagnostics = append(result.Diagnostics, "部分材料或产物尚未识别")
		}
	}
	add := func(role string, slot int, raw json.RawMessage) error {
		values := []json.RawMessage{raw}
		var alternatives []json.RawMessage
		if json.Unmarshal(raw, &alternatives) == nil {
			values = alternatives
		}
		if len(values) > MaxReferences {
			return ErrBudget
		}
		if len(values) == 0 {
			partial()
		}
		for alternative, value := range values {
			var id string
			count := 1
			kind := "item"
			if json.Unmarshal(value, &id) != nil {
				var object struct {
					Item, ID, Tag string
					Count         *int
				}
				if json.Unmarshal(value, &object) != nil {
					partial()
					continue
				}
				id = object.Item
				if id == "" {
					id = object.ID
				}
				if object.Tag != "" {
					id = "#" + object.Tag
				}
				if object.Count != nil {
					if *object.Count <= 0 {
						partial()
						continue
					}
					count = *object.Count
				}
			}
			if strings.HasPrefix(id, "#") {
				kind = "item_tag"
				id = strings.TrimPrefix(id, "#")
			}
			if !strings.Contains(id, ":") && id != "" {
				id = "minecraft:" + id
			}
			if !resourceID.MatchString(id) {
				partial()
				continue
			}
			if len(result.References) >= MaxReferences {
				return ErrBudget
			}
			result.References = append(result.References, Reference{Role: role, Slot: slot, Alternative: alternative, Kind: kind, ID: id, Count: count, Raw: value})
		}
		return nil
	}
	layout := result.Type
	// AE2 QuartzCuttingRecipe.CODEC encodes Ingredient.CODEC_NONEMPTY's
	// ingredients list and ItemStack.STRICT_CODEC's result stack.
	if archiveLayouts && layout == "ae2:quartz_cutting" {
		layout = "minecraft:crafting_shapeless"
	}
	switch layout {
	case "minecraft:crafting_shaped":
		var key map[string]json.RawMessage
		var pattern []string
		if json.Unmarshal(root["key"], &key) != nil || json.Unmarshal(root["pattern"], &pattern) != nil || len(pattern) > 3 {
			result.Status = "invalid"
			return result, nil
		}
		for row, line := range pattern {
			if utf8.RuneCountInString(line) > 3 {
				result.Status = "invalid"
				result.References = nil
				return result, nil
			}
			for column, symbol := range []rune(line) {
				if symbol != ' ' {
					if err := add("input", row*3+column, key[string(symbol)]); err != nil {
						return Recipe{}, err
					}
				}
			}
		}
	case "minecraft:crafting_shapeless", "ae2:transform":
		var inputs []json.RawMessage
		if json.Unmarshal(root["ingredients"], &inputs) != nil {
			result.Status = "invalid"
			return result, nil
		}
		if len(inputs) > MaxReferences {
			return Recipe{}, ErrBudget
		}
		for slot, input := range inputs {
			if err := add("input", slot, input); err != nil {
				return Recipe{}, err
			}
		}
	case "minecraft:smelting", "minecraft:blasting", "minecraft:smoking", "minecraft:campfire_cooking", "minecraft:stonecutting":
		if err := add("input", 0, root["ingredient"]); err != nil {
			return Recipe{}, err
		}
	case "minecraft:smithing_transform", "minecraft:smithing_trim":
		for slot, key := range []string{"template", "base", "addition"} {
			if err := add("input", slot, root[key]); err != nil {
				return Recipe{}, err
			}
		}
	case "minecraft:crafting_transmute":
		if err := add("input", 0, root["input"]); err != nil {
			return Recipe{}, err
		}
		if err := add("input", 1, root["material"]); err != nil {
			return Recipe{}, err
		}
	default:
		result.Status = "unsupported"
		result.Diagnostics = append(result.Diagnostics, "暂不支持这个配方类型的槽位展示")
		return result, nil
	}
	if raw, ok := root["result"]; ok {
		if err := add("output", 0, raw); err != nil {
			return Recipe{}, err
		}
	}
	for _, key := range []string{"conditions", "forge:conditions", "neoforge:conditions", "fabric:load_conditions"} {
		if _, ok := root[key]; ok {
			result.Status = "partial"
		}
	}
	return result, nil
}
