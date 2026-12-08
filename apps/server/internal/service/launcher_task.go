package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"mpackstation/internal/service/launcher"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

// LauncherInstallPayload is the task payload for KindLauncherInstall.
type LauncherInstallPayload struct {
	Version string `json:"version"`
	// PackID 只是发起上下文（哪个包要这个版本），安装本身按目录进行。
	PackID string `json:"pack_id,omitempty"`
	Loader string `json:"loader,omitempty"`
	// ArtifactID 是构建产物（kind='mrpack'）的 id：给了它就按整合包导入安装，
	// mc/loader 版本与模组清单来自包内 manifest，p.Version 可省略。
	// 只接受 id 而不接受路径，是为了让「装哪个包」可追溯到库里的记录，
	// 而不是让调用方拿任意文件系统路径当输入。
	ArtifactID    string `json:"artifact_id,omitempty"`
	LoaderVersion string `json:"loader_version,omitempty"`
	Mirror        string `json:"mirror,omitempty"`
	MinecraftDir  string `json:"minecraft_dir"`
	JavaPath      string `json:"java_path,omitempty"`
	// RecoveryOf is populated by RecoverLauncherInstall from a prior task.
	RecoveryOf string `json:"recovery_of,omitempty"`
}

// LauncherLaunchPayload is the task payload for KindLauncherLaunch.
type LauncherLaunchPayload struct {
	// Version 可以留空：留空时 SubmitLauncherLaunch 从 launcher_installs 解析该目录
	// 实际装出来的版本目录 ID（见 migrations/0022）。前端不再靠猜 mc 版本号。
	Version      string `json:"version,omitempty"`
	PackID       string `json:"pack_id,omitempty"`
	Username     string `json:"username"`
	AccountType  string `json:"account_type,omitempty"` // currently offline only
	MinecraftDir string `json:"minecraft_dir"`
	JavaPath     string `json:"java_path,omitempty"`
	// XmxMB / XmsMB 为 0 时由内存推荐算法兜底，不再「干脆不注入」——
	// 不注入的后果是 JVM 按物理内存 1/4 自取，在小内存机器上会被压得很低（G-014）。
	XmxMB int `json:"xmx_mb,omitempty"`
	XmsMB int `json:"xms_mb,omitempty"`
	// JvmArgs 额外 JVM 参数；为空时用内置的 G1 调优集（Aikar's flags 中等档）。
	// 显式给了就按调用方的来，便于排障时做 A/B。
	JvmArgs []string `json:"jvm_args,omitempty"`
	AIDebug bool     `json:"ai_debug,omitempty"`
}

// phaseToProgress maps a launcher phase to a rough progress percentage.
// The binary emits phase events only (no progress bar), so we map phases
// to a monotonic sequence for the task UI.
var phaseProgress = map[string]float64{
	"preparing":             5,
	"resolving_version":     15,
	"downloading_libraries": 40,
	"downloading_assets":    70,
	"installing_loader":     80,
	"verifying":             90,
	"authenticating":        30,
	"await_user":            35,
	"authenticated":         40,
	"launching":             95,
}

