package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func (a *API) collectCacheFiles(ctx context.Context, execution *task.Execution, authority *task.CommitAuthority, version string, now int64) error {
	files, err := a.repo.CollectibleCacheFiles(ctx, now)
	if err != nil || len(files) == 0 {
		return err
	}
	blobs, err := a.iconBlobStore()
	if err != nil {
		return err
	}
	var failures []error
	// The publisher stores bytes before it commits their locations.
	// Skip icons while it owns this reservation, including the pre-SQL phase.
	iconsLocked := false
	defer func() {
		if iconsLocked {
			semanticWork.Release(semanticWorkBudget)
		}
	}()
	for _, file := range files {
		if file.Kind == "icon" && !iconsLocked {
			iconsLocked = semanticWork.TryAcquire(semanticWorkBudget)
			if !iconsLocked {
				continue
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		receipt := store.NewScopedID("cache-gc", file.Kind, file.Key+":"+file.SHA256)
		commit := func(action func(context.Context, *store.Repository) error, restore func() error) (bool, error) {
			applied := false
			err := execution.CommitEffect(ctx, authority, version, func(c context.Context, r *store.Repository) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				eligible, err := r.CacheFileStillCollectible(c, file, now)
				if err != nil {
					return err
				}
				if !eligible {
					if restore != nil {
						return restore()
					}
					return nil
				}
				applied = true
				return action(c, r)
			})
			return applied && err == nil, err
		}
		detach := func(reason, _ string) func(context.Context, *store.Repository) error {
			return func(c context.Context, r *store.Repository) error {
				if reason != "" {
					if err := r.AddAudit(c, newID("audit"), "", "cache.file_retained", receipt, map[string]string{"reason": reason, "kind": file.Kind}, now); err != nil {
						return err
					}
				}
				return r.FinishCacheFileGC(c, file, reason)
			}
		}
		root, err := blobs.OpenCacheDirectory(file.Path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			_, err = commit(detach("", ""), nil)
		case err == nil:
			_, err = collectVerifiedCacheEntry(ctx, root, filepath.Dir(file.Path), filepath.Base(file.Path), receipt, file.SHA256, file.Size, commit, detach)
			root.Close()
		}
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
