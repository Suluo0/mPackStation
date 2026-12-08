package service

import (
	"context"
	"path/filepath"
	"strings"

	"mpackstation/internal/store"
)

// Use the selected primary input when one exists. Pre-selection records can
// still build from their registered jar fingerprint and conventional mod path.
func (a *API) readSelectedBuildMod(ctx context.Context, pack store.PackRecord, source store.PackAssemblySource) (BuildFile, error) {
	logicalPath := source.LogicalPath
	if logicalPath == "" {
		logicalPath = source.FileName
	}
	if !strings.Contains(logicalPath, "/") {
		logicalPath = "mods/" + logicalPath
	}
	if !validPackAssetPath(logicalPath) || importFileKind(logicalPath) != "mod" ||
		(!validHash(source.LocalSHA1, 40) && !validHash(source.LocalSHA256, 64)) ||
		(source.Acquisition != "" && source.LocalFileID == "") {
		return BuildFile{}, ErrArtifactMissing
	}
	root := pack.InstanceDir
	if root == "" {
		// Old packs keep their derived instance binding. Resolve it through the
		// same path policy used for the mod manager, then read only the exact file.
		mods := a.packModsDir(ctx, pack.ID, pack.Name)
		root = filepath.Dir(mods)
	}
	data, err := readBoundPackAsset(ctx, root, logicalPath)
	if err != nil {
		return BuildFile{}, err
	}
	if len(data) == 0 || (source.LocalBytes > 0 && int64(len(data)) != source.LocalBytes) {
		return BuildFile{}, ErrArtifactMissing
	}
	if _, _, _, err := validateMeasuredDownload(source.LocalSHA1, source.LocalSHA256, data); err != nil {
		return BuildFile{}, err
	}
	return BuildFile{Path: "overrides/" + logicalPath, Content: data}, nil
}