// HandleLauncherInstallTask installs a Minecraft version via mPackLauncher.
func (a *API) HandleLauncherInstallTask(ctx context.Context, ex *task.Execution) error {
	var p LauncherInstallPayload
	if err := json.Unmarshal(ex.Task.Payload, &p); err != nil {
		return &task.TaskError{Code: "bad_payload", Message: err.Error()}
	}
	if (p.Version == "" && p.ArtifactID == "") || p.MinecraftDir == "" {
		return &task.TaskError{Code: "bad_payload", Message: "version (or artifact_id) and minecraft_dir are required"}
	}

	runner, available := a.launcherForTask()
	if !available {
		return &task.TaskError{Code: "launcher_binary_missing", Message: "mpack-launcher 未安装，找不到二进制"}
	}
	// 按包安装：制品路径在任务开始时再查一次库，避免「入队后产物被删」时空转。
	var mrpackPath string
	var artifactVersion string
	if p.ArtifactID != "" {
		art, aerr := a.artifactForInstall(ctx, p)
		if aerr != nil {
			return &task.TaskError{Code: "install_artifact_unavailable", Message: aerr.Error()}
		}
		staged, err := a.stageLauncherArtifact(art.Path, art.SHA256, art.SizeBytes)
		if err != nil {
			if errors.Is(err, ErrArtifactMissing) {
				return &task.TaskError{Code: "install_artifact_changed", Message: "安装制品校验不匹配，请重新构建"}
			}
			return &task.TaskError{Code: "install_artifact_stage_failed", Message: "无法读取或暂存安装制品，请检查磁盘空间及文件权限"}
		}
		mrpackPath = staged
		defer func() {
			if err := os.Remove(staged); err != nil && !errors.Is(err, os.ErrNotExist) {
				slog.Warn("failed to remove staged installer artifact", "task_id", ex.Task.ID, "err", err)
			}
		}()
		artifactVersion = fmt.Sprintf("%s:%d", art.SHA256, art.SizeBytes)
	}
	// 安装会写 Minecraft 目录、拉 loader 与模组：这是不可逆副作用，必须凭提交
	// 授权执行，而不是看 ctx 还活着（B-14）。输入版本绑定制品路径/版本与目标目录，
	// 执行中任一被替换都会在提交时被拒。
	version := launcherInstallEffectVersion(p, artifactVersion)
	auth, cerr := ex.Authorize(ctx, task.Operation{
		Kind: task.KindLauncherInstall, PackID: ex.Task.PackID, Key: p.PackID,
	}, task.StatusRunning, version)
	if cerr != nil {
		return cerr
	}
	// 安装记录是这次安装唯一的权威落库事实：它必须在授权仍然成立的同一个
	// fenced 事务里写入。外部进程与磁盘写入发生在事务之外（B-14）。
	a = a.withFencedCommit(ex, auth, version)
	if cerr := a.admitLauncherEffect(ctx, ex, version, p.PackID, p.MinecraftDir, p.Version, nil, p.RecoveryOf); cerr != nil {
		return cerr
	}
	_ = ex.Progress(ctx, 2, "starting mpack-launcher install")

	// Heartbeat: downloads can be silent for tens of seconds.
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = ex.Progress(ctx, 50, "downloading…")
			}
		}
	}()

	onPhase := func(phase, message string) {
		if pct, ok := phaseProgress[phase]; ok {
			_ = ex.Progress(ctx, pct, message)
		} else {
			_ = ex.Progress(ctx, 50, message)
		}
	}
	var (
		installed json.RawMessage
		err       error
	)
	if mrpackPath != "" {
		installed, err = runner.InstallFromMrpack(ctx, mrpackPath, p.MinecraftDir, p.Mirror, p.JavaPath, onPhase)
	} else {
		installed, err = runner.Install(ctx, p.Version, p.MinecraftDir, p.Loader, p.LoaderVersion, p.Mirror, p.JavaPath, onPhase)
	}
	if err != nil {
		a.observeLauncherEffect(ex.Task.ID, "unknown")
		return &task.TaskError{Code: "install_failed", Message: err.Error()}
	}
	// 把内核返回的版本目录 ID 落到库里：启动要用它，而不是包的 mc_version。
	// 之前这里是 `_, err :=`，结果整包丢弃，「装完就能启动」在真实二进制上必然失败。
	versionID := installedVersionID(installed, "")
	if versionID == "" {
		a.observeLauncherEffect(ex.Task.ID, "unknown")
		return &task.TaskError{Code: "install_result_invalid", Message: "安装器未返回已安装版本，需恢复安装"}
	}
	if _, rerr := a.recordLauncherInstall(ctx, p, versionID, ex.Task.ID); rerr != nil {
		a.observeLauncherEffect(ex.Task.ID, "unknown")
		return &task.TaskError{Code: "install_record_failed", Message: rerr.Error()}
	}
	_ = ex.Progress(ctx, 100, "install complete")
	return ex.Succeed(ctx, fmt.Sprintf("version %s installed", versionID))
}

