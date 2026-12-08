package service

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mpackstation/internal/config"
	"mpackstation/internal/provider"
	"mpackstation/internal/store"
)

/* 存量来源修复（A1 的下半场）。

背景：导入 .mrpack 时，代码把每个模组的来源一律写成 `local`、project_id 留空、
也不登记文件位置（file_locations 全库只剩 4 条）。后果是三件事同时坏掉：
批量解析报 Failed to fetch content（fetchModJarBytes 对 local 直接放弃）、
构建发布包 422（188 个模组没有可下载地址）、物品目录空（内容只能来自解析）。

改导入链路只能修「以后导入的包」，库里这 189 条存量数据还是死的。重导一遍能修，
但要重新下 1.1GB，而且用户手上的实例目录要跟着动一遍。

这里走一条更省的路：**按文件哈希反查平台版本**。
导入时 SHA-1 是写进库了的（191/191 条都有），而 Modrinth 提供
GET /v2/version_file/{sha1}?algorithm=sha1，一次调用就能拿回
project_id / version_id / 下载直链 / sha512。于是存量数据无需重导即可自愈。

CurseForge 没有等价能力（它的指纹接口只认 murmur2），所以反查只走 Modrinth；
查不到的模组保持原样并单独列出，不把整批判成失败。*/

// BackfillResult 是一次存量修复的账本。
type BackfillResult struct {
	Total      int      `json:"total"`      // 需要修复的模组数（有 SHA-1、但来源身份缺失）
	Resolved   int      `json:"resolved"`   // 反查成功并已写回身份
	NoLookup   int      `json:"noLookup"`   // 平台侧查不到这个哈希（多半是自建/改过的 jar）
	Failed     int      `json:"failed"`     // 调用出错（限流、网络）
	Skipped    int      `json:"skipped"`    // 没有 SHA-1，无从反查
	Unresolved []string `json:"unresolved"` // 仍未解决的名字，供前端提示
}

// BackfillPackModSources 补回包内「有哈希但没有来源身份」的模组的平台身份与
// 下载地址。它是幂等的：已经修过的模组（有选中项）会被跳过。
//
// concurrency 控制并发度 —— Modrinth 有速率限制，189 个模组不能一次性打过去。
func (a *API) BackfillPackModSources(ctx context.Context, packID string, concurrency int) (BackfillResult, error) {
	if err := a.ready(); err != nil {
		return BackfillResult{}, err
	}
	packRec, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return BackfillResult{}, err
	}
	ad, err := a.p5Adapter(string(provider.Modrinth))
	if err != nil {
		return BackfillResult{}, err
	}
	mods, err := a.repo.ListPackMods(ctx, packID)
	if err != nil {
		return BackfillResult{}, err
	}
	// jar 就在实例目录的 mods/ 里。算 SHA-256 需要文件字节，而重新下载 189 个
	// 模组是 1.1GB —— 本地读是同一份字节，几秒钟的事。这条路走不通时（目录
	// 没绑定或已被删）退化为「只登记平台身份、不建文件对象」，至少让解析能用。
	modsDir := a.packModsDir(ctx, packID, packRec.Name)
	if modsDir == "" {
		slog.Warn("backfill: no instance mods dir for pack, file objects will be skipped",
			"pack_id", packID)
	}
	// 只挑「有 SHA-1、但没有选中项」的 —— 有选中项说明身份已经落过库了。
	targets := make([]store.PackModRecord, 0, len(mods))
	res := BackfillResult{}
	for _, m := range mods {
		if m.CurrentSelectionID != "" {
			continue
		}
		if !validHash(strings.ToLower(m.SHA1), 40) {
			res.Skipped++
			continue
		}
		targets = append(targets, m)
	}
	res.Total = len(targets)
	if len(targets) == 0 {
		return res, nil
	}
	if concurrency < 1 {
		concurrency = 4
	}
	if concurrency > 8 {
		concurrency = 8
	}

	type outcome struct {
		name string
		kind string // resolved / nolookup / failed
	}
	jobs := make(chan store.PackModRecord)
	out := make(chan outcome, len(targets))
	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for m := range jobs {
				_, kind := a.backfillOne(ctx, ad, m, modsDir)
				out <- outcome{name: displayNameOf(m), kind: kind}
			}
		}()
	}
	for _, m := range targets {
		jobs <- m
	}
	close(jobs)
	wg.Wait()
	close(out)

	for o := range out {
		switch o.kind {
		case "resolved":
			res.Resolved++
		case "nolookup":
			res.NoLookup++
			res.Unresolved = append(res.Unresolved, o.name)
		default:
			res.Failed++
			res.Unresolved = append(res.Unresolved, o.name)
		}
	}
	slog.Info("mod source backfill finished",
		"pack_id", packID, "total", res.Total, "resolved", res.Resolved,
		"no_lookup", res.NoLookup, "failed", res.Failed, "skipped", res.Skipped)
	_ = a.repo.InvalidatePackGeneration(ctx, packID)
	return res, nil
}

