package service

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/store"
)

const recipeOverridePrefix = "kubejs/data/"
const recipeOverrideLimit = 256 << 10

// RecipeOverride describes the physical file selected for an exact recipe ID.
type RecipeOverride struct {
	Path       string            `json:"path"`
	CanSave    bool              `json:"canSave"`
	Entry      *ProjectFileEntry `json:"entry"`
	Definition string            `json:"definition"`
}

// SaveRecipeOverrideInput carries both the catalog definition and the edited bytes.
type SaveRecipeOverrideInput struct {
	Generation   string `json:"generation"`
	KeyID        string `json:"keyId"`
	DefinitionID string `json:"definitionId"`
	Revision     string `json:"revision"`
	Definition   string `json:"definition"`
}

func recipeOverridePath(id string) (string, error) {
	ns, name, found := strings.Cut(id, ":")
	if !found || !catalogIDPattern.MatchString(id) || len(id) > 220 {
		return "", ErrInvalidArgument
	}
	target := recipeOverridePrefix + ns + "/recipe/" + name + ".json"
	if resourcefs.ValidatePath(target) != nil {
		return "", ErrInvalidArgument
	}
	return target, nil
}

func recipeOverrideEnvironment(pack store.PackRecord) bool {
	return pack.MCVersion == "1.21.1" && pack.Loader == "neoforge" && strings.HasPrefix(pack.LoaderVersion, "21.1.")
}

func (a *API) supportsRecipeOverrides(ctx context.Context, pack store.PackRecord) (bool, error) {
	if !recipeOverrideEnvironment(pack) {
		return false, nil
	}
	mods, err := a.repo.ListPackMods(ctx, pack.ID)
	if err != nil {
		return false, err
	}
	for _, mod := range mods {
		if mod.Status == "installed" && mod.CurrentSelectionID != "" && mod.ModID == "kubejs" &&
			strings.HasPrefix(mod.FileName, "kubejs-neoforge-2101.") && strings.HasSuffix(mod.FileName, ".jar") {
			return true, nil
		}
	}
	return false, nil
}

// GetRecipeOverride reopens the tracked revision from the bound instance root.
func (a *API) GetRecipeOverride(ctx context.Context, packID, id string) (RecipeOverride, error) {
	target, err := recipeOverridePath(id)
	if err != nil {
		return RecipeOverride{}, err
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return RecipeOverride{}, err
	}
	canSave, err := a.supportsRecipeOverrides(ctx, pack)
	result := RecipeOverride{Path: target, CanSave: canSave && pack.InstanceDir != ""}
	if err != nil || pack.InstanceDir == "" {
		return result, err
	}
	b, err := a.boundProjectFiles(ctx, packID)
	if err != nil {
		return result, err
	}
	defer b.Close()
	files, _, err := b.repo.ProjectFileIdentitiesByPaths(ctx, b.packID, b.rootID, []string{target})
	if err != nil {
		return result, err
	}
	existing, tracked := files[target]
	if !tracked || existing.Path != target {
		return result, nil
	}
	entry, body, err := a.ReadProjectFileContent(ctx, packID, existing.EntryID, existing.Revision)
	if err != nil {
		return result, err
	}
	result.Entry, result.Definition = &entry, string(body)
	return result, nil
}

// SaveRecipeOverride uses the same journal and revision fence as project files.
func (a *API) SaveRecipeOverride(ctx context.Context, packID, id, key string, in SaveRecipeOverrideInput) (RecipeOverride, error) {
	// A new override goes through createProjectFileEntry with an already
	// bound root, bypassing the public CreateProjectFile wrapper.
	defer a.wakeProjectDispatcher()
	target, err := recipeOverridePath(id)
	if err != nil {
		return RecipeOverride{}, err
	}
	if err := projectFileKeyError(key); err != nil {
		return RecipeOverride{}, err
	}
	if len(in.Definition) == 0 || len(in.Definition) > recipeOverrideLimit {
		return RecipeOverride{}, ErrInvalidArgument
	}
	body := []byte(in.Definition)
	if !validNativeRecipeOverride(body) {
		return RecipeOverride{}, &DomainError{Status: 422, Code: "recipe_override_unsupported", Message: "这份配方还无法作为游戏覆盖保存，请检查材料、产物及类型"}
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return RecipeOverride{}, err
	}
	supported, err := a.supportsRecipeOverrides(ctx, pack)
	if err != nil {
		return RecipeOverride{}, err
	}
	if !supported {
		return RecipeOverride{}, &DomainError{Status: 422, Code: "recipe_override_environment", Message: "保存项目配方需要 Minecraft 1.21.1、NeoForge 21.1 和已启用的 KubeJS 2101"}
	}
	b, err := a.boundProjectFiles(ctx, packID)
	if err != nil {
		return RecipeOverride{}, err
	}
	defer b.Close()
	files, _, err := b.repo.ProjectFileIdentitiesByPaths(ctx, b.packID, b.rootID, []string{target})
	if err != nil {
		return RecipeOverride{}, err
	}
	existing, tracked := files[target]
	var entry ProjectFileEntry
	switch {
	case in.Revision != "":
		if !tracked || existing.Path != target {
			return RecipeOverride{}, projectFileRevisionConflict(in.Revision)
		}
		entry, _, err = a.SaveProjectFile(ctx, packID, existing.EntryID, key, in.Revision, body)
	default:
		replay, replayFound, readErr := b.journal.Operation(ctx, b.rootID, key)
		if readErr != nil {
			return RecipeOverride{}, readErr
		}
		if replayFound && replay.Operation.Path != target {
			return RecipeOverride{}, projectFileIdempotencyConflict(key)
		}
		if tracked && !replayFound {
			return RecipeOverride{}, projectFileTargetConflict(projectTargetExists)
		}
		if !replayFound {
			if err := a.checkRecipeOverrideSource(ctx, packID, id, in); err != nil {
				return RecipeOverride{}, err
			}
			if err := ensureRecipeOverrideDirectories(ctx, b, path.Dir(target)); err != nil {
				return RecipeOverride{}, err
			}
		}
		entry, _, err = a.createProjectFileEntry(ctx, b, target, CreateProjectFileInput{Content: body, IdempotencyKey: key})
	}
	if err != nil {
		return RecipeOverride{}, err
	}
	return RecipeOverride{Path: target, CanSave: true, Entry: &entry, Definition: in.Definition}, nil
}