// artifactForInstall resolves the build artifact an install task must consume and
// checks it is actually an .mrpack of the requesting pack. 校验放在同步侧（提交时）
// 与异步侧各一次：提交时能拒掉「拿别人包的产物/拿 zip 老产物装」的请求。
func (a *API) artifactForInstall(ctx context.Context, p LauncherInstallPayload) (store.ArtifactRecord, error) {
	if a.repo == nil {
		return store.ArtifactRecord{}, &DomainError{Status: 503, Code: "database_unavailable", Message: "repository not configured"}
	}
	art, err := a.repo.GetArtifact(ctx, p.ArtifactID)
	if err != nil {
		return store.ArtifactRecord{}, &DomainError{Status: 404, Code: "artifact_not_found",
			Message: fmt.Sprintf("构建产物不存在: %s", p.ArtifactID), Wrapped: err}
	}
	if art.Kind != "mrpack" {
		return store.ArtifactRecord{}, &DomainError{Status: 422, Code: "install_artifact_not_mrpack",
			Message: fmt.Sprintf("该产物不是 .mrpack（kind=%s），不能按整合包导入安装", art.Kind)}
	}
	if art.Status != "ready" {
		return store.ArtifactRecord{}, &DomainError{Status: 409, Code: "install_artifact_not_ready",
			Message: "构建产物状态不是 ready: " + art.Status}
	}
	if p.PackID != "" && art.PackID != p.PackID {
		return store.ArtifactRecord{}, &DomainError{Status: 409, Code: "install_artifact_pack_mismatch",
			Message: fmt.Sprintf("产物属于包 %s，不属于请求里的包 %s", art.PackID, p.PackID)}
	}
	if strings.TrimSpace(art.Path) == "" {
		return store.ArtifactRecord{}, &DomainError{Status: 422, Code: "install_artifact_path_missing",
			Message: "构建产物没有落盘路径记录"}
	}
	if _, statErr := os.Stat(art.Path); statErr != nil {
		return store.ArtifactRecord{}, &DomainError{Status: 409, Code: "install_artifact_file_missing",
			Message: "产物文件不在磁盘上: " + art.Path, Wrapped: statErr}
	}
	return art, nil
}

// installedVersionID reads the version_id field of the kernel result, falling
// back to the requested MC version when a kernel (or protocol stub) omits it.
func installedVersionID(result json.RawMessage, fallback string) string {
	var data struct {
		VersionID string `json:"version_id"`
	}
	if len(result) > 0 {
		_ = json.Unmarshal(result, &data)
	}
	if strings.TrimSpace(data.VersionID) != "" {
		return data.VersionID
	}
	return fallback
}