// packModsDir 定位某个包的实例 mods/ 目录。
//
// 两级：先信启动器内核记下来的 launcher_installs.minecraft_dir（它带双斜杠，
// 要 Clean 一下），那个目录不在了再退回约定布局 <项目根>/<包目录名>/mods ——
// 包改名、目录被挪走之后前者就是一条死记录。
// 拿不到时返回空串：调用方据此退化，不要猜路径。
func (a *API) packModsDir(ctx context.Context, packID, packName string) string {
	if pack, err := a.repo.GetPack(ctx, packID); err == nil && strings.TrimSpace(pack.InstanceDir) != "" {
		candidate := filepath.Join(filepath.Clean(pack.InstanceDir), "mods")
		if fi, err := os.Stat(candidate); err == nil && fi.IsDir() {
			return candidate
		}
		return "" // An explicit binding must not silently read another instance.
	}
	if dir, derr := a.repo.LatestInstallDirForPack(ctx, packID); derr == nil && dir != "" {
		candidate := filepath.Join(filepath.Clean(dir), "mods")
		if fi, serr := os.Stat(candidate); serr == nil && fi.IsDir() {
			return candidate
		}
	}
	if root, rerr := config.ResolveProjectRoot(); rerr == nil && root != "" {
		candidate := filepath.Join(root, config.SanitizeDirName(packName), "mods")
		if fi, serr := os.Stat(candidate); serr == nil && fi.IsDir() {
			return candidate
		}
	}
	return ""
}

