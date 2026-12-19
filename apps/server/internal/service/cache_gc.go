package service

import (
	"context"
	"fmt"
	"time"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

// ScheduleCacheGC coalesces maintenance across process ticks and recovery.
func (a *API) ScheduleCacheGC(ctx context.Context) error {
	if a == nil || a.queue == nil {
		return ErrUnavailable
	}
	_, _, err := a.queue.SubmitActive(ctx, task.SubmitRequest{Kind: task.KindCacheGC, Title: "清理过期缓存", MaxAttempts: 2})
	return err
}

// HandleCacheGCTask cleans admitted maintenance artifacts under the task lease.
// Live blobs, unpublished inputs, and unresolved outbox rows retain their own
// lifecycles and stay outside this narrow maintenance operation.
func (a *API) HandleCacheGCTask(ctx context.Context, execution *task.Execution) error {
	if a == nil || a.repo == nil || execution == nil || execution.Task == nil || execution.Task.Kind != task.KindCacheGC || execution.Task.PackID != nil {
		return ErrInvalidArgument
	}
	now := a.now()
	input := now.Format(time.RFC3339Nano)
	authority, err := execution.Authorize(ctx, task.Operation{Kind: task.KindCacheGC, Key: execution.Task.ID}, task.StatusRunning, input)
	if err != nil {
		return err
	}

	if err := execution.CommitEffect(ctx, authority, input, func(commitCtx context.Context, repo *store.Repository) error {
		var err error
		_, err = repo.PruneDeliveredOutbox(commitCtx, now.AddDate(0, 0, -30).UnixMilli())
		if err != nil {
			return err
		}
		cutoff := now.AddDate(0, 0, -7).UnixMilli()
		_, err = repo.PruneFailedCatalogProjection(commitCtx, cutoff)
		if err != nil {
			return err
		}
		_, err = repo.PruneSupersededCatalogProjection(commitCtx, cutoff, now.UnixMilli())
		if err != nil {
			return err
		}
		_, err = repo.PruneReleasedRecipeBodies(commitCtx, cutoff)
		if err != nil {
			return err
		}
		return repo.ObserveBlobGrace(commitCtx, now.UnixMilli(), now.Add(7*24*time.Hour).UnixMilli())
	}); err != nil {
		return fmt.Errorf("prune expired cache records: %w", err)
	}
	if err := execution.Progress(ctx, 40, "核对已过期的图标暂存"); err != nil {
		return err
	}
	blobs, err := a.iconBlobStore()
	if err != nil {
		return err
	}
	_, err = blobs.PruneIconPackStages(ctx, now.Add(-24*time.Hour), 128)
	if err != nil {
		return fmt.Errorf("prune abandoned icon stages: %w", err)
	}
	cutoff := now.Add(-24 * time.Hour).UnixMilli()
	_, collectErr := a.collectExpiredImportStages(ctx, execution, authority, input, cutoff)
	if collectErr != nil {
		return fmt.Errorf("prune expired import stages: %w", collectErr)
	}
	if err := a.collectCacheFiles(ctx, execution, authority, input, now.UnixMilli()); err != nil {
		return err
	}
	return execution.Progress(ctx, 100, "过期缓存清理完成")
}
