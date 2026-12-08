package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/store"
)

type PackAsset struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	LogicalPath string `json:"path"`
	SHA1        string `json:"sha1"`
	SizeBytes   int64  `json:"sizeBytes"`
}

func assetDTO(a store.PackAssetRecord) PackAsset {
	return PackAsset{a.ID, a.Kind, a.Name, a.LogicalPath, a.File.SHA1, a.File.SizeBytes}
}

func importFileKind(logicalPath string) string {
	switch strings.Split(filepath.ToSlash(logicalPath), "/")[0] {
	case "mods":
		return "mod"
	case "resourcepacks":
		return "resourcepack"
	case "datapacks":
		return "datapack"
	default:
		return "runtime"
	}
}

func (a *API) ListPackAssets(ctx context.Context, packID string) ([]PackAsset, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	if _, err := a.repo.GetPack(ctx, packID); err != nil {
		return nil, err
	}
	rows, err := a.repo.ListPackAssets(ctx, packID)
	if err != nil {
		return nil, err
	}
	out := make([]PackAsset, 0, len(rows))
	for _, row := range rows {
		out = append(out, assetDTO(row))
	}
	return out, nil
}

// Reading assembly inputs is anchored to the pack's explicit binding. Neither
// metadata nor the client can authorize a filesystem location outside that root.
func validPackAssetPath(logicalPath string) bool {
	return logicalPath != "" && logicalPath != "." && logicalPath != ".." && !strings.ContainsAny(logicalPath, `\:`) && !path.IsAbs(logicalPath) && path.Clean(logicalPath) == logicalPath && !strings.HasPrefix(logicalPath, "../")
}
func readBoundPackAsset(ctx context.Context, instanceDir, logicalPath string) ([]byte, error) {
	if instanceDir == "" || !validPackAssetPath(logicalPath) {
		return nil, ErrInvalidArgument
	}
	return blobstore.ReadProjectFile(ctx, instanceDir, logicalPath, modContentMaxJarBytes)
}

func (a *API) registerImportedAsset(ctx context.Context, packID string, spec importFileSpec, origin json.RawMessage) (store.PackAssetRecord, error) {
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return store.PackAssetRecord{}, err
	}
	data, err := readBoundPackAsset(ctx, pack.InstanceDir, spec.Path)
	if err != nil {
		return store.PackAssetRecord{}, err
	}
	sha1, sha256, sha512, err := validateMeasuredDownload(spec.Sha1, spec.SHA256, data)
	if err != nil {
		return store.PackAssetRecord{}, err
	}
	if spec.Size > 0 && spec.Size != int64(len(data)) {
		return store.PackAssetRecord{}, fmt.Errorf("项目文件大小与导入清单不一致")
	}
	asset := store.PackAssetRecord{ID: store.NewScopedID("asset", packID, spec.Path), PackID: packID, Kind: importFileKind(spec.Path), Name: path.Base(spec.Path), LogicalPath: spec.Path, DownloadURL: spec.URL, Required: spec.Required, Descriptor: origin, CreatedAt: a.now().UnixMilli(), File: store.PackScopedFile{ID: store.NewGlobalID("file", sha256), SHA1: sha1, SHA256: sha256, SHA512: sha512, SizeBytes: int64(len(data)), MediaType: "application/octet-stream", Location: spec.Path, Verified: true}}
	if a.dataDir != "" {
		if err := a.cacheAssetBytes(ctx, asset, data); err != nil {
			return store.PackAssetRecord{}, err
		}
	}
	return asset, a.commitRepo(ctx, func(ctx context.Context, repo *store.Repository) error {
		return repo.RegisterPackAsset(ctx, asset)
	})
}