// backfillOne 修复单个模组。返回值只用于统计，错误已经就地记日志 ——
// 一个模组查不到不该让整批停下来。
//
// modsDir 非空时从中读 jar 算真实哈希；为空则这个模组无法建立文件对象，
// 只能记成未解决（原因写进日志，前端看到的是名字）。
func (a *API) backfillOne(ctx context.Context, ad provider.Adapter, m store.PackModRecord, modsDir string) (bool, string) {
	jobCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	v, err := ad.VersionByFileHash(jobCtx, m.SHA1)
	if err != nil {
		if errors.Is(err, provider.ErrNotFound) || errors.Is(err, store.ErrNotFound) {
			slog.Debug("backfill: hash not found on provider",
				"mod", displayNameOf(m), "sha1", m.SHA1)
			return false, "nolookup"
		}
		slog.Warn("backfill: hash lookup failed",
			"mod", displayNameOf(m), "sha1", m.SHA1, "err", err)
		return false, "failed"
	}
	file := primaryFile(v.Files)
	if file.DownloadURL == "" || v.ProjectID == "" || v.ID == "" {
		slog.Debug("backfill: lookup result unusable",
			"mod", displayNameOf(m), "project", v.ProjectID, "version", v.ID)
		return false, "nolookup"
	}
	now := time.Now().UnixMilli()
	declared := v.VersionNumber
	if declared == "" {
		declared = v.Name
	}
	// file_objects.sha256 有 CHECK(length=64)，而 Modrinth 的 files[].hashes
	// 只有 sha1 与 sha512 —— 反查本身给不出 SHA-256。字节在实例目录里，
	// 就地算：与重新下载同一份文件，但快几个数量级，也不消耗平台配额。
	// 算不出来（jar 不在盘上）就不伪造：宁可这个模组留着未解决，
	// 也不要往库里写一个假的 sha256 去污染后续所有哈希校验。
	sha256Hex, sha512Hex, size, merr := measureLocalJar(modsDir, m.FileName)
	if merr != nil {
		slog.Debug("backfill: local jar unavailable, cannot build file object",
			"mod", displayNameOf(m), "dir", modsDir, "err", merr)
		return false, "nofile"
	}
	if size > 0 {
		file.Size = size
	}
	if sha512Hex != "" {
		file.SHA512 = sha512Hex
	}
	manifestHash := sha256Hex
	updated := m
	updated.Source = string(ad.Name())
	updated.ProjectID = v.ProjectID
	updated.VersionID = v.ID
	updated.UpdatedAt = now
	// ModID 是 EnsurePackSelection 的必填项，而导入时从没写过它（189 条全是空）。
	// 反查响应里没有 jar 声明的 mod id，退而用项目 slug —— 稳定、可读、跨包一致；
	// slug 也拿不到时用「平台:项目ID」兜底。原本就有 mod_id 的一律保留，不动。
	if updated.ModID == "" {
		if p, perr := ad.Project(jobCtx, v.ProjectID); perr == nil && strings.TrimSpace(p.Slug) != "" {
			updated.ModID = strings.TrimSpace(p.Slug)
		} else {
			updated.ModID = string(ad.Name()) + ":" + v.ProjectID
		}
	}
	selection := verifiedPackSelection(updated, declared, manifestHash, file.SHA512, file.DownloadURL, file.Size, now)
	selection.ReleaseName = declared
	selection.VersionStatus = "ready"
	err = a.repo.WithTx(ctx, func(tx *store.Repository) error {
		if e := tx.SetPackModPlatform(ctx, m.PackID, m.ID, updated.Source, updated.ProjectID, updated.VersionID, now); e != nil {
			return e
		}
		return tx.EnsurePackSelection(ctx, selection)
	})
	if err != nil {
		slog.Warn("backfill: persist failed",
			"mod", displayNameOf(m), "project", v.ProjectID, "err", err)
		return false, "failed"
	}
	slog.Debug("backfill: resolved",
		"mod", displayNameOf(m), "source", updated.Source,
		"project", updated.ProjectID, "version", updated.VersionID)
	return true, "resolved"
}

// measureLocalJar 就地量一个 jar：文件在实例目录里，SHA-256 / SHA-512 / 字节数
// 一次读完就能全算出来。返回值与 service 侧 measuredArchive 同口径（小写 hex）。
func measureLocalJar(modsDir, fileName string) (string, string, int64, error) {
	if strings.TrimSpace(modsDir) == "" || strings.TrimSpace(fileName) == "" {
		return "", "", 0, errors.New("no mods dir or file name")
	}
	// 文件名来自库里的 pack_mods.file_name，但拼接前仍要防目录穿越：
	// 一个名字里带 ../ 的记录不该让我们读到实例目录之外的东西。
	base := filepath.Base(filepath.Clean(fileName))
	p := filepath.Join(modsDir, base)
	f, err := os.Open(p)
	if err != nil {
		return "", "", 0, err
	}
	defer f.Close()
	h256, h512 := sha256.New(), sha512.New()
	n, err := io.Copy(io.MultiWriter(h256, h512), f)
	if err != nil {
		return "", "", 0, err
	}
	return hex.EncodeToString(h256.Sum(nil)), hex.EncodeToString(h512.Sum(nil)), n, nil
}

func primaryFile(files []provider.File) provider.File {
	for _, f := range files {
		if f.Primary {
			return f
		}
	}
	if len(files) > 0 {
		return files[0]
	}
	return provider.File{}
}

func displayNameOf(m store.PackModRecord) string {
	if strings.TrimSpace(m.DisplayName) != "" {
		return m.DisplayName
	}
	if strings.TrimSpace(m.FileName) != "" {
		return m.FileName
	}
	return m.ID
}
