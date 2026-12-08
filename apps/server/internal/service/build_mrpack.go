package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"mpackstation/internal/provider"
	"mpackstation/internal/store"
)

// Modrinth .mrpack v1 装配。
//
// 这里修的是基线 D1：构建此前把 files[] 当必填输入，谁调用谁提供文件内容，
// 于是产物只能是调用方临时拼出来的空壳（实测 283 字节、不含任何模组）。
// 现在 files[] 缺省时由本包的权威清单装配：pack_mods → 当前选中项 → 平台发布文件，
// 生成真正的 modrinth.index.json。
//
// 注意 .mrpack 的语义是「清单 + overrides」，不是 jar 的压缩包：
// files[].downloads[] 给地址，安装方（mPackLauncher，或 Prism 兜底）按下。
// 因此装配不需要联网，也不需要本机有 jar 字节。

const mrpackManifestPath = "modrinth.index.json"

type mrpackHashes struct {
	SHA1   string `json:"sha1"`
	SHA512 string `json:"sha512"`
}

type mrpackEnv struct {
	Client string `json:"client"`
	Server string `json:"server"`
}

type mrpackFile struct {
	Path      string       `json:"path"`
	Hashes    mrpackHashes `json:"hashes"`
	Env       mrpackEnv    `json:"env"`
	Downloads []string     `json:"downloads"`
	FileSize  int64        `json:"fileSize"`
}

// 字段名以真实产物为准，不按记忆写：2026-09-30 下载 Modrinth 现役整合包
// （Fabulously Optimized v15.0.0-alpha.4.mrpack）实测其 modrinth.index.json 顶层是
// formatVersion / game / versionId / name / files / dependencies，
// 没有 manifestVersion、author，也没有 overrides 系列键（overrides/ 目录存在于 zip 里
// 但不在 manifest 声明）。此前这里发的是 manifestVersion + 三个字符串型 overrides
// （规范里 serverOverrides/clientOverrides 是 bool），严格读方（Prism 兜底路径）会判不合法。
type mrpackManifest struct {
	FormatVersion int               `json:"formatVersion"`
	Game          string            `json:"game"`
	VersionID     string            `json:"versionId"`
	Name          string            `json:"name"`
	Files         []mrpackFile      `json:"files"`
	Dependencies  map[string]string `json:"dependencies"`
}

// mrpackLoaderKey maps our packs.loader value to the mrpack dependency key.
// 空 loader（原版）没有对应依赖项，只留 minecraft。
func mrpackLoaderKey(loader string) string {
	switch loader {
	case "fabric":
		return "fabric-loader"
	case "quilt":
		return "quilt-loader"
	case "neoforge":
		return "neoforge"
	case "forge":
		return "forge"
	default:
		return ""
	}
}

