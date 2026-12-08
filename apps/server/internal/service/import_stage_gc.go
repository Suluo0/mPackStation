package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"mpackstation/internal/store"
)

var frozenImportStageName = regexp.MustCompile(`^mpack-import-[0-9]+$`)

func (a *API) collectExpiredImportStages(ctx context.Context, cutoff int64) ([]store.ImportStageForGC, error) {
	stages, err := a.repo.ListCollectibleImportStages(ctx, cutoff)
	if err != nil || len(stages) == 0 {
		return nil, err
	}
	if a.dataDir == "" {
		return nil, ErrUnavailable
	}
	data, err := os.OpenRoot(a.dataDir)
	if err != nil {
		return nil, err
	}
	defer data.Close()
	info, err := data.Lstat("tmp")
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, ErrInvalidArgument
	}
	root, err := data.OpenRoot("tmp")
	if err != nil {
		return nil, err
	}
	defer root.Close()

	var collected []store.ImportStageForGC
	var failures []error
	for _, stage := range stages {
		if err := ctx.Err(); err != nil {
			return collected, errors.Join(errors.Join(failures...), err)
		}
		name, relErr := filepath.Rel(importStageDirectory(a.dataDir), stage.Path)
		if relErr != nil || !frozenImportStageName.MatchString(name) {
			continue
		}
		info, err := root.Lstat(name)
		switch {
		case errors.Is(err, os.ErrNotExist):
			// The worker or a prior GC attempt can have already removed it.
		case err != nil:
			failures = append(failures, err)
			continue
		case !info.Mode().IsRegular():
			continue
		default:
			if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
				failures = append(failures, err)
				continue
			}
		}
		collected = append(collected, stage)
	}
	return collected, errors.Join(failures...)
}