func (a *API) recordLauncherInstall(ctx context.Context, p LauncherInstallPayload, versionID, taskID string) (store.LauncherInstallRecord, error) {
	rec := store.LauncherInstallRecord{
		ID: newID("linstall"), MinecraftDir: p.MinecraftDir, VersionID: versionID,
		Loader: p.Loader, MCVersion: p.Version, TaskID: taskID, InstalledAt: a.nowMillis(),
	}
	if p.PackID != "" {
		rec.PackID = sql.NullString{String: p.PackID, Valid: true}
	}
	if a.repo == nil {
		return rec, nil
	}
	err := a.commitRepo(ctx, func(ctx context.Context, repo *store.Repository) error {
		var rerr error
		rec, rerr = repo.RecordLauncherInstall(ctx, rec)
		if rerr != nil {
			return rerr
		}
		if p.PackID != "" {
			pack, err := repo.GetPack(ctx, p.PackID)
			if err != nil {
				return err
			}
			if pack.InstanceDir == "" {
				if err := repo.SetPackInstanceDir(ctx, p.PackID, p.MinecraftDir); err != nil {
					return err
				}
			}
		}
		if p.RecoveryOf != "" {
			operation, err := repo.GetLauncherOperation(ctx, taskID)
			if err != nil {
				return err
			}
			prior, err := repo.ListPendingLauncherInstalls(ctx)
			if err != nil {
				return err
			}
			for _, item := range prior {
				if item.TaskID != taskID && item.PackID == p.PackID && item.InputVersion == operation.InputVersion && sameInstanceDirectory(item.MinecraftDir, p.MinecraftDir) {
					if err := repo.ObserveLauncherOperation(ctx, item.TaskID, "succeeded", a.nowMillis()); err != nil {
						return err
					}
				}
			}
		}
		return repo.ObserveLauncherOperation(ctx, taskID, "succeeded", a.nowMillis())
	})
	return rec, err
}

