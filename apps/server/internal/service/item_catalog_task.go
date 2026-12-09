package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
	"mpackstation/internal/workgate"
)

type catalogInitPayload struct {
	PackID           string `json:"packId"`
	Locale           string `json:"locale"`
	SelectionRefresh bool   `json:"selectionRefresh,omitempty"`
}

const catalogCompatibilityTimeout = 90 * time.Second

// SubmitCatalogInit queues initialization; explicit submissions also retry transient asset warnings.
func (a *API) SubmitCatalogInit(ctx context.Context, packID, locale string) (*task.Task, error) {
	if a == nil || a.queue == nil {
		return nil, ErrUnavailable
	}
	if _, err := a.repo.GetPack(ctx, packID); err != nil {
		return nil, err
	}
	payload, _ := json.Marshal(catalogInitPayload{PackID: packID, Locale: catalogLocale(locale)})
	// The worker reads current config and contributions after claiming the task.
	// Once claimed, leave room for a successor to publish any newer inputs.
	item, _, err := a.queue.SubmitUnclaimed(ctx, task.SubmitRequest{PackID: strPtr(packID), Kind: task.KindCatalogInit, Title: "初始化 Minecraft 内容目录", Payload: payload, MaxAttempts: 3})
	return item, err
}

// HandleCatalogInitTask imports version resources and atomically publishes the catalog.
func (a *API) HandleCatalogInitTask(ctx context.Context, execution *task.Execution) (runErr error) {
	ctx = a.indexWorkContext(ctx, execution)
	if err := workgate.Checkpoint(ctx); err != nil {
		return err
	}
	var payload catalogInitPayload
	if err := json.Unmarshal(execution.Task.Payload, &payload); err != nil {
		return &task.TaskError{Code: "invalid_payload", Message: "catalog task payload is invalid"}
	}
	configRevision, err := a.repo.GetPackConfigRevision(ctx, payload.PackID)
	if err != nil {
		return &task.TaskError{Code: "db_error", Message: "failed to read catalog configuration revision", Retryable: true}
	}
	if payload.SelectionRefresh {
		pending, err := a.repo.ModCatalogRefreshPending(ctx, payload.PackID)
		if err != nil {
			return &task.TaskError{Code: "db_error", Message: "failed to check latest mod selection", Retryable: true}
		}
		if pending {
			return execution.Progress(ctx, 100, "有更新的模组变更等待处理")
		}
		current, err := a.repo.CatalogIsCurrent(ctx, payload.PackID)
		if err != nil {
			return &task.TaskError{Code: "db_error", Message: "failed to check the existing catalog", Retryable: true}
		}
		if current {
			return execution.Progress(ctx, 100, "物品目录已就绪")
		}
	}
	authority := store.TaskCatalogPublication(payload.PackID, configRevision, execution.Task.ID, execution.WorkerID, execution.Epoch)
	if err := a.repo.SetCatalogBuildStateForExecution(ctx, payload.PackID, configRevision, "running", "", authority); err != nil {
		return &task.TaskError{Code: "db_error", Message: "failed to start catalog initialization", Retryable: true}
	}
	defer func() {
		if runErr != nil {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			_ = a.repo.SetCatalogBuildStateForExecution(cleanupCtx, payload.PackID, configRevision, "failed", runErr.Error(), authority)
		}
	}()
	_ = execution.Progress(ctx, 10, "读取 Minecraft 版本资源")
	atomicPhase := false
	defer func() {
		if atomicPhase {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			_ = execution.EndAtomicPhase(cleanupCtx)
		}
	}()
	report := func(progressCtx context.Context, percent float64, message string) error {
		if percent == 80 {
			if err := execution.BeginAtomicPhase(progressCtx, 2*time.Minute); err != nil {
				return err
			}
			atomicPhase = true
		}
		if percent == 90 && atomicPhase {
			if err := execution.EndAtomicPhase(progressCtx); err != nil {
				return err
			}
			atomicPhase = false
		}
		return execution.Progress(progressCtx, percent, message)
	}
	catalog, err := a.rebuildItemCatalog(ctx, payload.PackID, payload.Locale, "task:"+execution.Task.ID, report, authority)
	if err != nil {
		return &task.TaskError{Code: "catalog_init_failed", Message: err.Error(), Retryable: true}
	}
	// The runner owns the sole terminal transition; preserve counts as progress.
	return execution.Progress(ctx, 100, fmt.Sprintf("已索引 %d 个物品、%d 个方块、%d 个标签和 %d 个配方", len(catalog.Items), len(catalog.Blocks), len(catalog.Tags), len(catalog.Recipes)))
}