// assembleFromPackAuthority builds the manifest entry list from the pack's own
// database state. It fails loudly when a mod has no downloadable source, because
// silently dropping it would produce a pack that "built fine" but cannot install.
func (a *API) assembleFromPackAuthority(ctx context.Context, pack store.PackRecord, version store.PackVersionRecord) ([]BuildFile, error) {
	sources, err := a.repo.ListPackAssemblySources(ctx, pack.ID)
	if err != nil {
		return nil, err
	}
	unresolved := make([]string, 0, 4)
	// 未解决的模组要回实例目录找 jar，得记住它对应的文件名。
	unresolvedSources := make(map[string]store.PackAssemblySource, 4)
	files := make([]mrpackFile, 0, len(sources))
	for _, s := range sources {
		if s.Status == "disabled" {
			continue // 用户关掉的模组不进包。
		}
		if s.DownloadURL == "" || s.FileName == "" {
			name := displayOrID(s.DisplayName, s.ModID)
			unresolved = append(unresolved, name)
			unresolvedSources[name] = s
			continue
		}
		files = append(files, mrpackFile{
			Path: "mods/" + s.FileName,
			// sha512 来自添加模组时下载字节的实测值（见 pack_scoped_identity.go 的
			// validateMeasuredDownload）。老数据（改动之前添加的模组）库里没有 sha512,
			// 此时留空串而不是伪造值——安装方按 sha1 校验仍可用,但要对外兼容需重加模组刷新。
			Hashes:    mrpackHashes{SHA1: s.SHA1, SHA512: s.SHA512},
			Env:       mrpackEnv{Client: "required", Server: "required"},
			Downloads: []string{s.DownloadURL},
			FileSize:  s.SizeBytes,
		})
	}
	// 没有可下载地址的模组，只要 jar 还在实例目录里，就按 mrpack 规范塞进
	// overrides/mods/ 直接随包发布 —— 安装方不需要联网也能装上。
	// 以前这里一律兜成 422，于是「十几个冷门模组没找到直链」会让整个包构建不出来；
	// 实际上这些模组是本地就有字节的，只是平台侧没有可复现的 URL。
	// 本地也没有字节的才真的算未解决（那确实装不出来）。
	overrides := make([]BuildFile, 0, len(unresolved))
	if len(unresolved) > 0 {
		modsDir := a.packModsDir(ctx, pack.ID, pack.Name)
		remaining := make([]string, 0, len(unresolved))
		// 台账里没有「这个条目属于哪个子目录」这一列（导入时也没分开登记，
		// 于是资源包会和模组一起躺在 pack_mods 里）。所以按约定目录依次找：
		// 找到哪个目录，就放回 overrides/ 下的同一个目录 —— 装回去才在正确的位置。
		instanceRoot := filepath.Dir(modsDir)
		for _, name := range unresolved {
			src := unresolvedSources[name]
			base := filepath.Base(src.FileName) // 只取基名，防目录穿越
			var placed string
			for _, sub := range overrideSearchDirs {
				p := filepath.Join(instanceRoot, sub, base)
				b, rerr := os.ReadFile(p)
				if rerr != nil || len(b) == 0 {
					continue
				}
				overrides = append(overrides, BuildFile{Path: "overrides/" + sub + "/" + base, Content: b})
				placed = sub
				slog.Info("build: shipping file without download url as override",
					"pack_id", pack.ID, "file", base, "dir", sub, "bytes", len(b))
				break
			}
			if placed == "" {
				remaining = append(remaining, name)
			}
		}
		unresolved = remaining
	}
	if len(unresolved) > 0 {
		sort.Strings(unresolved)
		// C3：完整清单只进日志与 details，不再拼进 Message。
		// 以前 188 个模组名会被逗号拼成一条巨长的 message 直接怼在列表里，
		// 用户既读不动，也没法从这条信息里知道该去修哪一个。
		// 现在 Message 只说「多少个、去哪看」，details 给截断后的样例 + 全量。
		slog.Warn("build blocked: mods without downloadable source",
			"pack_id", pack.ID, "pack_version", version.Version,
			"count", len(unresolved), "mods", strings.Join(unresolved, ", "))
		sample := unresolved
		if len(sample) > 10 {
			sample = sample[:10]
		}
		// C3 补漏：details 也只给样例。HTTP 响应体同样不该背 188 个名字，
		// 全量清单的唯一权威来源是工程日志（上面那条 WARN）。
		return nil, &DomainError{Status: 422, Code: "build_mod_source_unresolved",
			Message: fmt.Sprintf("%d 个模组没有可下载地址（本地 jar 或选中项缺失），构建已阻止；完整清单见工程日志，前 %d 个：%s",
				len(unresolved), len(sample), strings.Join(sample, ", ")),
			Details: map[string]any{"mods": sample, "count": len(unresolved), "sample_size": len(sample)}}
	}
	assets, err := a.repo.ListPackAssets(ctx, pack.ID)
	if err != nil {
		return nil, err
	}
	for _, asset := range assets {
		if isTrackedRecipeAsset(asset) {
			continue
		}
		if !validPackAssetPath(asset.LogicalPath) || importFileKind(asset.LogicalPath) == "mod" {
			return nil, ErrInvalidBuildInput
		}
		if provider.IsDirectDownloadURL(asset.DownloadURL) && len(asset.File.SHA512) == 128 {
			requirement := "required"
			if !asset.Required {
				requirement = "optional"
			}
			env := mrpackEnv{Client: requirement, Server: requirement}
			if asset.Kind == "resourcepack" {
				env.Server = "unsupported"
			}
			files = append(files, mrpackFile{Path: asset.LogicalPath, Hashes: mrpackHashes{SHA1: asset.File.SHA1, SHA512: asset.File.SHA512}, Env: env, Downloads: []string{asset.DownloadURL}, FileSize: asset.File.SizeBytes})
			continue
		}
		data, err := a.readSelectedPackAsset(ctx, pack, asset)
		if err == nil {
			_, _, _, err = validateMeasuredDownload(asset.File.SHA1, asset.File.SHA256, data)
		}
		if err != nil {
			return nil, &DomainError{Status: 422, Code: "build_asset_unavailable", Message: "项目文件缺失或与登记内容不一致：" + asset.LogicalPath}
		}
		overrides = append(overrides, BuildFile{Path: "overrides/" + asset.LogicalPath, Content: data})
	}
	recipeFiles, err := a.buildRecipeOverrides(ctx, pack)
	if err != nil {
		return nil, err
	}
	knownPaths := make(map[string]bool, len(files)+len(overrides))
	for _, file := range files {
		knownPaths["overrides/"+file.Path] = true
	}
	for _, file := range overrides {
		knownPaths[file.Path] = true
	}
	for _, file := range recipeFiles {
		if knownPaths[file.Path] {
			return nil, &DomainError{Status: 409, Code: "build_recipe_override_collision", Message: "存在同路径的项目资产和配方覆盖：" + file.Path}
		}
		overrides = append(overrides, file)
	}
	if len(files) == 0 && len(overrides) == 0 {
		return nil, &DomainError{Status: 422, Code: "build_no_mods", Message: "整合包里没有任何模组，装配结果为空"}
	}
	manifest := newMrpackManifest(pack, version.Version, files)
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, ErrInvalidBuildInput
	}
	// 明确登记的项目文件保留逻辑路径，不能作为mods文件名拼接。
	out := make([]BuildFile, 0, 1+len(overrides))
	out = append(out, BuildFile{Path: mrpackManifestPath, Content: data})
	out = append(out, overrides...)
	return out, nil
}