// HandleLauncherLaunchTask launches Minecraft via mPackLauncher.
func (a *API) HandleLauncherLaunchTask(ctx context.Context, ex *task.Execution) error {
	var p LauncherLaunchPayload
	if err := json.Unmarshal(ex.Task.Payload, &p); err != nil {
		return &task.TaskError{Code: "bad_payload", Message: err.Error()}
	}
	if p.Version == "" || p.Username == "" || p.MinecraftDir == "" {
		return &task.TaskError{Code: "bad_payload", Message: "version, username and minecraft_dir are required"}
	}
	if p.AccountType != "" && p.AccountType != "offline" {
		return &task.TaskError{Code: "launcher_account_unsupported", Message: "当前启动路径只支持 offline 账号"}
	}

	runner, available := a.launcherForTask()
	if !available {
		return &task.TaskError{Code: "launcher_binary_missing", Message: "mpack-launcher 未安装，找不到二进制"}
	}
	_ = ex.Progress(ctx, 10, "starting mpack-launcher launch")

	// 内存与 JVM 调优：调用方没给值时用推荐算法兜底，并把决策依据写进任务日志。
	// 放在心跳之前，免得这条记录立刻被心跳的「launching…」冲掉。
	plan := launcher.PlanForVersion(p.MinecraftDir, p.Version)
	if p.XmxMB <= 0 {
		p.XmxMB = int(plan.RecommendedMB)
	}
	// 显式传了超过硬件安全上限的值也收敛掉：那个值会让系统换页，比堆小更卡。
	// 只在内存探测成功时这么做 —— 探测失败时 ceiling 是保守假设，不该拿它压制调用方。
	if plan.TotalMB > 0 && uint64(p.XmxMB) > plan.CeilingMB {
		_ = ex.Progress(ctx, 20, fmt.Sprintf(
			"请求的 -Xmx%dM 超过本机安全上限 %dM，已收敛到上限", p.XmxMB, plan.CeilingMB))
		p.XmxMB = int(plan.CeilingMB)
	}
	if p.XmsMB <= 0 {
		p.XmsMB = int(plan.XmsMB)
	}
	if len(p.JvmArgs) == 0 {
		p.JvmArgs = plan.JvmArgs
	}
	_ = ex.Progress(ctx, 20, fmt.Sprintf(
		"内存 -Xms%dM / -Xmx%dM（%d 个模组，物理内存 %.1fG，区间 %d–%dM）",
		p.XmsMB, p.XmxMB, plan.ModCount,
		float64(plan.TotalMB)/1024, plan.MinMB, plan.MaxMB))
	// 启动决策进日志（B1）：出问题时「用了多少内存、怎么算出来的」
	// 必须能在日志里查到，而不是只在任务的 task_events 里。
	slog.Info("launch memory plan decided",
		"task_id", ex.Task.ID, "dir", p.MinecraftDir, "version", p.Version,
		"xms_mb", p.XmsMB, "xmx_mb", p.XmxMB, "mods", plan.ModCount,
		"total_mb", plan.TotalMB, "min_mb", plan.MinMB, "max_mb", plan.MaxMB,
		"ceiling_mb", plan.CeilingMB, "jvm_args", len(p.JvmArgs))
	for _, note := range plan.Notes {
		_ = ex.Progress(ctx, 20, "内存建议: "+note)
		slog.Info("launch memory note", "task_id", ex.Task.ID, "note", note)
	}
	// The resolved launch parameters, operation and starting session share one
	// fenced admission. A task retry cannot create a second launch/session.
	version := launcherEffectVersion(p, "")
	auth, cerr := ex.Authorize(ctx, task.Operation{
		Kind: task.KindLauncherLaunch, PackID: ex.Task.PackID, Key: p.PackID,
	}, task.StatusRunning, version)
	if cerr != nil {
		return cerr
	}
	a = a.withFencedCommit(ex, auth, version)
	sessionID := newID("rs")
	session := store.RunSessionRecord{ID: sessionID, PackID: p.PackID,
		MinecraftDir: p.MinecraftDir, VersionID: p.Version, Status: "starting", StartedAt: a.nowMillis()}
	if err := a.admitLauncherEffect(ctx, ex, version, p.PackID, p.MinecraftDir, p.Version, &session); err != nil {
		return err
	}
	a.RunSessions().StartSession(sessionID)
	a.RunSessions().note(sessionID, fmt.Sprintf("启动 %s（%s）-Xms%dM/-Xmx%dM", p.Version, p.MinecraftDir, p.XmsMB, p.XmxMB))

	// 心跳：租约只有 30s，而断租的后果不是「重试一次」而是**再启动一个游戏进程**
	// （Recover 会把过期的 running 任务重新排队，见 task.Queue.Recover）。
	// 这条路上任何一次停顿都不该换来第二个游戏窗口，所以和 install 一样续租。
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = ex.Progress(ctx, 95, "launching…")
			}
		}
	}()

	hub := a.RunSessions()
	start, err := runner.LaunchManaged(ctx, launcher.LaunchSpec{
		Version:      p.Version,
		MinecraftDir: p.MinecraftDir,
		Username:     p.Username,
		JavaPath:     p.JavaPath,
		XmxMB:        p.XmxMB,
		XmsMB:        p.XmsMB,
		JVMArgs:      p.JvmArgs,
		AIDebug:      p.AIDebug,
		IdentityFile: hub.identityPath(sessionID),
	}, launcher.ManagedHandlers{
		OnPhase: func(phase, message string) {
			if pct, ok := phaseProgress[phase]; ok {
				_ = ex.Progress(ctx, pct, message)
			}
			if sessionID != "" {
				hub.note(sessionID, message)
			}
		},
		OnLog: func(stream, line string) {
			if sessionID == "" {
				return
			}
			hub.Append(sessionID, RunSessionLine{
				At:     a.nowMillis(),
				Stream: stream,
				Level:  parseMinecraftLevel(line),
				Text:   line,
			})
		},
		OnExit: func(code int) {
			// 任务这时多半已经结束了，所以用 Background：退出码属于会话，不属于任务。
			if sessionID == "" {
				return
			}
			hub.note(sessionID, fmt.Sprintf("游戏已退出，code=%d", code))
			if ferr := a.FinishRunSession(context.Background(), sessionID, code, ""); ferr != nil {
				slog.Warn("run session finish failed", "session", sessionID, "err", ferr.Error())
			}
			slog.Info("game exited", "session", sessionID, "exit_code", code)
		},
		OnLost: func(pid int, cause error) {
			if sessionID == "" {
				return
			}
			message := "launcher observer ended without a game exit event"
			if cause != nil {
				message = cause.Error()
			}
			hub.note(sessionID, "运行状态未知："+message)
			if lerr := a.MarkRunSessionLost(context.Background(), sessionID, pid, message); lerr != nil {
				slog.Warn("run session mark lost failed", "session", sessionID, "pid", pid, "err", lerr.Error())
			}
			slog.Warn("game exit was not observed", "session", sessionID, "pid", pid, "reason", message)
		},
	})
	if err != nil {
		a.observeLauncherEffect(ex.Task.ID, "unknown")
		slog.Error("launch failed", "task_id", ex.Task.ID, "dir", p.MinecraftDir,
			"version", p.Version, "xmx_mb", p.XmxMB, "err", err.Error())
		var rejected *launcher.LaunchRejected
		if errors.As(err, &rejected) {
			now := a.nowMillis()
			_, _ = a.repo.TransitionRunSessionStatus(context.Background(), sessionID, []string{"starting"}, "failed", 0, nil, &now, err.Error())
			hub.CloseSession(sessionID)
		} else {
			_ = a.MarkRunSessionLost(context.Background(), sessionID, 0, err.Error())
		}
		return &task.TaskError{Code: "launch_failed", Message: err.Error()}
	}

	if sessionID != "" {
		a.observeLauncherEffect(ex.Task.ID, "started")
		if merr := a.MarkRunSessionRunning(context.Background(), sessionID, start.PID); merr != nil {
			slog.Warn("run session mark running failed", "session", sessionID, "err", merr.Error())
		}
	}
	// B4：这次真跑起来的目录就是答案，落到包上，下次打开面板不用再推导。
	a.bindInstanceDirIfAbsent(context.Background(), p.PackID, p.MinecraftDir)
	slog.Info("game launched", "task_id", ex.Task.ID, "dir", p.MinecraftDir,
		"version", p.Version, "pid", start.PID, "session", sessionID, "xmx_mb", p.XmxMB)
	message := fmt.Sprintf("game launched (pid %d)", start.PID)
	if start.DebugSessionID != "" {
		message += " · AI debug session " + start.DebugSessionID
		if sessionID != "" {
			hub.note(sessionID, message)
		}
	}
	_ = ex.Progress(ctx, 100, message)
	return ex.Succeed(ctx, message)
}

