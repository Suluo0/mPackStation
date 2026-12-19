package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"mpackstation/internal/platform"
)

/* B7 Git 版本跟踪（形态对标 IDEA）。

   用户口径（2026-10-06）：「和 IDEA 那种比较像」；只跟踪清单与自建内容，
   模组视为依赖不跟踪；**不再自建版本** —— 用 git 提交历史替代 pack_versions。

   两个硬前提（方案 §5.3，本次一并落地）：
     1. 包的状态以前全在 SQLite 里，git 没有可跟踪的对象 —— 所以先物化成文件
        （B7a）：<实例目录>/pack-log.json + <实例目录>/content/**.json；
     2. 自建内容存在 content_documents 表里，不是文件 —— 一并物化到 content/。

   实现：shell out 到系统 git CLI（不引第三方库）。本机 git 可用，
   `git status --porcelain` / `git log` 的输出格式稳定，够撑起 IDEA 式的
   「改动可勾选、提交可写说明、历史可回溯」。 */

// VCSGitignore 是实例仓库的默认忽略表。
//
// 模组 = node_modules（依赖，不跟踪）；versions/ 是内核下载来的，几百 MB 且可从
// 清单重建；logs/ crash-reports/ 是运行产物。这些进仓库只会让 git 变慢、
// 让 diff 变脏。
const VCSGitignore = `# mPackStation 实例仓库：只跟踪清单与自建内容。
# 模组 = node_modules（依赖，不跟踪，装回靠 pack-log.json）
mods/
resourcepacks/
shaderpacks/
# 启动器内核下载的游戏文件，可从版本清单重建
versions/
libraries/
assets/
# 启动器的安装记录、锁与下载缓存，限定在实例根目录
/.mpack-install/
/.mpack-launcher.lock
/cache/*-installer.jar
/*-installer.jar.log
# 运行时产物
logs/
crash-reports/
saves/
# 本地缓存与临时文件
*.tmp
.cache/
.mpackstation/
`

// packLogFile 是物化出来的包清单文件名。
const packLogFile = "pack-log.json"

// PackLog 是物化到磁盘的包清单（git 真正要跟踪的东西）。
type PackLog struct {
	Format    int    `json:"format"`
	PackID    string `json:"packId"`
	Name      string `json:"name"`
	MCVersion string `json:"mcVersion"`
	Loader    string `json:"loader"`
	// LoaderVersion 与模组清单一起构成「这个包是什么」的完整答案。
	LoaderVersion string             `json:"loaderVersion"`
	GeneratedAt   int64              `json:"generatedAt,omitempty"`
	Mods          []PackLogMod       `json:"mods"`
	Assets        []PackLogAsset     `json:"assets"`
	Folders       *[]WorkbenchFolder `json:"folders,omitempty"`
}

// PackLogMod 是清单里的一条模组。只有身份与出处，没有字节。
type PackLogMod struct {
	ID              string `json:"id,omitempty"`
	ModID           string `json:"modId,omitempty"`
	SelectionID     string `json:"selectionId,omitempty"`
	Origin          string `json:"origin,omitempty"`
	Description     string `json:"description,omitempty"`
	MirrorSource    string `json:"mirrorSource,omitempty"`
	MirrorProjectID string `json:"mirrorProjectId,omitempty"`
	MirrorVersionID string `json:"mirrorVersionId,omitempty"`
	FileName        string `json:"fileName"`
	Source          string `json:"source"`
	ProjectID       string `json:"projectId,omitempty"`
	VersionID       string `json:"versionId,omitempty"`
	SHA1            string `json:"sha1,omitempty"`
	DisplayName     string `json:"displayName,omitempty"`
	Required        bool   `json:"required"`
	Status          string `json:"status"`
	Category        string `json:"category,omitempty"`
}

// VCSStatus 是「IDEA Commit 工具窗口」的那份数据：改动文件列表 + 分支 + 是否有仓库。
type VCSStatus struct {
	Available   bool        `json:"available"`
	Initialized bool        `json:"initialized"`
	Dir         string      `json:"dir"`
	Branch      string      `json:"branch"`
	Changes     []VCSChange `json:"changes"`
	// Materialized 说明物化产物是否写出来了（pack-log.json / content/）。
	// 没有物化就没有可跟踪对象，git 仓库是空的 —— 这一步是 B7 的前提。
	Materialized bool   `json:"materialized"`
	Error        string `json:"error,omitempty"`
}

