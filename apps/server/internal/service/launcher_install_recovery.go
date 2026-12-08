package service

import (
	"context"
	"encoding/json"
	"errors"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func launcherInstallEffectVersion(p LauncherInstallPayload, artifactVersion string) string {
	p.RecoveryOf = ""
	return launcherEffectVersion(p, artifactVersion)
}

func pendingInstallActive(item store.PendingLauncherInstall) bool {
	return item.TaskStatus != string(task.StatusFailed) &&
		item.TaskStatus != string(task.StatusCanceled) &&
		item.TaskStatus != string(task.StatusSucceeded)
}

func checkPendingInstall(ctx context.Context, repo *store.Repository, directory, packID, recoveryOf, inputVersion string) error {
	items, err := repo.ListPendingLauncherInstalls(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, item := range items {
		if !sameInstanceDirectory(directory, item.MinecraftDir) {
			continue
		}
		if pendingInstallActive(item) {
			return &DomainError{Status: 409, Code: "launcher_install_in_progress", Message: "此实例正在安装，请查看任务进度"}
		}
		if recoveryOf == "" {
			return &DomainError{Status: 409, Code: "launcher_install_recovery_required", Message: "上一次安装未完成，请先恢复安装"}
		}
		if item.TaskID == recoveryOf && item.PackID == packID && item.InputVersion == inputVersion {
			found = true
		}
	}
	if recoveryOf != "" && !found {
		return &DomainError{Status: 409, Code: "launcher_install_source_changed", Message: "安装来源已变化。请恢复原来源，或选择新的游戏目录"}
	}
	return nil
}

func (a *API) RecoverLauncherInstall(ctx context.Context, taskID string) (*task.Task, error) {
	if a.queue == nil {
		return nil, &DomainError{Status: 503, Code: "task_queue_unavailable", Message: "task queue not configured"}
	}
	origin, err := a.queue.Get(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if origin.Kind != task.KindLauncherInstall {
		return nil, &DomainError{Status: 409, Code: "launcher_install_not_recoverable", Message: "该任务不是安装任务"}
	}
	if origin.Status != task.StatusFailed && origin.Status != task.StatusCanceled && origin.Status != task.StatusSucceeded {
		return nil, &DomainError{Status: 409, Code: "launcher_install_in_progress", Message: "此安装任务尚未结束"}
	}
	var p LauncherInstallPayload
	if err := json.Unmarshal(origin.Payload, &p); err != nil || p.PackID != valueOrEmpty(origin.PackID) {
		return nil, &DomainError{Status: 409, Code: "launcher_install_not_recoverable", Message: "找不到原安装输入"}
	}
	operation, err := a.repo.GetLauncherOperation(ctx, taskID)
	if (err == nil && operation.Status == "succeeded") || origin.Status == task.StatusSucceeded {
		return origin, nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	// There is no effect to reconcile when the original task failed before
	// admission. Use a fresh normal task so the original audit stays intact.
	if errors.Is(err, store.ErrNotFound) {
		p.RecoveryOf = ""
		queued, _, err := a.SubmitLauncherInstall(ctx, p)
		return queued, err
	}
	p.RecoveryOf = taskID
	queued, _, err := a.submitLauncherInstall(ctx, p)
	return queued, err
}

func (a *API) addInstallRecovery(ctx context.Context, packID string, target *PackRunTarget) error {
	items, err := a.repo.ListPendingLauncherInstalls(ctx)
	if err != nil {
		return err
	}
	for _, item := range items {
		if !sameInstanceDirectory(target.MinecraftDir, item.MinecraftDir) {
			continue
		}
		target.InstallPending = true
		if item.PackID == packID && !pendingInstallActive(item) {
			target.RecoverInstallTaskID = item.TaskID
		}
		break
	}
	return nil
}
