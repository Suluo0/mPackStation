package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/provider"
	"mpackstation/internal/store"
)

// Dependency bytes stay outside Git; the manifest pins the complete input.
type PackLogAsset struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	SHA1        string `json:"sha1"`
	SHA256      string `json:"sha256"`
	SHA512      string `json:"sha512"`
	SizeBytes   int64  `json:"sizeBytes"`
	DownloadURL string `json:"downloadUrl,omitempty"`
	Required    bool   `json:"required"`
}

func packLogAsset(a store.PackAssetRecord) PackLogAsset {
	return PackLogAsset{a.ID, a.Kind, a.Name, a.LogicalPath, a.File.SHA1, a.File.SHA256, a.File.SHA512, a.File.SizeBytes, a.DownloadURL, a.Required}
}

func vcsAssetRecords(packID string, inputs []PackLogAsset) ([]store.PackAssetRecord, bool) {
	if inputs == nil || len(inputs) > 1000 {
		return nil, false
	}
	out := make([]store.PackAssetRecord, 0, len(inputs))
	seen := map[string]bool{}
	for _, v := range inputs {
		first := strings.ToLower(strings.Split(v.Path, "/")[0])
		reserved := first == ".git" || first == ".mpackstation" || first == "content" || first == "quests" || first == ".gitignore" || first == packLogFile
		if !validPackAssetPath(v.Path) || reserved || len(v.Path) > 1024 || importFileKind(v.Path) != v.Kind || v.Kind == "mod" || seen[strings.ToLower(v.Path)] || v.ID != store.NewScopedID("asset", packID, v.Path) || strings.TrimSpace(v.Name) == "" || len(v.Name) > 512 || v.SizeBytes < 0 || v.SizeBytes > modContentMaxJarBytes || !validHash(v.SHA1, 40) || !validHash(v.SHA256, 64) || !validHash(v.SHA512, 128) || (v.DownloadURL != "" && !provider.IsDirectDownloadURL(v.DownloadURL)) {
			return nil, false
		}
		seen[strings.ToLower(v.Path)] = true
		origin := json.RawMessage(`{"vcs_restored":true}`)
		out = append(out, store.PackAssetRecord{ID: v.ID, PackID: packID, Kind: v.Kind, Name: v.Name, LogicalPath: v.Path, DownloadURL: v.DownloadURL, Required: v.Required, Descriptor: origin, File: store.PackScopedFile{ID: store.NewGlobalID("file", strings.ToLower(v.SHA256)), SHA1: strings.ToLower(v.SHA1), SHA256: strings.ToLower(v.SHA256), SHA512: strings.ToLower(v.SHA512), SizeBytes: v.SizeBytes, MediaType: "application/octet-stream", Location: v.Path, Verified: true}})
	}
	return out, true
}

func validateAssetBytes(asset store.PackAssetRecord, body []byte) error {
	_, _, sha512, err := validateMeasuredDownload(asset.File.SHA1, asset.File.SHA256, body)
	if err != nil || !strings.EqualFold(sha512, asset.File.SHA512) || int64(len(body)) != asset.File.SizeBytes {
		return fmt.Errorf("资源文件与精确输入不一致")
	}
	return nil
}

func (a *API) cacheAssetBytes(ctx context.Context, asset store.PackAssetRecord, body []byte) error {
	if err := validateAssetBytes(asset, body); err != nil {
		return err
	}
	// Empty files have exactly one possible verified payload and need no cache.
	if len(body) == 0 {
		return nil
	}
	if a.dataDir == "" {
		return ErrUnavailable
	}
	dir := filepath.Join(a.dataDir, "vcs-asset-inputs")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	_, err := blobstore.PublishMissingFile(ctx, dir, asset.File.SHA256, body)
	return err
}

func (a *API) readCachedAsset(ctx context.Context, asset store.PackAssetRecord) ([]byte, error) {
	if asset.File.SizeBytes == 0 {
		body := []byte{}
		return body, validateAssetBytes(asset, body)
	}
	if a.dataDir == "" || !validHash(asset.File.SHA256, 64) {
		return nil, ErrUnavailable
	}
	body, err := readBoundPackAsset(ctx, filepath.Join(a.dataDir, "vcs-asset-inputs"), asset.File.SHA256)
	if err == nil {
		err = validateAssetBytes(asset, body)
	}
	return body, err
}

// Original instance bytes stay untouched. Only an explicitly restored reference
// may assemble from its verified historical cache; ordinary edits still fail.
func (a *API) readSelectedPackAsset(ctx context.Context, pack store.PackRecord, asset store.PackAssetRecord) ([]byte, error) {
	body, err := readBoundPackAsset(ctx, pack.InstanceDir, asset.LogicalPath)
	if err == nil {
		err = validateAssetBytes(asset, body)
	}
	if err == nil {
		return body, nil
	}
	var descriptor struct {
		Origin struct {
			Restored bool `json:"vcs_restored"`
		} `json:"origin"`
	}
	if json.Unmarshal(asset.Descriptor, &descriptor) != nil || !descriptor.Origin.Restored {
		return nil, err
	}
	return a.readCachedAsset(ctx, asset)
}

// Backfill exact inputs for pre-existing registrations. Missing/changed files
// cannot be mistaken for the registered version or block native config commits.
func (a *API) cacheVCSAssetInputs(ctx context.Context, pack store.PackRecord) error {
	assets, err := a.repo.ListPackAssets(ctx, pack.ID)
	if err != nil {
		return err
	}
	for _, asset := range assets {
		if isTrackedRecipeAsset(asset) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := a.readCachedAsset(ctx, asset); err == nil {
			continue
		}
		body, err := readBoundPackAsset(ctx, pack.InstanceDir, asset.LogicalPath)
		if err != nil || validateAssetBytes(asset, body) != nil {
			continue
		}
		if err := a.cacheAssetBytes(ctx, asset, body); err != nil {
			return vcsRestoreError("vcs_asset_cache_failed", "保存资源文件原始输入失败，未同步Git清单", err)
		}
	}
	return nil
}

func (a *API) prepareVCSAssetInputs(ctx context.Context, plan *vcsManifestPlan) error {
	pack, err := a.repo.GetPack(ctx, plan.snapshot.PackID)
	if err != nil {
		return err
	}
	for i, asset := range plan.assets {
		body, err := a.readCachedAsset(ctx, asset)
		if err != nil {
			body, err = readBoundPackAsset(ctx, pack.InstanceDir, asset.LogicalPath)
			if err == nil {
				err = validateAssetBytes(asset, body)
			}
		}
		if err != nil && asset.DownloadURL != "" {
			if a.directDownloader == nil {
				return vcsRestoreError("vcs_asset_input_unavailable", "无法取回并校验历史资源文件："+asset.LogicalPath, fmt.Errorf("direct provider downloader is not configured"))
			}
			dl, downloadErr := a.directDownloader.Download(ctx, asset.DownloadURL)
			body, err = dl.Content, downloadErr
			if err == nil {
				err = validateAssetBytes(asset, body)
			}
		}
		if err != nil {
			return vcsRestoreError("vcs_asset_input_unavailable", "无法取回并校验历史资源文件："+asset.LogicalPath, err)
		}
		if err := a.cacheAssetBytes(ctx, asset, body); err != nil {
			return vcsRestoreError("vcs_asset_input_unavailable", "无法保存历史资源文件："+asset.LogicalPath, err)
		}
		asset.CreatedAt = a.now().UnixMilli()
		plan.assets[i] = asset
	}
	return nil
}