// VCSChange 是一个改动文件。Status 用 porcelain 的两字符码（?? / M / A / D…）。
type VCSChange struct {
	Path    string `json:"path"`
	Status  string `json:"status"`
	OldPath string `json:"oldPath,omitempty"`
}

// VCSCommit 是一条提交历史（IDEA Git Log 工具窗口的每一行）。
type VCSCommit struct {
	Hash         string `json:"hash"`
	Author       string `json:"author"`
	Date         string `json:"date"`
	Message      string `json:"message"`
	ChangedFiles int    `json:"changedFiles"`
}

// vcsInstanceDir 解析包对应的实例目录：绑定优先，其次 run-target 的推导。
func (a *API) vcsInstanceDir(ctx context.Context, packID string) (string, error) {
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return "", err
	}
	if dir := strings.TrimSpace(pack.InstanceDir); dir != "" {
		if !filepath.IsAbs(dir) {
			return "", ErrInvalidArgument
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			return "", &DomainError{Status: 409, Code: "vcs_instance_missing", Message: "绑定的实例目录不可用"}
		}
		return filepath.Clean(dir), nil
	}
	target, err := a.PackRunTarget(ctx, packID)
	if err != nil {
		return "", err
	}
	return target.MinecraftDir, nil
}

// MaterializePack 把包状态物化成文件（B7a）：
//
//	<实例>/pack-log.json          模组清单（跟踪）
//	<实例>/content/<id>.json      自建内容（跟踪）
//	<实例>/.gitignore             排除 mods/ versions/ logs/ …
func (a *API) MaterializePack(ctx context.Context, packID string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	dir, err := a.vcsInstanceDir(ctx, packID)
	if err != nil {
		return "", err
	}
	if dir == "" {
		return "", &DomainError{Status: 400, Code: "no_instance_dir", Message: "这个包还没有实例目录"}
	}
	unlock := vcsLockDirectory(dir)
	defer unlock()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return "", err
	}
	if err := a.materializeVCSFiles(ctx, pack, dir); err != nil {
		return "", err
	}
	return dir, nil
}

// VCSStatus 返回改动列表。仓库不存在时 initialized=false，由前端引导「初始化」。
func (a *API) VCSStatus(ctx context.Context, packID string) (VCSStatus, error) {
	if err := a.ready(); err != nil {
		return VCSStatus{}, err
	}
	dir, err := a.MaterializePack(ctx, packID)
	if err != nil {
		return VCSStatus{}, err
	}
	out := VCSStatus{Available: true, Dir: dir, Materialized: true, Changes: []VCSChange{}}
	unlock := vcsLockDirectory(dir)
	defer unlock()
	if !platform.GitAvailable() {
		out.Available = false
		out.Error = "系统里没有 git：PATH 里找不到 git 可执行文件"
		return out, nil
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		out.Initialized = false
		return out, nil
	}
	out.Initialized = true
	if branch, err := runGit(dir, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		out.Branch = strings.TrimSpace(branch)
	}
	if err := vcsRequireRoot(dir); err != nil {
		return out, err
	}
	porcelain, err := runGit(dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		out.Error = err.Error()
		return out, nil
	}
	out.Changes, err = parseVCSStatus(porcelain)
	if err != nil {
		return out, err
	}
	return out, nil
}

// VCSInit 在实例目录里初始化仓库并做首次提交（B7b 的入口）。
func (a *API) VCSInit(ctx context.Context, packID string) (VCSStatus, error) {
	if err := a.ready(); err != nil {
		return VCSStatus{}, err
	}
	dir, err := a.MaterializePack(ctx, packID)
	if err != nil {
		return VCSStatus{}, err
	}
	err = func() error {
		unlock := vcsLockDirectory(dir)
		defer unlock()
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}
		if _, err := runGit(dir, "init"); err != nil {
			return err
		}
		// 仓库内提交要有身份；没配 user.email 时 git 会直接失败。
		if _, err := runGit(dir, "config", "user.name", "mPackStation"); err != nil {
			return err
		}
		if _, err := runGit(dir, "config", "user.email", "mpackstation@localhost"); err != nil {
			return err
		}
		paths, err := a.vcsInitialPaths(ctx, packID, dir)
		if err != nil {
			return err
		}
		if _, err := runGit(dir, append([]string{"--literal-pathspecs", "add", "--"}, paths...)...); err != nil {
			return err
		}
		if _, err := runGit(dir, "commit", "-m", "初始提交：包清单与自建内容"); err != nil {
			return err
		}
		return nil
	}()
	if err != nil {
		return VCSStatus{}, vcsRestoreError("vcs_init_failed", "初始化 Git 仓库失败", err)
	}
	return a.VCSStatus(ctx, packID)
}

