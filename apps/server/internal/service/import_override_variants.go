package service

import (
	"context"
	"errors"
	"io"
	"path"
	"strings"

	"mpackstation/internal/store"
)

func (a *API) persistImportOverrideVariants(ctx context.Context, packID string, variants []importOverride) error {
	for _, v := range variants {
		record, err := a.importVariantRecord(ctx, packID, v)
		if err != nil {
			return err
		}
		if err := a.commitRepo(ctx, func(ctx context.Context, repo *store.Repository) error {
			return repo.RegisterPackImportOverride(ctx, record)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (a *API) importVariantRecord(ctx context.Context, packID string, v importOverride) (store.PackImportOverride, error) {
	archiveOnly := v.group != "client-overrides"
	body, err := readImportOverrideBytes(v)
	if err != nil {
		return store.PackImportOverride{}, err
	}
	asset := measuredImportAsset(packID, v.path, body, a.nowMillis())
	asset.ID = store.NewScopedID("import-override", packID, v.group+"\x00"+v.path)
	if archiveOnly {
		asset.File.Location = ""
		if err := a.cacheAssetBytes(ctx, asset, body); err != nil {
			return store.PackImportOverride{}, err
		}
	}
	return store.PackImportOverride{Group: v.group, ArchiveOnly: archiveOnly, Asset: asset}, nil
}

func measuredImportAsset(packID, relative string, body []byte, at int64) store.PackAssetRecord {
	sha1, sha256, sha512 := measuredArchive(body)
	return store.PackAssetRecord{
		ID: store.NewScopedID("asset", packID, relative), PackID: packID,
		Name: path.Base(relative), Kind: importFileKind(relative), LogicalPath: relative, CreatedAt: at, Required: true,
		File: store.PackScopedFile{
			ID: store.NewGlobalID("file", sha256), SHA1: sha1, SHA256: sha256, SHA512: sha512,
			SizeBytes: int64(len(body)), Location: relative, MediaType: "application/octet-stream", Verified: true,
		},
	}
}

func readImportOverrideBytes(v importOverride) ([]byte, error) {
	size := int64(v.entry.UncompressedSize64)
	src, err := v.entry.Open()
	if err != nil {
		return nil, err
	}
	defer src.Close()
	body, err := io.ReadAll(io.LimitReader(src, size+1))
	if err != nil || int64(len(body)) != size {
		return nil, errors.Join(ErrImportUnsafeArchive, err)
	}
	return body, nil
}

func (a *API) preserveImportOverrideGroups(ctx context.Context, packID string, files []BuildFile) ([]BuildFile, error) {
	variants, err := a.repo.ListPackImportOverrides(ctx, packID)
	if err != nil || len(variants) == 0 {
		return files, err
	}
	view := *a
	if view.dataDir == "" {
		view.dataDir, _ = a.repo.DatabaseDir(ctx)
	}
	clientPaths := make(map[string]bool)
	var retained []BuildFile
	for _, v := range variants {
		if !v.ArchiveOnly {
			clientPaths["overrides/"+v.Asset.LogicalPath] = true
			continue
		}
		if (v.Group != "overrides" && v.Group != "server-overrides") || !validPackAssetPath(v.Asset.LogicalPath) {
			return nil, ErrInvalidBuildInput
		}
		body, err := view.readCachedAsset(ctx, v.Asset)
		if err != nil {
			return nil, &DomainError{Status: 422, Code: "build_asset_unavailable", Message: "随包文件缺失：" + v.Group + "/" + v.Asset.LogicalPath}
		}
		retained = append(retained, BuildFile{Path: v.Group + "/" + v.Asset.LogicalPath, Content: body})
	}
	for i, file := range files {
		if clientPaths[file.Path] {
			files[i].Path = "client-overrides/" + strings.TrimPrefix(file.Path, "overrides/")
		}
	}
	return append(files, retained...), nil
}
