package service

import "context"

// CompactCatalog uses a shared string table and fixed rows for the workbench.
// It preserves every field of the existing workbench projection, including raw
// recipe definitions. Version 1 is a transport format, not a new domain model.
type CompactCatalog struct {
	Version          int      `json:"version"`
	Generation       string   `json:"generation,omitempty"`
	ItemKeyIDs       []string `json:"itemKeyIds,omitempty"`
	Revision         int64    `json:"revision"`
	BuiltAt          int64    `json:"builtAt"`
	Locale           string   `json:"locale"`
	AvailableLocales []string `json:"availableLocales"`
	Warnings         []string `json:"warnings"`
	Strings          []string `json:"strings"`
	Items            [][9]any `json:"items"`
	Tags             [][7]any `json:"tags"`
	Recipes          [][6]any `json:"recipes"`
}

// GetCompactWorkbenchCatalog returns the lossless compact workbench transport.
func (a *API) GetCompactWorkbenchCatalog(ctx context.Context, packID, locale string) (CompactCatalog, error) {
	catalog, err := a.GetWorkbenchCatalog(ctx, packID, locale)
	if err != nil {
		return CompactCatalog{}, err
	}
	return compactCatalog(catalog), nil
}

func compactCatalog(c ItemCatalog) CompactCatalog {
	w := CompactCatalog{Version: 1, Generation: c.Generation, Revision: c.Revision, BuiltAt: c.BuiltAt, Locale: c.Locale,
		AvailableLocales: c.AvailableLocales, Warnings: c.Warnings, Strings: []string{},
		Items: make([][9]any, 0, len(c.Items)), Tags: make([][7]any, 0, len(c.Tags)), Recipes: make([][6]any, 0, len(c.Recipes))}
	ids := map[string]int{}
	intern := func(s string) int {
		if id, ok := ids[s]; ok {
			return id
		}
		id := len(w.Strings)
		ids[s] = id
		w.Strings = append(w.Strings, s)
		return id
	}
	indices := func(values []string) []int {
		out := make([]int, 0, len(values))
		for _, value := range values {
			out = append(out, intern(value))
		}
		return out
	}
	for _, item := range c.Items {
		if item.KeyID == "" {
			w.ItemKeyIDs = nil
		} else if w.ItemKeyIDs != nil || len(w.Items) == 0 {
			w.ItemKeyIDs = append(w.ItemKeyIDs, item.KeyID)
		}
		names := make([][4]int, 0, len(item.Names))
		for _, n := range item.Names {
			names = append(names, [4]int{intern(n.Locale), intern(n.Name), intern(n.Key), intern(n.Source)})
		}
		w.Items = append(w.Items, [9]any{intern(item.ID), intern(item.DisplayName), intern(item.ResolvedLocale), intern(item.Evidence), intern(item.ModelPath), intern(item.IconStatus), intern(item.IconReason), names, indices(item.Tags)})
	}
	if len(w.ItemKeyIDs) != len(w.Items) {
		w.ItemKeyIDs = nil
	}
	for _, tag := range c.Tags {
		w.Tags = append(w.Tags, [7]any{intern(tag.ID), intern(tag.DisplayName), intern(tag.ResolvedLocale), intern(tag.Status), intern(tag.LabelSource), tag.Diagnostics, indices(tag.Members)})
	}
	for _, recipe := range c.Recipes {
		refs := make([][6]int, 0, len(recipe.Refs))
		for _, ref := range recipe.Refs {
			role, kind := 0, 0
			if ref.Role == "output" {
				role = 1
			}
			if ref.Kind == "item_tag" {
				kind = 1
			}
			refs = append(refs, [6]int{role, kind, intern(ref.ID), ref.Slot, ref.Alternative, ref.Count})
		}
		w.Recipes = append(w.Recipes, [6]any{intern(recipe.ID), intern(recipe.Type), intern(recipe.Status), recipe.Payload, recipe.Diagnostics, refs})
	}
	return w
}
