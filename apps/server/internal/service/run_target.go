package service

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"mpackstation/internal/config"
	"mpackstation/internal/service/launcher"
)

// PackRunTarget is the API DTO for "这个包该在哪个目录跑、拿什么装"。
//
// 用户口径（2026-10-06）：选了项目就应该有目录，不该让玩家手填路径。
// 运行面板打开时先问这个端点，把目录、安装记录、可装产物一次拿齐。
type PackRunTarget struct {
	MinecraftDir string           `json:"minecraftDir"`
	Source       string           `json:"source"` // bound | install | project | default | selected
	Install      *LauncherInstall `json:"install,omitempty"`
	// ArtifactID 是该包最新的 ready mrpack 构建产物。没有安装记录时，
	// 「安装游戏文件」带它走整合包导入安装（LauncherInstallPayload.ArtifactID），
	// mc/loader 版本与模组清单都来自包内 manifest，玩家全程不用碰版本号。
	ArtifactID string `json:"artifactId,omitempty"`
	// 没有产物、也没有安装记录时的第三条路：按包自身的 mc/loader 直接装
	// （内核 `install --mc --loader --loader-version`）。用户口径是「让游戏能起
	// 起来」——空产物列表不该让「安装」按钮永远点不动（2026-10-06 实测）。
	MCVersion     string `json:"mcVersion"`
	Loader        string `json:"loader"`
	LoaderVersion string `json:"loaderVersion"`
	// LauncherReady=false 表示服务端找不到 mpack-launcher 内核，安装/启动
	// 必失败。前端据此给明确提示，而不是让用户点了之后等一个 500。
	LauncherReady bool   `json:"launcherReady"`
	LauncherPath  string `json:"launcherPath,omitempty"`
	// InstalledVersionID 是实例目录 versions/ 里实际存在的版本目录名
	// （如 neoforge-21.1.247）。项目实例是用户自己在外面装好的，库里没有
	// launcher_installs 记录，但启动/修复都需要这个 ID（O2：不能拿包的
	// mc_version 去撞）。
	InstalledVersionID   string `json:"installedVersionId,omitempty"`
	InstallPending       bool   `json:"installPending,omitempty"`
	RecoverInstallTaskID string `json:"recoverInstallTaskId,omitempty"`
}

// PackRunTarget 解析顺序：
//  1. 该包最近一条安装记录，且目录在磁盘上仍存在 —— 包改名/目录被删后的死记录
//     直接跳过，不把用户带进一个不存在的路径；
//  2. 项目实例目录 <项目根>/<包目录名>，只要它真的像一个实例（有 versions/ 或
//     mods/）就用它。用户口径（2026-10-06）：「我选了项目，这个项目它不就有目录
//     了吗」—— 整合包项目在导入时就是这个布局，实例早就装好了，不该再让玩家
//     换个地方重装一遍（实测漏了这一档，导致从一个空目录从零下载 900MB）；
//  3. 兜底 <dataDir>/instances/<包名清洗>：真的全新、哪都没有时的安装落点。
func (a *API) PackRunTarget(ctx context.Context, packID string) (*PackRunTarget, error) {
	return a.PackRunTargetForDirectory(ctx, packID, "")
}

// PackRunTargetForDirectory probes an explicitly selected instance without
// changing the pack's persistent binding.
func (a *API) PackRunTargetForDirectory(ctx context.Context, packID, directory string) (*PackRunTarget, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	packID = strings.TrimSpace(packID)
	if packID == "" {
		return nil, &DomainError{Status: 400, Code: "bad_request", Message: "packId is required"}
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		if IsNotFound(err) {
			return nil, NotFoundError("pack_not_found", "pack not found")
		}
		return nil, err
	}
	out := &PackRunTarget{
		MCVersion:     pack.MCVersion,
		Loader:        pack.Loader,
		LoaderVersion: pack.LoaderVersion,
	}
	if runner := launcher.NewRunner(a.workbenchRoot()); runner.Available {
		out.LauncherReady = true
		out.LauncherPath = runner.BinPath
	} else {
		out.LauncherPath = runner.BinPath
	}
	// 第 0 档（B4 收口）：包自己绑定的实例目录。这是唯一跨机器、跨数据目录
	// 稳定的答案 —— 推导链换个环境就会算出另一个目录，绑定不会。
	if dir := strings.TrimSpace(pack.InstanceDir); dir != "" {
		if st, statErr := os.Stat(dir); statErr == nil && st.IsDir() {
			out.MinecraftDir = dir
			out.Source = "bound"
			out.InstalledVersionID = instanceVersionID(dir, pack.Loader)
		}
	}
	installs, err := a.ListLauncherInstalls(ctx, packID, "")
	if err != nil {
		return nil, err
	}
	for i := range installs {
		if out.MinecraftDir != "" {
			break // 绑定优先：已有答案就不再被推导覆盖
		}
		dir := installs[i].MinecraftDir
		if dir == "" {
			continue
		}
		if st, statErr := os.Stat(dir); statErr != nil || !st.IsDir() {
			continue
		}
		out.MinecraftDir = dir
		out.Source = "install"
		out.Install = &installs[i]
		break
	}
	if out.MinecraftDir == "" {
		// 第 2 档：项目实例目录（导入整合包时的既定布局）。
		if root, rerr := config.ResolveProjectRoot(); rerr == nil && root != "" {
			candidate := filepath.Join(root, config.SanitizeDirName(pack.Name))
			if isMinecraftInstance(candidate) {
				out.MinecraftDir = candidate
				out.Source = "project"
				out.InstalledVersionID = instanceVersionID(candidate, pack.Loader)
			}
		}
	}
	if out.MinecraftDir == "" {
		out.MinecraftDir = filepath.Join(a.dataDir, "instances", config.SanitizeDirName(pack.Name))
		out.Source = "default"
	}
	if directory = strings.TrimSpace(directory); directory != "" {
		if !sameInstanceDirectory(directory, out.MinecraftDir) {
			out.Source = "selected"
			out.Install = nil
			out.InstalledVersionID = instanceVersionID(directory, pack.Loader)
		}
		out.MinecraftDir = directory
	}
	if out.Install == nil {
		for i := range installs {
			if sameInstanceDirectory(installs[i].MinecraftDir, out.MinecraftDir) {
				out.Install = &installs[i]
				break
			}
		}
	}
	arts, err := a.repo.ListArtifacts(ctx, packID, "")
	if err != nil {
		return nil, err
	}
	for _, art := range arts {
		if art.Kind == "mrpack" && art.Status == "ready" {
			out.ArtifactID = art.ID
			break
		}
	}
	if err := a.addInstallRecovery(ctx, packID, out); err != nil {
		return nil, err
	}
	return out, nil
}

