package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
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
# 运行时产物
logs/
crash-reports/
config/
saves/
# 本地缓存与临时文件
*.tmp
.cache/
`

// packLogFile 是物化出来的包清单文件名。
const packLogFile = "pack-log.json"

// PackLog 是物化到磁盘的包清单（git 真正要跟踪的东西）。
type PackLog struct {
	Format    int              `json:"format"`
	PackID    string           `json:"packId"`
	Name      string           `json:"name"`
	MCVersion string           `json:"mcVersion"`
	Loader    string           `json:"loader"`
	// LoaderVersion 与模组清单一起构成「这个包是什么」的完整答案。
	LoaderVersion string        `json:"loaderVersion"`
	GeneratedAt   int64         `json:"generatedAt"`
	Mods          []PackLogMod  `json:"mods"`
}

// PackLogMod 是清单里的一条模组。只有身份与出处，没有字节。
type PackLogMod struct {
	FileName   string `json:"fileName"`
	Source     string `json:"source"`
	ProjectID  string `json:"projectId,omitempty"`
	VersionID  string `json:"versionId,omitempty"`
	SHA1       string `json:"sha1,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	Required   bool   `json:"required"`
}

// VCSStatus 是「IDEA Commit 工具窗口」的那份数据：改动文件列表 + 分支 + 是否有仓库。
type VCSStatus struct {
	Available   bool         `json:"available"`
	Initialized bool         `json:"initialized"`
	Dir         string       `json:"dir"`
	Branch      string       `json:"branch"`
	Changes     []VCSChange  `json:"changes"`
	// Materialized 说明物化产物是否写出来了（pack-log.json / content/）。
	// 没有物化就没有可跟踪对象，git 仓库是空的 —— 这一步是 B7 的前提。
	Materialized bool        `json:"materialized"`
	Error        string      `json:"error,omitempty"`
}

// VCSChange 是一个改动文件。Status 用 porcelain 的两字符码（?? / M / A / D…）。
type VCSChange struct {
	Path   string `json:"path"`
	Status string `json:"status"`
}

// VCSCommit 是一条提交历史（IDEA Git Log 工具窗口的每一行）。
type VCSCommit struct {
	Hash      string `json:"hash"`
	Author    string `json:"author"`
	Date      string `json:"date"`
	Message   string `json:"message"`
	ChangedFiles int `json:"changedFiles"`
}

