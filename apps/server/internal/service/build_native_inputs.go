package service

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/blobstore"
	"mpackstation/internal/store"
)

const nativeBuildFileCount = 4096
const nativeBuildBytes = 64 << 20

func (a *API) addNativeBuildFiles(ctx context.Context, pack store.PackRecord, files []BuildFile, downloads []mrpackFile) ([]BuildFile, error) {
	rows, err := a.repo.ListNativeBuildFiles(ctx, pack.ID, nativeBuildFileCount+1)
	if err != nil || len(rows) == 0 {
		return files, err
	}
	if len(rows) > nativeBuildFileCount {
		return nil, nativeBuildFailure("build_native_resources_limit", "", nil)
	}
	root, err := blobstore.OpenProjectRoot(pack.InstanceDir, resourcefs.Options{MaxFileBytes: projectJSONBudget})
	if err != nil {
		return nil, nativeBuildFailure("build_native_resource_unavailable", "", err)
	}
	defer root.Close()
	known := make(map[string][]byte, len(files))
	for _, file := range files {
		known[strings.ToLower(file.Path)] = file.Content
	}
	remote := make(map[string]mrpackFile, len(downloads))
	for _, file := range downloads {
		remote[strings.ToLower(file.Path)] = file
	}
	var total int64
	for _, row := range rows {
		total += row.Size
		if row.Size > projectJSONBudget || total > nativeBuildBytes {
			return nil, nativeBuildFailure("build_native_resources_limit", row.Path, nil)
		}
		if !projectFileWritable(row.Path) {
			return nil, ErrInvalidBuildInput
		}
		relative := "overrides/" + row.Path
		key := strings.ToLower(relative)
		_, body, err := root.ReadBounded(ctx, row.Path, row.SHA256, projectJSONBudget)
		if err != nil {
			return nil, nativeBuildFailure("build_native_resource_unavailable", row.Path, err)
		}
		if existing, found := remote[strings.ToLower(row.Path)]; found {
			_, _, sha512 := measuredArchive(body)
			if int64(len(body)) != existing.FileSize || !strings.EqualFold(sha512, existing.Hashes.SHA512) {
				return nil, nativeBuildFailure("build_native_resource_collision", row.Path, nil)
			}
			continue
		}
		if existing, found := known[key]; found {
			if !bytes.Equal(existing, body) {
				return nil, nativeBuildFailure("build_native_resource_collision", row.Path, nil)
			}
			continue
		}
		files = append(files, BuildFile{Path: relative, Content: body})
		known[key] = body
	}
	return files, nil
}

func nativeBuildFailure(code, path string, cause error) error {
	message := "项目资源无法加入制品"
	switch code {
	case "build_native_resource_collision":
		message = "项目资源与已有制品路径冲突"
	case "build_native_resources_limit":
		message = "项目资源超过单次构建上限"
	default:
		message = "项目资源缺失或与登记内容不一致"
	}
	return &DomainError{Status: 422, Code: code, Message: message, Details: map[string]any{"path": path}, Wrapped: cause}
}

func isTrackedNativeBuildAsset(asset store.PackAssetRecord) bool {
	var descriptor struct {
		Root string `json:"project_root_id"`
	}
	if json.Unmarshal(asset.Descriptor, &descriptor) != nil || descriptor.Root == "" {
		return false
	}
	for _, root := range []string{"data/", "assets/", "datapacks/", "kubejs/data/", "kubejs/assets/"} {
		if strings.HasPrefix(asset.LogicalPath, root) {
			return true
		}
	}
	return false
}
