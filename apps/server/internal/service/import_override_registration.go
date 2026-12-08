package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mpackstation/internal/store"
)

type ImportOverrideRegistration struct {
	Registered         int `json:"registered"`
	Unchanged          int `json:"unchanged"`
	Unmatched          int `json:"unmatched"`
	Variants           int `json:"variants"`
	UnverifiedVariants int `json:"unverifiedVariants"`
}

// RegisterExistingImportOverrides repairs older imports whose archive files
// were placed in the instance but never entered in the assembly ledger.
func (s *ImportService) RegisterExistingImportOverrides(ctx context.Context, packID, archivePath, requestID string) (ImportOverrideRegistration, error) {
	var result ImportOverrideRegistration
	if s == nil || s.repo == nil {
		return result, ErrUnavailable
	}
	archivePath = strings.TrimSpace(archivePath)
	ext := strings.ToLower(filepath.Ext(archivePath))
	if !filepath.IsAbs(archivePath) || (ext != ".zip" && ext != ".mrpack") {
		return result, ErrInvalidArgument
	}
	pack, err := s.repo.GetPack(ctx, packID)
	if IsNotFound(err) {
		return result, NotFoundError("pack_not_found", "pack not found")
	}
	if err != nil {
		return result, err
	}
	if pack.Status != "active" || pack.InstanceDir == "" {
		return result, &DomainError{Status: 409, Code: "import_override_no_instance", Message: "该整合包还没有可核对的导入实例"}
	}

	source, err := os.Open(archivePath)
	if err != nil {
		return result, ErrImportUnsafeArchive
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > importArchiveMaxBytes {
		return result, ErrImportUnsafeArchive
	}
	frozen, digest, err := freezeImportInput(importStageDirectory(s.dataDir), source)
	if err != nil {
		return result, err
	}
	defer os.Remove(frozen)
	file, size, _, err := openVerifiedImportInput(store.ImportPreviewRecord{StagedPath: frozen, InputHash: digest})
	if err != nil {
		return result, err
	}
	defer file.Close()
	archive, err := zip.NewReader(file, size)
	if err != nil {
		return result, ErrImportUnsafeArchive
	}
	manifest, err := parseImportManifestZip(archive)
	if err != nil {
		return result, ErrImportUnsafeArchive
	}
	if manifest.MCVersion != pack.MCVersion || manifest.Loader != pack.Loader || manifest.LoaderVersion != pack.LoaderVersion {
		return result, &DomainError{Status: 422, Code: "import_override_pack_mismatch", Message: "归档的游戏版本或加载器版本与整合包不同"}
	}
	plan, err := planImportOverrides(archive, manifest)
	if err != nil {
		return result, err
	}
	a := &API{repo: s.repo, dataDir: s.dataDir, now: s.now}
	prepared := make([]store.PackAssetRecord, 0, len(plan.client))
	matched := make(map[string]bool)
	for _, entry := range plan.client {
		want, err := readImportOverrideBytes(entry)
		if err != nil {
			return result, err
		}
		current, err := readBoundPackAsset(ctx, pack.InstanceDir, entry.path)
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if err != nil || !bytes.Equal(current, want) {
			result.Unmatched++
			continue
		}
		asset := measuredImportAsset(packID, entry.path, want, a.nowMillis())
		asset.Descriptor, _ = json.Marshal(map[string]string{"archive_sha256": digest, "import_kind": manifest.Kind})
		prepared = append(prepared, asset)
		matched[entry.path] = true
	}
	if len(prepared) == 0 {
		return result, &DomainError{Status: 422, Code: "import_override_no_match", Message: "归档随包文件与该实例没有可核对的匹配项"}
	}
	provenArchive, err := s.repo.HasOriginalImportDigest(ctx, packID, digest)
	if err != nil {
		return result, err
	}
	variants := make([]store.PackImportOverride, 0, len(plan.variants))
	for _, entry := range plan.variants {
		if !provenArchive && entry.group != "client-overrides" {
			result.UnverifiedVariants++
			continue
		}
		if entry.group != "server-overrides" && !matched[entry.path] {
			continue
		}
		variant, err := a.importVariantRecord(ctx, packID, entry)
		if err != nil {
			return result, err
		}
		variants = append(variants, variant)
	}

	err = a.commitRepo(ctx, func(ctx context.Context, repo *store.Repository) error {
		current, err := repo.GetPack(ctx, packID)
		if err != nil {
			return err
		}
		if current.InstanceDir != pack.InstanceDir || current.Status != "active" || current.MCVersion != pack.MCVersion || current.Loader != pack.Loader {
			return store.ErrConflict
		}
		assets, err := repo.ListPackAssets(ctx, packID)
		if err != nil {
			return err
		}
		existing := make(map[string]store.PackAssetRecord, len(assets))
		for _, asset := range assets {
			existing[asset.LogicalPath] = asset
		}
		mods, err := repo.ListPackMods(ctx, packID)
		if err != nil {
			return err
		}
		for _, candidate := range prepared {
			relative := candidate.LogicalPath
			if previous, ok := existing[relative]; ok {
				if previous.File.SHA256 != candidate.File.SHA256 {
					result.Unmatched++
					delete(matched, relative)
				} else {
					result.Unchanged++
				}
				continue
			}
			if candidate.Kind == "mod" {
				view := *a
				view.repo = repo
				if err := view.registerLegacyOverrideMod(ctx, packID, digest, candidate, mods, requestID); err != nil {
					return err
				}
			} else if err := repo.RegisterPackAsset(ctx, candidate); err != nil {
				return err
			}
			result.Registered++
		}
		for _, variant := range variants {
			if variant.Group != "server-overrides" && !matched[variant.Asset.LogicalPath] {
				continue
			}
			if err := repo.RegisterPackImportOverride(ctx, variant); err != nil {
				return err
			}
			result.Variants++
		}
		return nil
	})
	if err != nil {
		return ImportOverrideRegistration{}, err
	}
	return result, nil
}

func (a *API) registerLegacyOverrideMod(ctx context.Context, packID, digest string, candidate store.PackAssetRecord, mods []store.PackModRecord, requestID string) error {
	for _, mod := range mods {
		if mod.FileName == candidate.Name && mod.SHA1 == candidate.File.SHA1 && mod.Origin == "import" {
			return a.repo.SetImportedPackModPath(ctx, packID, mod.ID, candidate.LogicalPath)
		}
		if mod.SHA1 == candidate.File.SHA1 {
			return fmt.Errorf("%w: %s 已绑定为另一个本地模组", store.ErrConflict, candidate.LogicalPath)
		}
	}
	_, err := a.AddImportedPackMod(ctx, packID, ImportedModInput{
		ImportOperationID: digest, DisplayName: candidate.Name, FileName: candidate.Name,
		SHA1: candidate.File.SHA1, SHA256: candidate.File.SHA256, Required: true,
		Size: candidate.File.SizeBytes, LocalPath: candidate.LogicalPath,
	}, requestID)
	return err
}