// vcsInstanceDir 解析包对应的实例目录：绑定优先，其次 run-target 的推导。
func (a *API) vcsInstanceDir(ctx context.Context, packID string) (string, error) {
	if pack, err := a.repo.GetPack(ctx, packID); err == nil && strings.TrimSpace(pack.InstanceDir) != "" {
		return strings.TrimSpace(pack.InstanceDir), nil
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
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return "", err
	}
	mods, err := a.repo.ListPackMods(ctx, packID)
	if err != nil {
		return "", err
	}
	sort.Slice(mods, func(i, j int) bool { return mods[i].FileName < mods[j].FileName })

	log := PackLog{
		Format: 1, PackID: packID, Name: pack.Name,
		MCVersion: pack.MCVersion, Loader: pack.Loader, LoaderVersion: pack.LoaderVersion,
		GeneratedAt: a.nowMillis(),
		Mods: make([]PackLogMod, 0, len(mods)),
	}
	for _, m := range mods {
		log.Mods = append(log.Mods, PackLogMod{
			FileName: m.FileName, Source: m.Source,
			ProjectID: m.ProjectID, VersionID: m.VersionID,
			SHA1: m.SHA1, DisplayName: m.DisplayName, Required: m.Required,
		})
	}
	body, err := json.MarshalIndent(log, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, packLogFile), append(body, '\n'), 0o644); err != nil {
		return "", err
	}

	// 自建内容：content_documents → content/<id>.json。本包实测 0 行，
	// 所以这一步现在是零成本 —— 等开始写自建内容再迁移就贵了。
	contentDir := filepath.Join(dir, "content")
	docs, derr := a.repo.ListContentDocuments(ctx, packID, "")
	if derr == nil {
		if len(docs) > 0 {
			if err := os.MkdirAll(contentDir, 0o755); err != nil {
				return "", err
			}
		}
		for _, d := range docs {
			db, merr := json.MarshalIndent(d, "", "  ")
			if merr != nil {
				continue
			}
			_ = os.WriteFile(filepath.Join(contentDir, d.ID+".json"), append(db, '\n'), 0o644)
		}
	}

	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(VCSGitignore), 0o644); err != nil {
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
		return VCSStatus{Error: err.Error()}, nil
	}
	out := VCSStatus{Available: true, Dir: dir, Materialized: true, Changes: []VCSChange{}}
	if _, err := exec.LookPath("git"); err != nil {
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
	porcelain, err := runGit(dir, "status", "--porcelain")
	if err != nil {
		out.Error = err.Error()
		return out, nil
	}
	for _, line := range strings.Split(porcelain, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		// porcelain 格式：XY PATH（X=索引状态，Y=工作区状态），后面可能带 " -> 重命名目标"
		code := line[:2]
		rest := strings.TrimSpace(line[2:])
		if idx := strings.Index(rest, " -> "); idx >= 0 {
			rest = rest[idx+4:]
		}
		rest = strings.Trim(rest, `"`)
		out.Changes = append(out.Changes, VCSChange{Path: rest, Status: strings.TrimSpace(code)})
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
		return VCSStatus{Error: err.Error()}, nil
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return a.VCSStatus(ctx, packID)
	}
	if _, err := runGit(dir, "init"); err != nil {
		return VCSStatus{Dir: dir, Error: err.Error()}, nil
	}
	// 仓库内提交要有身份；没配 user.email 时 git 会直接失败。
	if _, err := runGit(dir, "config", "user.name", "mPackStation"); err != nil {
		return VCSStatus{Dir: dir, Error: err.Error()}, nil
	}
	if _, err := runGit(dir, "config", "user.email", "mpackstation@localhost"); err != nil {
		return VCSStatus{Dir: dir, Error: err.Error()}, nil
	}
	if _, err := runGit(dir, "add", "-A"); err != nil {
		return VCSStatus{Dir: dir, Error: err.Error()}, nil
	}
	if _, err := runGit(dir, "commit", "-m", "初始提交：包清单与自建内容"); err != nil {
		return VCSStatus{Dir: dir, Error: err.Error()}, nil
	}
	return a.VCSStatus(ctx, packID)
}

// VCSCommitAll 提交指定文件（IDEA 的勾选 + Commit）。
// paths 为空表示全部（git add -A）。
func (a *API) VCSCommitAll(ctx context.Context, packID, message string, paths []string) (VCSStatus, error) {
	if err := a.ready(); err != nil {
		return VCSStatus{}, err
	}
	dir, err := a.vcsInstanceDir(ctx, packID)
	if err != nil {
		return VCSStatus{Error: err.Error()}, nil
	}
	if strings.TrimSpace(message) == "" {
		return VCSStatus{Dir: dir, Error: "提交说明不能为空"}, nil
	}
	args := []string{"add"}
	if len(paths) == 0 {
		args = append(args, "-A")
	} else {
		args = append(args, paths...)
	}
	if _, err := runGit(dir, args...); err != nil {
		return VCSStatus{Dir: dir, Error: err.Error()}, nil
	}
	// 没有暂存内容时 commit 会失败，这不是错误 —— 前端提示「没有可提交的改动」。
	if out, err := runGit(dir, "commit", "-m", message); err != nil {
		return VCSStatus{Dir: dir, Error: strings.TrimSpace(out)}, nil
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
	raw, err := runGit(dir, "log", "--pretty=format:%h\x1f%an\x1f%ad\x1f%s", "--date=short",
		"--name-only", "-n", strconv.Itoa(limit))
	if err != nil {
		return []VCSCommit{}, nil
	}
	out := []VCSCommit{}
	// 每个提交块：第一行是 \x1f 分隔的元信息，后面若干行是变更文件，空行分隔。
	for _, block := range strings.Split(raw, "\n\n") {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		lines := strings.Split(block, "\n")
		fields := strings.Split(lines[0], "\x1f")
		if len(fields) < 4 {
			continue
		}
		files := 0
		for _, l := range lines[1:] {
			if strings.TrimSpace(l) != "" {
				files++
			}
		}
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
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	// 关掉交互式凭据弹窗与分页器：这是被服务端调用，没有任何人能回答。
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_PAGER=cat",
		"GIT_CONFIG_NOSYSTEM=0",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

var _ = time.Now