func (a *API) checkRecipeOverrideSource(ctx context.Context, packID, id string, in SaveRecipeOverrideInput) error {
	if in.Generation == "" && in.KeyID == "" && in.DefinitionID == "" && strings.HasPrefix(id, "mpackstation:custom/") {
		return nil
	}
	if in.Generation == "" || in.KeyID == "" || in.DefinitionID == "" {
		return ErrInvalidArgument
	}
	def, err := a.GetCatalogDefinition(ctx, packID, in.Generation, in.KeyID)
	if err != nil {
		return err
	}
	if def.ID != id || def.Kind != "recipe" || def.DefinitionID != in.DefinitionID || def.Stale {
		return &DomainError{Status: 409, Code: "recipe_override_source_changed", Message: "原配方已变化，请刷新后重试"}
	}
	ns, name, _ := strings.Cut(id, ":")
	if def.DefinitionPath != "data/"+ns+"/recipe/"+name+".json" {
		return &DomainError{Status: 422, Code: "recipe_override_source_unsupported", Message: "当前来源未提供可覆盖的原生配方"}
	}
	return nil
}

func ensureRecipeOverrideDirectories(ctx context.Context, b *boundProjectFiles, dir string) error {
	for i := 0; i < len(dir); {
		end := strings.IndexByte(dir[i:], '/')
		if end < 0 {
			end = len(dir)
		} else {
			end += i
		}
		part := dir[:end]
		_, err := b.project.CreateDirectory(ctx, part)
		if err != nil {
			if !errors.Is(err, resourcefs.ErrConflict) {
				return projectFileFailure(err)
			}
			reason, err := b.parentState(ctx, part)
			if err != nil {
				return err
			}
			if reason != "" {
				return projectFilePathUnusable(reason, part)
			}
		}
		_, _, err = b.repo.RegisterProjectFileDirectory(ctx, store.ProjectFileDirectoryRecord{
			PackID: b.packID, RootID: b.rootID, Path: part,
			DirectoryID: store.NewProjectFileDirectoryID(b.packID, b.rootID, part),
			CreatedAt:   b.now().UnixMilli(),
		})
		if err != nil {
			return projectFileFailure(err)
		}
		i = end + 1
	}
	return nil
}

// A project-owned recipe is assembled from its verified live journal entry;
// the old source remains after a deletion and cannot authorize an export.
func isTrackedRecipeAsset(asset store.PackAssetRecord) bool {
	var descriptor struct {
		Root string `json:"project_root_id"`
	}
	if json.Unmarshal(asset.Descriptor, &descriptor) != nil || descriptor.Root == "" {
		return false
	}
	kind, _, id, valid := projectResourceIdentity(asset.LogicalPath)
	canonical, err := recipeOverridePath(id)
	return valid && kind == "recipe" && err == nil && canonical == asset.LogicalPath
}

func (a *API) buildRecipeOverrides(ctx context.Context, pack store.PackRecord) ([]BuildFile, error) {
	rows, err := a.repo.ListRecipeOverrideFiles(ctx, pack.ID)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	enabled, err := a.supportsRecipeOverrides(ctx, pack)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, &DomainError{Status: 422, Code: "build_recipe_override_environment", Message: "配方覆盖需要与当前 Minecraft 版本匹配的 KubeJS"}
	}
	files := make([]BuildFile, 0, len(rows))
	var total int
	for _, row := range rows {
		kind, _, id, valid := projectResourceIdentity(row.Path)
		canonical, pathErr := recipeOverridePath(id)
		if !valid || kind != "recipe" || pathErr != nil || canonical != row.Path || row.Size > recipeOverrideLimit {
			return nil, ErrInvalidBuildInput
		}
		entry, body, err := a.ReadProjectFileContent(ctx, pack.ID, row.EntryID, row.Revision)
		if err != nil {
			return nil, err
		}
		if entry.Path != row.Path {
			return nil, ErrInvalidBuildInput
		}
		total += len(body)
		if total > 16<<20 {
			return nil, ErrInvalidBuildInput
		}
		files = append(files, BuildFile{Path: "overrides/" + row.Path, Content: body})
	}
	return files, nil
}