// VCSCommitAll 提交指定文件（IDEA 的勾选 + Commit）。
// 必须显式选择文件；提交仅包含选择的工作区文件，不带入其他暂存内容。
func (a *API) VCSCommitAll(ctx context.Context, packID, message string, paths []string) (VCSStatus, error) {
	if err := a.ready(); err != nil {
		return VCSStatus{}, err
	}
	dir, err := a.vcsInstanceDir(ctx, packID)
	if err != nil {
		return VCSStatus{}, err
	}
	if strings.TrimSpace(message) == "" {
		return VCSStatus{}, &DomainError{Status: 400, Code: "vcs_message_required", Message: "提交说明不能为空"}
	}
	if len(paths) == 0 {
		return VCSStatus{}, &DomainError{Status: 400, Code: "vcs_paths_required", Message: "请勾选要提交的文件"}
	}
	err = func() error {
		unlock := vcsLockDirectory(dir)
		defer unlock()
		if err := vcsRequireRoot(dir); err != nil {
			return err
		}
		pack, err := a.repo.GetPack(ctx, packID)
		if err != nil {
			return err
		}
		// Export saves made since the last status read before resolving selection.
		// A conflict aborts before staging or committing any file.
		if err := a.materializeVCSFiles(ctx, pack, dir); err != nil {
			return err
		}
		paths, err = vcsSelectedPaths(dir, paths)
		if err != nil {
			return err
		}
		stagePaths, err := vcsStagingPaths(dir, paths)
		if err != nil {
			return err
		}
		if len(stagePaths) > 0 {
			if _, err := runGit(dir, append([]string{"--literal-pathspecs", "add", "-A", "--"}, stagePaths...)...); err != nil {
				return vcsRestoreError("vcs_stage_failed", "暂存所选文件失败", err)
			}
		}
		// 没有暂存内容时 commit 会失败，这不是错误 —— 前端提示「没有可提交的改动」。
		if out, err := runGit(dir, append([]string{"--literal-pathspecs", "commit", "--only", "-m", message, "--"}, paths...)...); err != nil {
			return vcsRestoreError("vcs_commit_failed", "提交失败："+strings.TrimSpace(out), err)
		}
		return nil
	}()
	if err != nil {
		return VCSStatus{}, err
	}
	return a.VCSStatus(ctx, packID)
}

// VCSHistory 返回提交历史（IDEA Git Log 工具窗口）。
func (a *API) VCSHistory(ctx context.Context, packID string, limit int) ([]VCSCommit, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	dir, err := a.vcsInstanceDir(ctx, packID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); os.IsNotExist(err) {
		return []VCSCommit{}, nil
	}
	if err := vcsRequireRoot(dir); err != nil {
		return nil, err
	}
	raw, err := runGit(dir, "log", "--pretty=format:%H%x1f%an%x1f%ad%x1f%s%x1e", "--date=short",
		"-n", strconv.Itoa(limit))
	if err != nil {
		return nil, &DomainError{Status: 409, Code: "vcs_history_failed", Message: "读取提交历史失败", Wrapped: err}
	}
	out := []VCSCommit{}
	// Git %xNN emits actual separators; count NUL-delimited paths separately.
	for _, block := range strings.Split(raw, "\x1e") {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		fields := strings.SplitN(block, "\x1f", 4)
		if len(fields) != 4 {
			return nil, fmt.Errorf("invalid Git history record")
		}
		names, err := runGit(dir, "diff-tree", "--root", "--no-commit-id", "--name-only", "-r", "-z", fields[0])
		if err != nil {
			return nil, err
		}
		files := strings.Count(names, "\x00")
		out = append(out, VCSCommit{
			Hash: fields[0], Author: fields[1], Date: fields[2],
			Message: fields[3], ChangedFiles: files,
		})
	}
	return out, nil
}

// runGit 在一个目录里执行 git，返回标准输出（失败时 stdout 与 error 一起回，
// 因为 git 把人话都写在 stdout 上，比如「nothing to commit」）。
func runGit(dir string, args ...string) (string, error) {
	return platform.RunGit(dir, args...)
}