// LauncherMemoryPlan 返回「这台机器 + 这个实例」的堆推荐方案。
//
// 只读探测，没有副作用，可以随便调。前端在启动前拿它来展示合理区间，
// 而不是让用户拍脑袋填一个数。
func (a *API) LauncherMemoryPlan(_ context.Context, minecraftDir, version string) (launcher.MemoryPlan, error) {
	if strings.TrimSpace(minecraftDir) == "" {
		return launcher.MemoryPlan{}, &DomainError{Status: 400, Code: "invalid_argument",
			Message: "minecraftDir is required"}
	}
	return launcher.PlanForVersion(minecraftDir, version), nil
}

// launcherPreflight is the synchronous gate in front of both launcher submits.
// The worker validated the payload long after the API had already answered 202,
// so a mistyped request looked accepted and only surfaced later as a failed
// task; and when no mpack-launcher binary exists every task died on
// "fork/exec …: no such file or directory". Refuse those up front instead of
// queueing work that cannot succeed.
func (a *API) launcherPreflight(minecraftDir string) error {
	if strings.TrimSpace(minecraftDir) == "" {
		return &DomainError{Status: 400, Code: "invalid_argument", Message: "minecraft_dir is required"}
	}
	if !launcher.NewRunner(a.workbenchRoot()).Available {
		return &DomainError{Status: 503, Code: "launcher_binary_missing",
			Message: "mpack-launcher 未安装:设置 MPACK_LAUNCHER_BIN 或把二进制放到 <workbench>/.tools/launcher/"}
	}
	return nil
}