// assertPackBuildable 是构建前的冲突闸门。
//
// 背景：/resolve 会把「包内模组声明了必需依赖但依赖不在包里」写成 severity=error
// 的冲突，但构建完全不看冲突表——实测只装 JEI 的包能构建成功、安装成功，一进游戏
// 就是 Fabric Loader 的 "Mod resolution failed / 安装 fabric-api 及以上版本"，
// 用户拿到的是一张必然崩的票。构建产物对外发布前必须先把 error 级冲突处理掉
// （解决或忽略），这里拒绝并回 409 列出摘要。
func (a *API) assertPackBuildable(ctx context.Context, packID string) error {
	conflicts, err := a.repo.ListConflicts(ctx, packID)
	if err != nil {
		return err
	}
	var blocking []string
	for _, c := range conflicts {
		if c.Severity != "error" || c.Status == "resolved" || c.Status == "ignored" {
			continue
		}
		blocking = append(blocking, c.Summary)
	}
	if len(blocking) == 0 {
		return nil
	}
	sort.Strings(blocking)
	// 同上（C3）：完整清单进日志，Message 只给前若干条。
	slog.Warn("build blocked: unresolved conflicts",
		"pack_id", packID, "count", len(blocking), "conflicts", strings.Join(blocking, "; "))
	sample := blocking
	if len(sample) > 10 {
		sample = sample[:10]
	}
	return &DomainError{Status: 409, Code: "build_unresolved_conflicts",
		Message: fmt.Sprintf("%d 个冲突未解决，构建出来的包装上游戏会直接崩；完整清单见工程日志，前 %d 个：%s",
			len(blocking), len(sample), strings.Join(sample, "; ")),
		Details: map[string]any{"conflicts": sample, "count": len(blocking), "sample_size": len(sample)}}
}

func newMrpackManifest(pack store.PackRecord, version string, files []mrpackFile) mrpackManifest {
	deps := map[string]string{}
	if pack.MCVersion != "" {
		deps["minecraft"] = pack.MCVersion
	}
	if key := mrpackLoaderKey(pack.Loader); key != "" && pack.LoaderVersion != "" {
		deps[key] = pack.LoaderVersion
	}
	return mrpackManifest{
		FormatVersion: 1, Game: "minecraft", VersionID: version, Name: pack.Name,
		Files: files, Dependencies: deps,
	}
}

// overrideSearchDirs 是「包内携带的文件」在实例目录里可能的存放位置。
// 顺序即优先级：mods 在前，因为台账里的绝大多数条目确实是模组。
// 资源包、光影包被一并登记进 pack_mods（导入时没按声明路径分流），
// 装回去时要放回各自的目录，塞进 mods/ 会装出一个坏包。
var overrideSearchDirs = []string{"mods", "resourcepacks", "shaderpacks"}

func displayOrID(name, id string) string {
	if strings.TrimSpace(name) != "" {
		return name
	}
	if strings.TrimSpace(id) != "" {
		return id
	}
	return "(未命名模组)"
}
