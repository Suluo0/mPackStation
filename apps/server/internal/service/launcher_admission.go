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
func (a *API) admitLauncherEffect(ctx context.Context, ex *task.Execution, version, packID, directory, versionID string, session *store.RunSessionRecord) error {
	if valueOrEmpty(ex.Task.PackID) != packID {
		return &task.TaskError{Code: "launcher_pack_scope_mismatch", Message: "启动器任务与整合包身份不一致"}
	}
	now := a.nowMillis()
	rec := store.LauncherOperationRecord{TaskID: ex.Task.ID, Kind: string(ex.Task.Kind), PackID: packID,
		InputVersion: version, MinecraftDir: directory, VersionID: versionID, AdmittedAt: now, UpdatedAt: now}
	if session != nil {
		rec.SessionID = sql.NullString{String: session.ID, Valid: true}
	}
	err := a.commitRepo(ctx, func(ctx context.Context, repo *store.Repository) error {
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
