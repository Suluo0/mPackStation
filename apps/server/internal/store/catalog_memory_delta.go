package store

import (
	"maps"
	"slices"
	"time"
)

// ReviseRecipes copies the binding table, keeping immutable text, tag and
// model facts. New resource identities or loss of a last reference require
// normal resolution. A reader of the old generation never sees mixed edges.
func (m *MemoryCatalog) ReviseRecipes(revision int64, changes map[string]*MountedDefinition, remap, labels map[string]string) *MemoryCatalog {
	for id, d := range changes {
		old := m.find("recipe", "recipe", id)
		if old == nil || old.recipe == nil {
			return nil
		}
		for _, ref := range d.Fact.Recipe.Refs {
			kind := "item_model"
			if ref.Kind != "item" {
				kind = "tag"
			}
			if m.find(kind, "item", ref.ID) == nil {
				return nil
			}
		}
	}
	next := *m
	next.SourceNames = maps.Clone(m.SourceNames)
	for old := range remap {
		delete(next.SourceNames, old)
	}
	maps.Copy(next.SourceNames, labels)
	c := &next.Data
	c.Revision, c.BuiltAt = revision, time.Now().UnixMilli()
	c.Recipes = slices.Clone(c.Recipes)
	for i, r := range c.Recipes {
		if d := changes[r.ID]; d != nil {
			c.Recipes[i] = d.Fact.Recipe
			c.Recipes[i].Source = d.Source
		}
	}
	rebind := func(a []CatalogName) []CatalogName {
		for i, n := range a {
			if remap[n.Source] != "" {
				a = slices.Clone(a)
				for j := i; j < len(a); j++ {
					if id := remap[a[j].Source]; id != "" {
						a[j].Source = id
					}
				}
				break
			}
		}
		return a
	}
	if len(remap) > 0 {
		c.Items = slices.Clone(c.Items)
		for i := range c.Items {
			r := &c.Items[i]
			if id := remap[r.Source]; id != "" {
				r.Source = id
			}
			r.Names = rebind(r.Names)
		}
		c.Blocks = slices.Clone(c.Blocks)
		for i := range c.Blocks {
			r := &c.Blocks[i]
			if id := remap[r.Source]; id != "" {
				r.Source = id
			}
			r.Names = rebind(r.Names)
		}
		c.Tags = slices.Clone(c.Tags)
		for i := range c.Tags {
			r := &c.Tags[i]
			r.Names = rebind(r.Names)
			for _, def := range r.Definitions {
				if remap[def.Source] != "" {
					r.Definitions = slices.Clone(r.Definitions)
					for j := range r.Definitions {
						if id := remap[r.Definitions[j].Source]; id != "" {
							r.Definitions[j].Source = id
						}
					}
					break
				}
			}
		}
	}
	next.cloneRows(len(remap) > 0)
	next.reviseReferences(m, changes)
	if len(remap) > 0 {
		for i := range next.rows {
			r := &next.rows[i]
			if id := remap[r.source]; id != "" && r.recipe == nil {
				r.source = id
			}
		}
	}
	for id := range changes {
		for _, ref := range m.find("recipe", "recipe", id).recipe.Fact.Recipe.Refs {
			if len(next.reverse[ref.Kind+"\x00"+ref.ID]) == 0 {
				if ref.Kind != "item" {
					if tag := m.find("tag", "item", ref.ID); tag != nil && tag.tag != nil && len(tag.tag.Definitions) > 0 {
						continue
					}
					return nil
				}
				item := m.find("item_model", "item", ref.ID)
				if item == nil || item.path == "" || item.source == m.find("recipe", "recipe", id).source {
					return nil
				}
			}
		}
	}
	return &next
}

func (m *MemoryCatalog) PendingRecipe(id string) bool {
	r := m.find("recipe", "recipe", id)
	return r != nil && r.status == "pending" && r.recipe == nil
}

// Keep untouched posting lists immutable. A repacked archive can change the
// definition locator for every recipe but only change one actual edge.
func (next *MemoryCatalog) reviseReferences(old *MemoryCatalog, changes map[string]*MountedDefinition) {
	changed := make(map[int]bool)
	affected := make(map[string]bool)
	outputs := make(map[string]bool)
	for id, d := range changes {
		i := next.scopes[CatalogScope{"recipe", "recipe"}][id]
		r := &next.rows[i]
		prev := r.recipe.Fact
		rec := d.Fact.Recipe
		r.recipe, r.typ, r.status, r.path, r.source = d, rec.Type, mapRecipeAvailability(rec.Status), rec.Path, d.Source
		if slices.Equal(prev.Recipe.Refs, rec.Refs) && slices.Equal(prev.Mentions, d.Fact.Mentions) {
			continue
		}
		changed[i] = true
		for _, refs := range [][]CatalogRecipeRef{prev.Recipe.Refs, prev.Mentions, rec.Refs, d.Fact.Mentions} {
			for _, ref := range refs {
				affected[ref.Kind+"\x00"+ref.ID] = true
				if ref.Kind == "item" && ref.Role == "output" {
					outputs[ref.ID] = true
				}
			}
		}
	}
	if len(changed) == 0 {
		return
	}
	next.reverse = maps.Clone(old.reverse)
	for key := range affected {
		delete(next.reverse, key)
		for _, i := range old.reverse[key] {
			if !changed[i] {
				next.reverse[key] = append(next.reverse[key], i)
			}
		}
	}
	for i := range changed {
		next.indexReferences(i, outputs)
	}
	for id := range outputs {
		if old.hasOutput(id) {
			next.craftable--
		}
		if next.hasOutput(id) {
			next.craftable++
		}
	}
}

func (m *MemoryCatalog) hasOutput(id string) bool {
	for _, i := range m.reverse["item\x00"+id] {
		f := m.rows[i].recipe.Fact
		for _, refs := range [][]CatalogRecipeRef{f.Recipe.Refs, f.Mentions} {
			for _, ref := range refs {
				if ref.ID == id && ref.Kind == "item" && ref.Role == "output" {
					return true
				}
			}
		}
	}
	return false
}
