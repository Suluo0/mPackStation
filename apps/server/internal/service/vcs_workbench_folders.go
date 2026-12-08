package service

import (
	"context"
	"errors"
	"strings"

	"mpackstation/internal/store"
)

func (a *API) vcsWorkbenchFolderRecords(ctx context.Context, packID string, input []WorkbenchFolder) ([]store.WorkbenchFolderRecord, bool, error) {
	if len(input) > 2000 {
		return nil, false, nil
	}
	byID := map[string]store.WorkbenchFolderRecord{}
	siblings, keys := map[string]bool{}, map[string]bool{}
	at := a.now().UnixMilli()
	for _, f := range input {
		// Legacy root categories are display labels, never filesystem paths.
		legacy := f.Area == "mods" && f.ParentID == nil && f.CategoryKey == f.Name && f.Name == strings.TrimSpace(f.Name) && f.Name != "" && len(f.Name) <= 4096
		if !vcsSimpleID(f.ID) || !strings.HasPrefix(f.ID, "wdir-") || !validFolderArea(f.Area) || (!validNewFolderName(f.Name) && !legacy) || (f.ParentID != nil && *f.ParentID == "") {
			return nil, false, nil
		}
		if _, exists := byID[f.ID]; exists {
			return nil, false, nil
		}
		owner, err := a.repo.WorkbenchFolderOwner(ctx, f.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, false, err
		}
		if err == nil && owner != packID {
			return nil, false, nil
		}
		parent := ""
		if f.ParentID != nil {
			parent = *f.ParentID
		}
		sibling := f.Area + "\x00" + parent + "\x00" + f.Name
		if siblings[sibling] {
			return nil, false, nil
		}
		siblings[sibling] = true
		if f.Area == "mods" {
			if f.CategoryKey == "" || len(f.CategoryKey) > 4096 || keys[f.CategoryKey] || (f.CategoryKey != f.ID && !legacy) {
				return nil, false, nil
			}
			keys[f.CategoryKey] = true
		} else if f.CategoryKey != "" {
			return nil, false, nil
		}
		byID[f.ID] = store.WorkbenchFolderRecord{ID: f.ID, PackID: packID, Area: f.Area, ParentID: parent, Name: f.Name, CategoryKey: f.CategoryKey, CreatedAt: at, UpdatedAt: at}
	}
	colors, depths := map[string]int{}, map[string]int{}
	out := []store.WorkbenchFolderRecord{}
	var visit func(string) bool
	visit = func(id string) bool {
		if colors[id] == 1 {
			return false
		}
		if colors[id] == 2 {
			return true
		}
		f, exists := byID[id]
		if !exists {
			return false
		}
		colors[id] = 1
		depth := 1
		if f.ParentID != "" {
			parent, exists := byID[f.ParentID]
			if !exists || parent.Area != f.Area || !visit(f.ParentID) {
				return false
			}
			depth = depths[f.ParentID] + 1
		}
		if depth > 16 {
			return false
		}
		colors[id], depths[id] = 2, depth
		out = append(out, f)
		return true
	}
	for _, f := range input {
		if !visit(f.ID) {
			return nil, false, nil
		}
	}
	return out, true, nil
}