// SubmitLauncherInstall queues a launcher install task.
func (a *API) SubmitLauncherInstall(ctx context.Context, p LauncherInstallPayload) (*task.Task, bool, error) {
	if p.RecoveryOf != "" {
		return nil, false, &DomainError{Status: 400, Code: "invalid_argument", Message: "请通过恢复安装入口继续安装"}
	}
	return a.submitLauncherInstall(ctx, p)
}

func (a *API) submitLauncherInstall(ctx context.Context, p LauncherInstallPayload) (*task.Task, bool, error) {
	if a.queue == nil {
		return nil, false, &DomainError{Status: 503, Code: "task_queue_unavailable", Message: "task queue not configured"}
	}
	p.MinecraftDir = strings.TrimSpace(p.MinecraftDir)
	if err := a.launcherPreflight(p.MinecraftDir); err != nil {
		return nil, false, err
	}
	if err := a.refreshOpenInstanceSessions(ctx, p.MinecraftDir); err != nil {
		return nil, false, err
	}
	if err := checkOpenInstanceSession(ctx, a.repo, p.MinecraftDir); err != nil {
		return nil, false, err
	}
	if p.RecoveryOf == "" {
		if err := checkPendingInstall(ctx, a.repo, p.MinecraftDir, p.PackID, "", ""); err != nil {
			return nil, false, err
		}
	}
	if strings.TrimSpace(p.Version) == "" && strings.TrimSpace(p.ArtifactID) == "" {
		return nil, false, &DomainError{Status: 400, Code: "invalid_argument",
			Message: "version 与 artifact_id 至少要有一个（后者走整合包导入）"}
	}
	if strings.TrimSpace(p.ArtifactID) != "" {
		if _, err := a.artifactForInstall(ctx, p); err != nil {
			return nil, false, err
		}
		// 按包安装时 mc 版本以 manifest 为准；这里补上包的版本只为让任务标题可读。
		if strings.TrimSpace(p.Version) == "" && strings.TrimSpace(p.PackID) != "" && a.repo != nil {
			if rec, err := a.repo.GetPack(ctx, p.PackID); err == nil {
				p.Version = rec.MCVersion
			}
		}
	}
	idempotencyKey := ""
	if p.RecoveryOf != "" {
		idempotencyKey = "launcher-install-recovery:" + p.RecoveryOf
	}
	payload, _ := json.Marshal(p)
	t, reused, err := a.queue.Submit(ctx, task.SubmitRequest{
		// PackID is part of the operation identity, not decoration: pack
		// deletion and other guards only see work that names its pack (R-11).
		PackID:         strPtr(p.PackID),
		Kind:           task.KindLauncherInstall,
		Title:          fmt.Sprintf("Install Minecraft %s", p.Version),
		Payload:        json.RawMessage(payload),
		MaxAttempts:    1,
		IdempotencyKey: idempotencyKey,
	})
	if err == nil && !reused {
		// C4：动作发起留痕。装没装过、什么时候装过，回看时能查到。
		a.noteAction(ctx, p.PackID, "install",
			fmt.Sprintf("安装游戏文件 %s → %s", p.Version, p.MinecraftDir),
			map[string]any{"version": p.Version, "dir": p.MinecraftDir}, "")
	}
	return t, reused, err
}

