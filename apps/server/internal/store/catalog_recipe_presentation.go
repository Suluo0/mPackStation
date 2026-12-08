package store

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"
)

// CatalogRecipePresentation preserves only the display fields needed by a card.
// The original definition remains separately addressable; these facts belong to
// the exact published recipe, including compatibility recipes without a winner.
type CatalogRecipePresentation struct {
	ParseStatus string   `json:"parseStatus"`
	Diagnostics []string `json:"diagnostics"`
	Pattern     []string `json:"pattern"`
	CookingTime *float64 `json:"cookingTime"`
	Experience  *float64 `json:"experience"`
}

var recipeMentionID = regexp.MustCompile(`^[a-z0-9_.-]+:[a-z0-9_./-]+$`)

// Mentions are searchable evidence, never inferred ingredient/output edges.
// Walk decoded JSON values at publication time, not a substring of raw JSON on
// each user keypress. A tag mention keeps its own target kind.
func recipeMentions(recipe CatalogRecipe) []CatalogRecipeRef {
	if recipe.Status == "parsed" || len(recipe.Payload) == 0 {
		return nil
	}
	var root any
	if json.Unmarshal(recipe.Payload, &root) != nil {
		return nil
	}
	queue := []any{root}
	found := map[string]CatalogRecipeRef{}
	for len(queue) > 0 {
		value := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		switch v := value.(type) {
		case string:
			id, kind := v, "item"
			if strings.HasPrefix(id, "#") {
				id, kind = id[1:], "item_tag"
			}
			if recipeMentionID.MatchString(id) {
				found[kind+"\x00"+id] = CatalogRecipeRef{Role: "mention", Kind: kind, ID: id}
			}
		case []any:
			queue = append(queue, v...)
		case map[string]any:
			for _, child := range v {
				queue = append(queue, child)
			}
		}
	}
	keys := make([]string, 0, len(found))
	for key := range found {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]CatalogRecipeRef, 0, len(keys))
	for _, key := range keys {
		out = append(out, found[key])
	}
	return out
}

func recipePresentation(recipe CatalogRecipe) (CatalogRecipePresentation, error) {
	result := CatalogRecipePresentation{ParseStatus: recipe.Status, Diagnostics: recipe.Diagnostics, Pattern: []string{}}
	if result.Diagnostics == nil {
		result.Diagnostics = []string{}
	}
	var payload struct {
		Pattern        []string `json:"pattern"`
		CookingTime    *float64 `json:"cookingtime"`
		AltCookingTime *float64 `json:"cookingTime"`
		Experience     *float64 `json:"experience"`
	}
	if len(recipe.Payload) > 0 {
		// Unsupported recipes need not conform to the known display shape.
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(recipe.Payload, &fields); err != nil {
			return result, nil
		}
		// Keep malformed/foreign field shapes out of the display facts, matching the
		// existing view's type checks without interpreting any input/output edges.
		_ = json.Unmarshal(fields["pattern"], &payload.Pattern)
		_ = json.Unmarshal(fields["cookingtime"], &payload.CookingTime)
		_ = json.Unmarshal(fields["cookingTime"], &payload.AltCookingTime)
		_ = json.Unmarshal(fields["experience"], &payload.Experience)
	}
	if len(payload.Pattern) > 0 && len(payload.Pattern) <= 3 {
		valid := true
		for _, line := range payload.Pattern {
			if len(utf16.Encode([]rune(line))) > 3 {
				valid = false
			}
		}
		if valid {
			result.Pattern = payload.Pattern
		}
	}
	result.CookingTime = payload.CookingTime
	if result.CookingTime == nil {
		result.CookingTime = payload.AltCookingTime
	}
	result.Experience = payload.Experience
	return result, nil
}
