package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"mpackstation/internal/service/launcher"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

type launcherTaskRunner interface {
	Install(context.Context, string, string, string, string, string, string, launcher.PhaseHandler) (json.RawMessage, error)
	InstallFromMrpack(context.Context, string, string, string, string, launcher.PhaseHandler) (json.RawMessage, error)
	LaunchManaged(context.Context, launcher.LaunchSpec, launcher.ManagedHandlers) (launcher.LaunchStart, error)
}

func (a *API) launcherForTask() (launcherTaskRunner, bool) {
	if a.launcherFactory != nil {
		return a.launcherFactory(a.workbenchRoot())
	}
	runner := launcher.NewRunner(a.workbenchRoot())
	return runner, runner.Available
}

func launcherEffectVersion(payload any, artifactVersion string) string {
	data, _ := json.Marshal(payload)
	return digestFields(data, []byte(artifactVersion))
}

// admitLauncherEffect writes the durable operation and optional session through
// this invocation's fence. Neither hub activation nor a process starts on error.
func (a *API) admitLauncherEffect(ctx context.Context, ex *task.Execution, version, packID, directory, versionID string, session *store.RunSessionRecord, recoveryOf ...string) error {
	if valueOrEmpty(ex.Task.PackID) != packID {
		return &task.TaskError{Code: "launcher_pack_scope_mismatch", Message: "启动器任务与整合包身份不一致"}
	}
	now := a.nowMillis()
	rec := store.LauncherOperationRecord{TaskID: ex.Task.ID, Kind: string(ex.Task.Kind), PackID: packID,
		InputVersion: version, MinecraftDir: directory, VersionID: versionID, AdmittedAt: now, UpdatedAt: now}
	if session != nil {
		rec.SessionID = sql.NullString{String: session.ID, Valid: true}
	}
	// Resolve prior sessions before the fenced insert, and check again inside
	// the writer transaction to close the race between different launch tasks.
	if ctx.Err() == nil {
		if err := a.refreshOpenInstanceSessions(ctx, directory); err != nil && ctx.Err() == nil {
			return err
		}
	}
	err := a.commitRepo(ctx, func(ctx context.Context, repo *store.Repository) error {
		if _, err := repo.GetLauncherOperation(ctx, ex.Task.ID); err == nil {
			return store.ErrLauncherAlreadyAdmitted
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if err := checkOpenInstanceSession(ctx, repo, directory); err != nil {
			var conflict *DomainError
			if errors.As(err, &conflict) {
				return &task.TaskError{Code: conflict.Code, Message: conflict.Message}
			}
			return err
		}
		recoverTask := ""
		if len(recoveryOf) != 0 {
			recoverTask = recoveryOf[0]
		}
		if err := checkPendingInstall(ctx, repo, directory, packID, recoverTask, version); err != nil {
			var conflict *DomainError
			if errors.As(err, &conflict) {
				return &task.TaskError{Code: conflict.Code, Message: conflict.Message}
			}
			return err
		}
		if session != nil {
			if err := repo.CreateRunSession(ctx, *session); err != nil {
				return err
			}
		}
		return repo.AdmitLauncherOperation(ctx, rec)
	})
	if errors.Is(err, store.ErrLauncherAlreadyAdmitted) {
		return &task.TaskError{Code: "launcher_operation_recovery_required", Message: "上一次安装或启动已有执行记录，需要核对实际结果后再执行"}
	}
	return err
}

func (a *API) observeLauncherEffect(taskID, state string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.repo.ObserveLauncherOperation(ctx, taskID, state, a.nowMillis()); err != nil {
		// Retaining admitted is conservative: a missing completion proof never
		// permits replay. The operation can be reconciled after a restart.
		slog.Warn("launcher operation observation could not be recorded", "task_id", taskID, "state", state, "err", err)
	}
}

func (a *API) refreshOpenInstanceSessions(ctx context.Context, directory string) error {
	recs, err := a.repo.ListOpenRunSessions(ctx)
	if err != nil {
		return err
	}
	for _, rec := range recs {
		if sameInstanceDirectory(rec.MinecraftDir, directory) {
			if _, err := a.refreshRunSession(ctx, rec); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkOpenInstanceSession(ctx context.Context, repo *store.Repository, directory string) error {
	recs, err := repo.ListOpenRunSessions(ctx)
	if err != nil {
		return err
	}
	for _, rec := range recs {
		if !sameInstanceDirectory(rec.MinecraftDir, directory) {
			continue
		}
		if rec.Status == "lost" {
			return &DomainError{Status: 409, Code: "run_session_recovery_required", Message: "请在运行栏核对该实例的上一次游戏会话"}
		}
		return &DomainError{Status: 409, Code: "launcher_instance_running", Message: "此实例已有游戏会话，请先在运行栏查看或关闭游戏"}
	}
	return nil
}
