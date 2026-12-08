package service

import (
	"context"
	"errors"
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
	_, _, err := a.queue.SubmitActive(ctx, task.SubmitRequest{Kind: task.KindCacheGC, Title: "清理已过期的暂存和投递记录", MaxAttempts: 2})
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
	var delivered, projections int64
	if err := execution.CommitEffect(ctx, authority, input, func(commitCtx context.Context, repo *store.Repository) error {
		var err error
		delivered, err = repo.PruneDeliveredOutbox(commitCtx, now.AddDate(0, 0, -30).UnixMilli())
		if err != nil {
			return err
		}
		projections, err = repo.PruneFailedCatalogProjection(commitCtx, now.AddDate(0, 0, -7).UnixMilli())
		return err
	}); err != nil {
		return fmt.Errorf("prune delivered outbox: %w", err)
	}
	if err := execution.Progress(ctx, 40, "核对已过期的图标暂存"); err != nil {
		return err
	}
	blobs, err := a.iconBlobStore()
	if err != nil {
		return err
	}
	stages, err := blobs.PruneIconPackStages(ctx, now.Add(-24*time.Hour), 128)
	if err != nil {
		return fmt.Errorf("prune abandoned icon stages: %w", err)
	}
	cutoff := now.Add(-24 * time.Hour).UnixMilli()
	importStages, collectErr := a.collectExpiredImportStages(ctx, cutoff)
	if len(importStages) > 0 {
		err := execution.CommitEffect(ctx, authority, input, func(commitCtx context.Context, repo *store.Repository) error {
			for _, stage := range importStages {
				if err := repo.ForgetCollectedImportStage(commitCtx, stage, cutoff); err != nil {
					return err
				}
			}
			return nil
		})
		collectErr = errors.Join(collectErr, err)
	}
	if collectErr != nil {
		return fmt.Errorf("prune expired import stages: %w", collectErr)
	}
	return execution.Progress(ctx, 100, fmt.Sprintf("已清理 %d 个图标暂存、%d 条导入暂存记录、%d 条过期投递记录和 %d 条失败目录记录", stages, len(importStages), delivered, projections))
}