// Reclassification keeps the historical member as a soft-removed record and
// carries it into the asset provenance. It never moves, renames or deletes bytes.
func (a *API) ReclassifyResourcepack(ctx context.Context, packID, modID, requestID string) (PackAsset, error) {
	if err := a.ready(); err != nil {
		return PackAsset{}, err
	}
	mod, err := a.repo.GetPackModInPack(ctx, packID, modID)
	if err != nil {
		return PackAsset{}, err
	}
	if mod.ModID != "" || mod.CurrentSelectionID != "" || mod.Source != "local" || !validHash(mod.SHA1, 40) || strings.ContainsAny(mod.FileName, `/\:`) || mod.FileName == "" {
		return PackAsset{}, &DomainError{Status: 409, Code: "resourcepack_reclassification_conflict", Message: "该条目已有模组身份或不是本地资源包"}
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return PackAsset{}, err
	}
	logicalPath := "resourcepacks/" + mod.FileName
	data, err := readBoundPackAsset(ctx, pack.InstanceDir, logicalPath)
	if err != nil {
		return PackAsset{}, &DomainError{Status: 422, Code: "resourcepack_file_invalid", Message: "绑定实例中没有可读取的对应资源包"}
	}
	sha1, sha256, sha512, err := validateMeasuredDownload(mod.SHA1, "", data)
	if err != nil {
		return PackAsset{}, &DomainError{Status: 422, Code: "resourcepack_hash_mismatch", Message: "资源包文件与原记录不一致"}
	}
	if err := validateResourcepackArchive(data); err != nil {
		return PackAsset{}, &DomainError{Status: 422, Code: "resourcepack_file_invalid", Message: "文件缺少有效资源包声明，或包含模组声明"}
	}
	provenance, _ := json.Marshal(map[string]any{"reclassified_member": mod, "logical_path": logicalPath})
	asset := store.PackAssetRecord{ID: store.NewScopedID("asset", packID, logicalPath), PackID: packID, Kind: "resourcepack", Name: mod.DisplayName, LogicalPath: logicalPath, Required: mod.Required, Descriptor: provenance, CreatedAt: a.now().UnixMilli(), File: store.PackScopedFile{ID: store.NewGlobalID("file", sha256), SHA1: sha1, SHA256: sha256, SHA512: sha512, SizeBytes: int64(len(data)), MediaType: "application/zip", Location: logicalPath, Verified: true}}
	if a.dataDir != "" {
		if err := a.cacheAssetBytes(ctx, asset, data); err != nil {
			return PackAsset{}, err
		}
	}
	changed := false
	err = a.repo.WithTx(ctx, func(tx *store.Repository) error {
		current, err := tx.GetPackModInPack(ctx, packID, modID)
		if err != nil {
			return err
		}
		if current.SHA1 != mod.SHA1 || current.ModID != "" || current.CurrentSelectionID != "" || current.FileName != mod.FileName || current.Source != "local" {
			return store.ErrConflict
		}
		if current.Status == "removed" {
			return nil
		}
		if err := tx.RegisterPackAsset(ctx, asset); err != nil {
			return err
		}
		if err := tx.RemovePackMod(ctx, packID, modID, asset.CreatedAt); err != nil {
			return err
		}
		changed = true
		return tx.AddActivity(ctx, store.ActivityRecord{ID: newID("activity"), PackID: packID, Kind: "pack", Action: "reclassify-resourcepack", Text: "归为资源包：" + mod.DisplayName, At: asset.CreatedAt}, map[string]any{"member_id": modID, "asset_id": asset.ID}, requestID)
	})
	if err == nil && changed && a.queue != nil {
		if _, queueErr := a.SubmitCatalogInit(ctx, packID, "zh_cn"); queueErr != nil {
			return assetDTO(asset), &DomainError{Status: 503, Code: "catalog_enqueue_failed", Message: "已归为资源包，但目录更新未启动，请手动更新目录"}
		}
	}
	return assetDTO(asset), err
}

func validateResourcepackArchive(data []byte) error {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	if len(r.File) > 100000 {
		return ErrJarTooManyEntries
	}
	var meta *zip.File
	for _, f := range r.File {
		switch f.Name {
		case "fabric.mod.json", "quilt.mod.json", "META-INF/mods.toml", "META-INF/neoforge.mods.toml", "mcmod.info", "META-INF/jarjar/metadata.json":
			return fmt.Errorf("mod descriptor present")
		case "pack.mcmeta":
			if meta != nil {
				return fmt.Errorf("duplicate pack descriptor")
			}
			meta = f
		}
	}
	if meta == nil || meta.UncompressedSize64 > 1<<20 {
		return fmt.Errorf("missing/oversized pack descriptor")
	}
	f, err := meta.Open()
	if err != nil {
		return err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil {
		return err
	}
	var declared struct {
		Pack struct {
			Format      int             `json:"pack_format"`
			Description json.RawMessage `json:"description"`
		} `json:"pack"`
	}
	if json.Unmarshal(raw, &declared) != nil || declared.Pack.Format <= 0 || len(declared.Pack.Description) == 0 || bytes.Equal(bytes.TrimSpace(declared.Pack.Description), []byte("null")) {
		return fmt.Errorf("invalid resourcepack descriptor")
	}
	return nil
}