// BindPackInstanceDir 固化「这个包跑在哪个目录」（B4）。
//
// 只在目录真实存在时才写：把绑定指向一个还不存在的路径，等于让用户下次打开
// 面板时对着空目录发呆。安装任务建好目录之后会再调一次。
func (a *API) BindPackInstanceDir(ctx context.Context, packID, dir string) (*PackRunTarget, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	packID = strings.TrimSpace(packID)
	dir = strings.TrimSpace(dir)
	if packID == "" || dir == "" {
		return nil, &DomainError{Status: 400, Code: "bad_request", Message: "packId and minecraftDir are required"}
	}
	if _, err := a.repo.GetPack(ctx, packID); err != nil {
		if IsNotFound(err) {
			return nil, NotFoundError("pack_not_found", "pack not found")
		}
		return nil, err
	}
	if err := a.repo.SetPackInstanceDir(ctx, packID, dir); err != nil {
		return nil, err
	}
	return a.PackRunTarget(ctx, packID)
}

// bindInstanceDirIfAbsent 是安装/启动成功后的自动绑定：把这次真跑起来的目录记到
// 包上，下次不用再推导。已经绑定过就不动 —— 用户可能故意绑了别的目录。
func (a *API) bindInstanceDirIfAbsent(ctx context.Context, packID, dir string) {
	packID = strings.TrimSpace(packID)
	dir = strings.TrimSpace(dir)
	if packID == "" || dir == "" || a.repo == nil {
		return
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return
	}
	if pack, err := a.repo.GetPack(ctx, packID); err == nil && strings.TrimSpace(pack.InstanceDir) != "" {
		return
	}
	if err := a.repo.SetPackInstanceDir(ctx, packID, dir); err != nil {
		slog.Warn("bind instance dir failed", "pack_id", packID, "dir", dir, "err", err.Error())
	}
}

// isMinecraftInstance 判断一个目录是不是真的游戏实例：有 versions/ 或 mods/ 才算。
// 只存在一个空目录不算 —— 否则包改名后留下的同名空壳会把运行目标带进死胡同。
func isMinecraftInstance(dir string) bool {
	for _, sub := range []string{"versions", "mods"} {
		if fi, err := os.Stat(filepath.Join(dir, sub)); err == nil && fi.IsDir() {
			return true
		}
	}
	return false
}

// instanceVersionID 在实例的 versions/ 里找启动要用的版本目录名，优先带本包
// 加载器前缀的那一个（如 neoforge-21.1.247）。找不到就返回空串，让启动任务
// 按目录自行解析（LauncherLaunchPayload.Version 允许为空）。
func instanceVersionID(dir, loader string) string {
	entries, err := os.ReadDir(filepath.Join(dir, "versions"))
	if err != nil {
		return ""
	}
	var fallback string
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() {
			continue
		}
		profile, err := os.Stat(filepath.Join(dir, "versions", name, name+".json"))
		if err != nil || !profile.Mode().IsRegular() {
			continue
		}
		if loader != "" && (strings.HasPrefix(strings.ToLower(name), strings.ToLower(loader)+"-") || (loader == "forge" && strings.Contains(strings.ToLower(name), "-forge-"))) {
			return name
		}
		if fallback == "" && (loader == "" || loader == "vanilla") {
			fallback = name
		}
	}
	return fallback
}