// SubmitLauncherLaunch queues a launcher launch task.
func (a *API) SubmitLauncherLaunch(ctx context.Context, p LauncherLaunchPayload) (*task.Task, bool, error) {
	if a.queue == nil {
		return nil, false, &DomainError{Status: 503, Code: "task_queue_unavailable", Message: "task queue not configured"}
	}
	p.MinecraftDir = strings.TrimSpace(p.MinecraftDir)
	if err := a.launcherPreflight(p.MinecraftDir); err != nil {
		return nil, false, err
	}
	if err := a.refreshOpenInstanceSessions(ctx, p.MinecraftDir); err != nil {
		return nil, false, err
	}
	if err := checkOpenInstanceSession(ctx, a.repo, p.MinecraftDir); err != nil {
		return nil, false, err
	}
	if err := checkPendingInstall(ctx, a.repo, p.MinecraftDir, p.PackID, "", ""); err != nil {
		return nil, false, err
	}
	if strings.TrimSpace(p.Username) == "" {
		return nil, false, &DomainError{Status: 400, Code: "invalid_argument", Message: "username is required to launch"}
	}
	if p.AccountType != "" && p.AccountType != "offline" {
		return nil, false, &DomainError{Status: 422, Code: "launcher_account_unsupported",
			Message: "当前启动路径只支持 offline 账号"}
	}
	if err := a.resolveLaunchVersion(ctx, &p); err != nil {
		return nil, false, err
	}
	payload, _ := json.Marshal(p)
	t, _, err := a.queue.Submit(ctx, task.SubmitRequest{
		// PackID keeps the launch visible to pack-scoped guards such as the
		// active-task check performed before deleting a pack (R-11).
		PackID:      strPtr(p.PackID),
		Kind:        task.KindLauncherLaunch,
		Title:       fmt.Sprintf("Launch Minecraft %s", p.Version),
		Payload:     json.RawMessage(payload),
		MaxAttempts: 1,
	})
	if err == nil {
		a.noteAction(ctx, p.PackID, "launch",
			fmt.Sprintf("启动游戏 %s（%s）", p.Version, p.Username),
			map[string]any{"version": p.Version, "dir": p.MinecraftDir}, "")
	}
	return t, false, err
}

// resolveLaunchVersion turns an omitted launch version into the version the
// kernel actually installed into that directory. 入队前就定下来，任务载荷里
// 永远是具体版本目录 ID —— 任务是可复现的。
func (a *API) resolveLaunchVersion(ctx context.Context, p *LauncherLaunchPayload) error {
	if strings.TrimSpace(p.Version) != "" {
		return nil
	}
	if a.repo == nil {
		return &DomainError{Status: 503, Code: "database_unavailable", Message: "repository not configured"}
	}
	rec, err := a.repo.LatestLauncherInstall(ctx, p.PackID, p.MinecraftDir)
	if err == nil {
		p.Version = rec.VersionID
		return nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	// Imported or manually bound instances may never have used our installer.
	if p.PackID != "" {
		target, err := a.PackRunTargetForDirectory(ctx, p.PackID, p.MinecraftDir)
		if err != nil {
			return err
		}
		if target.Install != nil {
			p.Version = target.Install.VersionID
			return nil
		}
		if target.InstalledVersionID != "" {
			p.Version = target.InstalledVersionID
			return nil
		}
	}
	return &DomainError{Status: 409, Code: "launcher_not_installed",
		Message: "该目录里没有可启动的 Minecraft 版本，请先安装游戏文件"}
}

// launcherInputVersion 指纹化启动器操作的输入：版本、制品、制品落盘路径与实例
// 目录。执行中被换掉其中任一项，提交授权就不再描述即将执行的副作用（B-14）。
// 分隔符拼接会被字段值里的 `|` 构造出同形版本号（"a|b"+"c" 与 "a"+"b|c"），
// 所以这里同样按长度前缀摘要。
func launcherInputVersion(version, artifactID, artifactPath, minecraftDir string) string {
	return digestFields([]byte(version), []byte(artifactID), []byte(artifactPath), []byte(minecraftDir))
}

// sameInstanceDirectory also recognizes symlink/junction aliases to an existing instance.
func sameInstanceDirectory(first, second string) bool {
	firstPath, firstErr := filepath.Abs(first)
	secondPath, secondErr := filepath.Abs(second)
	if firstErr == nil && secondErr == nil {
		if firstPath == secondPath {
			return true
		}
		if runtime.GOOS == "windows" && strings.EqualFold(firstPath, secondPath) {
			return true
		}
	}
	a, aerr := os.Stat(first)
	b, berr := os.Stat(second)
	return aerr == nil && berr == nil && os.SameFile(a, b)
}
