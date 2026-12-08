package service

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"mpackstation/internal/store"
)

type WorkbenchFolder struct {
	ID          string  `json:"id"`
	Area        string  `json:"area"`
	ParentID    *string `json:"parentId"`
	Name        string  `json:"name"`
	CategoryKey string  `json:"categoryKey,omitempty"`
}

type CreateWorkbenchFolderInput struct {
	Area     string  `json:"area"`
	ParentID *string `json:"parentId"`
	Name     string  `json:"name"`
}

func validFolderArea(area string) bool {
	switch area {
	case "project", "game", "mods", "items", "recipes", "assets", "quest", "content":
		return true
	}
	return false
}

func validNewFolderName(name string) bool {
	if name == "" || name != strings.TrimSpace(name) || len([]rune(name)) > 128 || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return false
	}
	for _, c := range name {
		if unicode.IsControl(c) {
			return false
		}
	}
	return true
}

func workbenchFolderDTO(f store.WorkbenchFolderRecord) WorkbenchFolder {
	var parent *string
	if f.ParentID != "" {
		id := f.ParentID
		parent = &id
	}
	return WorkbenchFolder{ID: f.ID, Area: f.Area, ParentID: parent, Name: f.Name, CategoryKey: f.CategoryKey}
}

func (a *API) ListWorkbenchFolders(ctx context.Context, packID, area string) ([]WorkbenchFolder, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	if area != "" && !validFolderArea(area) {
		return nil, ErrInvalidArgument
	}
	if _, err := a.repo.GetPack(ctx, packID); err != nil {
		return nil, err
	}
	rows, err := a.repo.ListWorkbenchFolders(ctx, packID, area)
	if err != nil {
		return nil, err
	}
	out := []WorkbenchFolder{}
	for _, row := range rows {
		out = append(out, workbenchFolderDTO(row))
	}
	return out, nil
}

func (a *API) CreateWorkbenchFolder(ctx context.Context, packID string, in CreateWorkbenchFolderInput, requestID string) (WorkbenchFolder, error) {
	if err := a.ready(); err != nil {
		return WorkbenchFolder{}, err
	}
	if !validFolderArea(in.Area) || !validNewFolderName(in.Name) || (in.ParentID != nil && *in.ParentID == "") {
		return WorkbenchFolder{}, ErrInvalidArgument
	}
	at := a.now().UnixMilli()
	f := store.WorkbenchFolderRecord{ID: newID("wdir"), PackID: packID, Area: in.Area, Name: in.Name, CreatedAt: at, UpdatedAt: at}
	if in.ParentID != nil {
		f.ParentID = *in.ParentID
	}
	if in.Area == "mods" {
		f.CategoryKey = f.ID
	}
	if err := a.repo.CreateWorkbenchFolder(ctx, f, requestID); err != nil {
		if errors.Is(err, store.ErrInvalidArgument) {
			return WorkbenchFolder{}, ErrInvalidArgument
		}
		return WorkbenchFolder{}, err
	}
	return workbenchFolderDTO(f), nil
}

func (a *API) RenameWorkbenchFolder(ctx context.Context, packID, id, name, requestID string) (WorkbenchFolder, error) {
	if err := a.ready(); err != nil {
		return WorkbenchFolder{}, err
	}
	if !validNewFolderName(name) {
		return WorkbenchFolder{}, ErrInvalidArgument
	}
	f, err := a.repo.RenameWorkbenchFolder(ctx, packID, id, name, requestID, a.now().UnixMilli())
	return workbenchFolderDTO(f), err
}

func (a *API) DeleteEmptyWorkbenchFolder(ctx context.Context, packID, id, requestID string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.repo.DeleteEmptyWorkbenchFolder(ctx, packID, id, requestID, a.now().UnixMilli())
}
