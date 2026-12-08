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
		archiveOnly := v.group != "client-overrides"
		body, err := readImportOverrideBytes(v)
		if err != nil {
			return err
		}
		sha1, sha256, sha512 := measuredArchive(body)
		asset := store.PackAssetRecord{
			ID: store.NewScopedID("import-override", packID, v.group+"\x00"+v.path), PackID: packID,
			Name: path.Base(v.path), LogicalPath: v.path, CreatedAt: a.nowMillis(),
			File: store.PackScopedFile{
				ID: store.NewGlobalID("file", sha256), SHA1: sha1, SHA256: sha256, SHA512: sha512,
				SizeBytes: int64(len(body)), MediaType: "application/octet-stream", Verified: true,
			},
		}
		if archiveOnly {
			if err := a.cacheAssetBytes(ctx, asset, body); err != nil {
				return err
			}
		}
		record := store.PackImportOverride{Group: v.group, ArchiveOnly: archiveOnly, Asset: asset}
		if err := a.commitRepo(ctx, func(ctx context.Context, repo *store.Repository) error {
			return repo.RegisterPackImportOverride(ctx, record)
		}); err != nil {
			return err
		}
	}
	return nil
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
