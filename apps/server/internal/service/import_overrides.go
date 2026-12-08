package service

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"mpackstation/internal/blobstore"
)

type importOverride struct {
	path  string
	entry *zip.File
}

// Plan the effective client instance before writing any files. The client
// override group replaces the common group at an identical path.
func planImportOverrides(archive *zip.Reader, manifest *importManifest) ([]importOverride, error) {
	groups := []string{"overrides/", "client-overrides/"}
	if manifest.Kind == "curseforge_manifest" {
		groups = []string{manifest.Overrides + "/"}
	}
	if len(archive.File) > 50000 {
		return nil, ErrImportUnsafeArchive
	}
	effective := make(map[string]importOverride)
	var total uint64
	for _, group := range groups {
		seen := make(map[string]bool)
		for _, entry := range archive.File {
			relative, found := strings.CutPrefix(entry.Name, group)
			if !found || entry.FileInfo().IsDir() || strings.HasSuffix(relative, ".DS_Store") {
				continue
			}
			key := strings.ToLower(relative)
			if !validPackAssetPath(relative) || !entry.Mode().IsRegular() || seen[key] ||
				key == "metadata.json" || strings.HasPrefix(key, "metadata.json/") ||
				key == ".git" || strings.HasPrefix(key, ".git/") {
				return nil, ErrImportUnsafeArchive
			}
			if previous, exists := effective[key]; exists && previous.path != relative {
				return nil, ErrImportUnsafeArchive
			}
			if entry.UncompressedSize64 > 512<<20 || total+entry.UncompressedSize64 > 2<<30 {
				return nil, ErrImportUnsafeArchive
			}
			total += entry.UncompressedSize64
			effective[key] = importOverride{path: relative, entry: entry}
			seen[key] = true
		}
	}

	out := make([]importOverride, 0, len(effective))
	for _, override := range effective {
		out = append(out, override)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	byPath := make(map[string]int, len(manifest.Files))
	for i, spec := range manifest.Files {
		key := strings.ToLower(spec.Path)
		if _, exists := byPath[key]; exists {
			return nil, ErrImportUnsafeArchive
		}
		byPath[key] = i
	}
	for _, override := range out {
		key := strings.ToLower(override.path)
		for parent := key; ; {
			i := strings.LastIndexByte(parent, '/')
			if i < 0 {
				break
			}
			parent = parent[:i]
			if _, exists := effective[parent]; exists {
				return nil, ErrImportUnsafeArchive
			}
		}
		if i, exists := byPath[key]; exists {
			spec := &manifest.Files[i]
			if spec.Path != override.path {
				return nil, ErrImportUnsafeArchive
			}
			if !spec.CarriedInPack {
				// The final on-disk file is the packaged override, so its
				// ledger entry must use measured bytes instead of the CDN hash.
				spec.URL, spec.Sha1, spec.SHA256 = "", "", ""
				spec.CFProject, spec.CFFile, spec.Size = 0, 0, 0
				spec.CarriedInPack = true
			}
			continue
		}
		manifest.Files = append(manifest.Files, importFileSpec{
			Path: override.path, Required: true, CarriedInPack: true,
		})
	}
	return out, nil
}

func commitImportOverrides(ctx context.Context, operation *blobstore.Operation, dir string, overrides []importOverride) (returnErr error) {
	if len(overrides) == 0 {
		return nil
	}
	root, err := openImportFileRoot(ctx, operation, dir)
	if err != nil {
		return err
	}
	defer func() { returnErr = errors.Join(returnErr, root.Close()) }()
	for _, override := range overrides {
		if err := commitImportOverride(ctx, operation, root, override); err != nil {
			return fmt.Errorf("%s: %w", override.path, err)
		}
	}
	return nil
}

func commitImportOverride(ctx context.Context, operation *blobstore.Operation, root *blobstore.FileRoot, override importOverride) (returnErr error) {
	target, err := root.Target(override.path)
	if err != nil {
		return err
	}
	expected := int64(override.entry.UncompressedSize64)
	stage, err := reserveImportStage(ctx, operation, max(1, expected))
	if err != nil {
		return err
	}
	defer func() { returnErr = errors.Join(returnErr, stage.DiscardContext(context.Background())) }()
	src, err := override.entry.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	if n, err := io.Copy(stage, io.LimitReader(src, expected+1)); err != nil || n != expected {
		return errors.Join(ErrImportUnsafeArchive, err)
	}
	if _, err := stage.Seal(ctx, blobstore.ExpectedDigests{Size: expected}); err != nil {
		return err
	}
	return stage.CommitFile(ctx, target)
}
