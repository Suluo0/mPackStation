package service

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"mpackstation/internal/catalogrecipe"
)

func validNativeRecipeOverride(body []byte) bool {
	parsed, err := catalogrecipe.Parse(json.RawMessage(body))
	if err != nil || parsed.Status != "parsed" {
		return false
	}
	var recipe struct {
		Type        string                     `json:"type"`
		Result      json.RawMessage            `json:"result"`
		Ingredients []json.RawMessage          `json:"ingredients"`
		Key         map[string]json.RawMessage `json:"key"`
		Pattern     []string                   `json:"pattern"`
	}
	var result struct {
		ID    string `json:"id"`
		Count *int   `json:"count"`
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil || json.Unmarshal(body, &recipe) != nil ||
		json.Unmarshal(recipe.Result, &result) != nil || !catalogIDPattern.MatchString(result.ID) {
		return false
	}
	if result.Count != nil && (*result.Count < 1 || *result.Count > 99) {
		return false
	}
	for _, condition := range []string{"conditions", "neoforge:conditions", "forge:conditions", "fabric:load_conditions"} {
		if _, ok := fields[condition]; ok {
			return false
		}
	}
	switch recipe.Type {
	case "minecraft:crafting_shapeless":
		if len(recipe.Ingredients) < 1 || len(recipe.Ingredients) > 9 {
			return false
		}
		for _, ingredient := range recipe.Ingredients {
			if !validNativeIngredient(ingredient) {
				return false
			}
		}
		return true
	case "minecraft:crafting_shaped":
		if len(recipe.Pattern) < 1 || len(recipe.Pattern) > 3 {
			return false
		}
		width := utf8.RuneCountInString(recipe.Pattern[0])
		used := make(map[string]bool, len(recipe.Key))
		for _, row := range recipe.Pattern {
			if width < 1 || width > 3 || utf8.RuneCountInString(row) != width {
				return false
			}
			for _, symbol := range row {
				if symbol != ' ' {
					used[string(symbol)] = true
				}
			}
		}
		if len(used) == 0 || len(used) != len(recipe.Key) {
			return false
		}
		for symbol := range used {
			if !validNativeIngredient(recipe.Key[symbol]) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func validNativeIngredient(raw json.RawMessage) bool {
	var alternatives []json.RawMessage
	if len(raw) > 0 && raw[0] == '[' {
		if json.Unmarshal(raw, &alternatives) != nil || len(alternatives) == 0 {
			return false
		}
	} else {
		alternatives = []json.RawMessage{raw}
	}
	for _, alternative := range alternatives {
		var fields map[string]string
		if json.Unmarshal(alternative, &fields) != nil || len(fields) != 1 {
			return false
		}
		id := fields["item"]
		if id == "" {
			id = fields["tag"]
		}
		if !strings.Contains(id, ":") {
			id = "minecraft:" + id
		}
		if !catalogIDPattern.MatchString(id) {
			return false
		}
	}
	return true
}
