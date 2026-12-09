package service

// mod_content_task.go wires the pure extractor into the task queue and HTTP
// API. It owns: task submission, task execution (download jar -> extract ->
// persist), and read-only query methods consumed by httpapi.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"mpackstation/internal/catalogresolver"
	"mpackstation/internal/provider"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
	"mpackstation/internal/workgate"
)

const modContentParserVersion = catalogresolver.ModContentParserVersion

func modContentEnvironment(pack store.PackRecord) ([]byte, string) {
	return catalogresolver.ModContentEnvironment(pack.MCVersion, pack.Loader, pack.LoaderVersion)
}

func (a *API) hasCurrentModContentParse(ctx context.Context, pack store.PackRecord, modID string) (bool, error) {
	environment, environmentSHA256 := modContentEnvironment(pack)
	if len(environment) == 0 || environmentSHA256 == "" {
		return false, store.ErrInvalidArgument
	}
	return a.repo.HasCurrentScopedParse(ctx, pack.ID, modID, modContentParserVersion, environmentSHA256)
}

var (
	// ErrModContentNotParsed means no parse run exists for this mod.
	ErrModContentNotParsed = errors.New("mod content not parsed")
	// ErrModContentAlreadyCurrent means the same jar sha1 was already parsed.
	ErrModContentAlreadyCurrent = errors.New("mod content already current")
	// ErrJarBytesUnavailable means a local mod has no persisted jar bytes and
	// cannot be re-downloaded.
	ErrJarBytesUnavailable = errors.New("jar bytes unavailable")
	// ErrInvalidContentKind means the kind filter is not in the whitelist.
	ErrInvalidContentKind = errors.New("invalid content kind")
)

var validContentKinds = map[string]bool{
	"metadata": true, "recipe": true, "item_model": true, "structure": true,
	"worldgen": true, "loot_table": true, "advancement": true, "tag": true, "lang": true, "texture": true, "ammo_definition": true, "item_icon": true,
}

// parseModContentPayload is the task payload.
type parseModContentPayload struct {
	PackID string `json:"packId"`
	ModID  string `json:"modId"`
	Force  bool   `json:"force,omitempty"`
}

// ModContentItem is the API DTO for one extracted content row.
type ModContentItem struct {
	ID         string          `json:"id"`
	Kind       string          `json:"kind"`
	Path       string          `json:"path"`
	Key        string          `json:"key"`
	Payload    json.RawMessage `json:"payload"`
	IsDynamic  bool            `json:"isDynamic"`
	ParseError string          `json:"parseError,omitempty"`
}

// ModContentRun is the API DTO for a parse run summary.
type ModContentRun struct {
	Status       string `json:"status"`
	ParsedCount  int    `json:"parsedCount"`
	DynamicCount int    `json:"dynamicCount"`
	ErrorCount   int    `json:"errorCount"`
	TotalFiles   int    `json:"totalFiles"`
	ParsedAt     string `json:"parsedAt,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
}

// SubmitParseModContent enqueues a parse task for one installed mod. Returns
// the task and a bool indicating whether it was newly submitted (false =
// idempotent skip because the same sha1 is already parsed).
func (a *API) SubmitParseModContent(ctx context.Context, packID, modID string) (*task.Task, bool, error) {
	return a.SubmitParseModContentOpts(ctx, packID, modID, false)
}

// SubmitParseModContentOpts enqueues a parse; force=true skips the
// same-sha1 idempotent skip so classifier fixes can be re-extracted.
func (a *API) SubmitParseModContentOpts(ctx context.Context, packID, modID string, force bool) (*task.Task, bool, error) {
	if err := a.ready(); err != nil {
		return nil, false, err
	}
	if a.queue == nil {
		return nil, false, &DomainError{Status: 503, Code: "task_queue_unavailable", Message: "task queue not configured"}
	}
	mod, err := a.repo.GetPackModInPack(ctx, packID, modID)
	if err != nil {
		return nil, false, &DomainError{Status: 404, Code: "mod_not_found", Message: "mod not found"}
	}
	if mod.Status != "installed" && mod.ModID != "minecraft" {
		return nil, false, &DomainError{Status: 422, Code: "mod_not_installed", Message: "mod is not installed"}
	}
	if !force {
		pack, packErr := a.repo.GetPack(ctx, packID)
		if packErr != nil {
			return nil, false, packErr
		}
		current, currentErr := a.hasCurrentModContentParse(ctx, pack, modID)
		if currentErr != nil {
			return nil, false, currentErr
		}
		if current {
			return nil, false, ErrModContentAlreadyCurrent
		}
	}
	payload, _ := json.Marshal(parseModContentPayload{PackID: packID, ModID: modID, Force: force})
	t, _, err := a.queue.SubmitActive(ctx, task.SubmitRequest{
		PackID:      strPtr(packID),
		Kind:        task.KindParseModContent,
		Title:       "解析模组内容：" + mod.DisplayName,
		Payload:     payload,
		MaxAttempts: 2,
		/* No IdempotencyKey: failed parses must be retryable. Idempotency is
		   enforced inside the handler (same sha1 already succeeded → short-circuit). */
	})
	if err != nil {
		return nil, false, err
	}
	return t, true, nil
}

// ParseResult summarises a completed parse run.
type ParseResult struct {
	TotalFiles, ParsedCount, DynamicCount, ErrorCount int
}

type packParsePayload struct {
	PackID           string   `json:"pack_id"`
	Batch            bool     `json:"batch"`
	Force            bool     `json:"force"`
	ModIDs           []string `json:"mod_ids,omitempty"`
	SelectionRefresh bool     `json:"selection_refresh,omitempty"`
}

// PackParseRequest 是批量解析（B6）的入参。
type PackParseRequest struct {
	// Force=true 时忽略「该 sha1 已解析成功」的跳过判定，全量重跑。
	Force bool
	// OnlyModIDs 限定范围；为空表示整个包。
	OnlyModIDs []string
}

// PackParseSummary 是批量解析的结果摘要。
type PackParseSummary struct {
	Total    int      `json:"total"`
	Parsed   int      `json:"parsed"`
	Skipped  int      `json:"skipped"`
	Failed   int      `json:"failed"`
	Failures []string `json:"failures"`
}

// SubmitParsePackContent enqueues one batch parse for a whole pack (B6).
//
// 入口层不做过滤（那是 handler 的增量逻辑 C1）：这里只负责把「解析这个包」
// 变成一条任务，前端因此有了一个「解析全部」而不是 189 次单点的入口。
func (a *API) SubmitParsePackContent(ctx context.Context, packID string, req PackParseRequest) (*task.Task, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	if a.queue == nil {
		return nil, &DomainError{Status: 503, Code: "task_queue_unavailable", Message: "task queue not configured"}
	}
	if _, err := a.repo.GetPack(ctx, packID); err != nil {
		if IsNotFound(err) {
			return nil, NotFoundError("pack_not_found", "pack not found")
		}
		return nil, err
	}
	// 复用 parse_mod_content 这个 kind：tasks 表对 kind 有 CHECK 约束，新增一个
	// 枚举值要重建整张表（数据迁移成本远大于收益）。批量与否写在 payload 里，
	// handler 按 batch 标记分派。
	payload, _ := json.Marshal(packParsePayload{PackID: packID, Batch: true, Force: req.Force, ModIDs: req.OnlyModIDs})
	t, _, err := a.queue.SubmitActive(ctx, task.SubmitRequest{
		PackID:      strPtr(packID),
		Kind:        task.KindParseModContent,
		Title:       "解析包内全部模组内容",
		Payload:     payload,
		MaxAttempts: 1,
		// 相同的在途请求复用；终态后允许再次解析新增或之前失败的模组。
	})
	if err != nil {
		return nil, err
	}
	a.noteAction(ctx, packID, "parse-all", "解析包内全部模组内容",
		map[string]any{"force": req.Force}, "")
	return t, nil
}

// HandleParsePackContentTask 批量解析一个包（B6 + C1）。
//
// 增量就在这里落地：**入队之前先按 sha1 过滤**，已经成功解析过的 jar 不再
// 下载、不再抽取。以前只有单模组路径有幂等（SubmitParseModContentOpts），
// 批量入口一开就等于「每次都全量重跑」，所以这层过滤是 B6 的前提而不是优化。
//
// 单模组失败不中断整批：189 个里挂两三个不该让其余的都白等，失败清单进任务日志。
func (a *API) HandleParsePackContentTask(ctx context.Context, ex *task.Execution) error {
	var p packParsePayload
	if err := json.Unmarshal(ex.Task.Payload, &p); err != nil {
		return &task.TaskError{Code: "invalid_payload", Message: "task payload is not valid JSON"}
	}
	mods, err := a.repo.ListPackMods(ctx, p.PackID)
	if err != nil {
		return err
	}
	pack, err := a.repo.GetPack(ctx, p.PackID)
	if err != nil {
		return err
	}
	wanted := map[string]bool{}
	for _, id := range p.ModIDs {
		wanted[id] = true
	}
	summary := PackParseSummary{Failures: []string{}}
	for i, mod := range mods {
		if err := workgate.Checkpoint(ctx); err != nil {
			return err
		}
		if len(wanted) > 0 && !wanted[mod.ID] {
			continue
		}
		if mod.Status != "installed" && mod.ModID != "minecraft" {
			continue
		}
		summary.Total++
		if !p.Force {
			current, currentErr := a.hasCurrentModContentParse(ctx, pack, mod.ID)
			if currentErr != nil {
				return currentErr
			}
			if current {
				summary.Skipped++
				continue
			}
		}
		pct := 5 + float64(i)/float64(len(mods)+1)*90
		_ = ex.Progress(ctx, pct, "解析 "+mod.DisplayName)
		if _, perr := a.parseAndPersistModContentOpts(ctx, p.PackID, mod.ID, ex.Task.ID, nil, p.Force); perr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			summary.Failed++
			_ = ex.Progress(ctx, pct, "解析失败："+mod.DisplayName+"；"+perr.Error())
			if len(summary.Failures) < 20 {
				summary.Failures = append(summary.Failures, mod.DisplayName+": "+perr.Error())
			}
			slog.Warn("pack parse: mod failed", "task_id", ex.Task.ID, "mod", mod.DisplayName, "err", perr.Error())
			continue
		}
		summary.Parsed++
	}
	// Publish once after the batch. Cached source runs can still be the
	// ingredients of a stale or missing catalog.
	if p.SelectionRefresh {
		if err := a.queueSelectionCatalogPublication(ctx, p.PackID, ex); err != nil {
			return &task.TaskError{Code: "catalog_enqueue_failed", Message: "无法排入物品目录更新任务", Retryable: true}
		}
	} else if a.queue != nil && (summary.Parsed > 0 || summary.Failed == 0) {
		current, err := a.repo.CatalogIsCurrent(ctx, p.PackID)
		if err != nil {
			return err
		}
		if !current {
			if _, err := a.SubmitCatalogInit(ctx, p.PackID, "zh_cn"); err != nil {
				return &task.TaskError{Code: "catalog_enqueue_failed", Message: "无法排入物品目录更新任务", Retryable: true}
			}
		}
	}
	slog.Info("pack parse finished", "task_id", ex.Task.ID, "pack_id", p.PackID,
		"total", summary.Total, "parsed", summary.Parsed, "skipped", summary.Skipped, "failed", summary.Failed)
	_ = ex.Progress(ctx, 100, fmt.Sprintf("解析完成：新解析 %d，跳过 %d，失败 %d",
		summary.Parsed, summary.Skipped, summary.Failed))
	if summary.Failed > 0 {
		detail, _ := json.Marshal(summary)
		return &task.TaskError{Code: "pack_content_parse_failed", Message: fmt.Sprintf("解析结束：新解析 %d，跳过 %d，失败 %d；请查看任务日志", summary.Parsed, summary.Skipped, summary.Failed), Detail: detail}
	}
	return nil // Queue.RunOnce owns the terminal transition.
}

// HandleParseModContentTask is the queue worker for KindParseModContent.
func (a *API) HandleParseModContentTask(ctx context.Context, ex *task.Execution) error {
	ctx = a.indexWorkContext(ctx, ex)
	if err := workgate.Checkpoint(ctx); err != nil {
		return err
	}
	var probe struct {
		Batch bool `json:"batch"`
	}
	// 批量（B6）与单模组共用 kind，靠 payload 里的 batch 标记分派：
	// kind 是 tasks 表的 CHECK 枚举，加一个新值要重建整张表，不值得。
	if err := json.Unmarshal(ex.Task.Payload, &probe); err == nil && probe.Batch {
		return a.HandleParsePackContentTask(ctx, ex)
	}
	var p parseModContentPayload
	if err := json.Unmarshal(ex.Task.Payload, &p); err != nil {
		return &task.TaskError{Code: "invalid_payload", Message: "task payload is not valid JSON"}
	}
	result, err := a.parseAndPersistModContentOpts(ctx, p.PackID, p.ModID, ex.Task.ID, func(pct float64, msg string) {
		_ = ex.Progress(ctx, pct, msg)
	}, p.Force)
	if err != nil {
		return err
	}
	if a.queue != nil {
		if _, err := a.SubmitCatalogInit(ctx, p.PackID, "zh_cn"); err != nil {
			return &task.TaskError{Code: "catalog_enqueue_failed", Message: "mod parsed but catalog rebuild could not be queued", Retryable: true}
		}
	}
	return ex.Progress(ctx, 100, fmt.Sprintf("已解析 %d 条内容（%d 条动态内容）", result.ParsedCount, result.DynamicCount))
}

// ParseModContentSync executes a parse immediately without the queue.
// Used by tests and the acceptance layer; production uses the async POST.
func (a *API) ParseModContentSync(ctx context.Context, packID, modID string) (*ParseResult, error) {
	return a.parseAndPersistModContent(ctx, packID, modID, "sync", nil)
}

// parseAndPersistModContent is the core logic: validate mod, check idempotency,
// fetch jar, extract, persist, write evidence. Exposed for direct testing.
func (a *API) parseAndPersistModContent(ctx context.Context, packID, modID, taskID string, progress func(float64, string)) (*ParseResult, error) {
	return a.parseAndPersistModContentOpts(ctx, packID, modID, taskID, progress, false)
}

func (a *API) parseAndPersistModContentOpts(ctx context.Context, packID, modID, taskID string, progress func(float64, string), force bool) (*ParseResult, error) {
	mod, err := a.repo.GetPackModInPack(ctx, packID, modID)
	if err != nil {
		return nil, &task.TaskError{Code: "mod_not_found", Message: "mod not found"}
	}
	if mod.Status != "installed" && mod.ModID != "minecraft" {
		return nil, &task.TaskError{Code: "mod_not_installed", Message: "mod is not installed"}
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return nil, &task.TaskError{Code: "pack_not_found", Message: "pack not found"}
	}
	environmentJSON, environmentSHA256 := modContentEnvironment(pack)
	now := a.now().UnixMilli()
	runID := newID("mcrun")
	recordScopedFailure := func(code, message string) {
		if revision, revisionErr := a.repo.GetPackConfigRevision(ctx, packID); revisionErr == nil {
			_ = a.repo.RecordScopedParseFailure(ctx, packID, runID, taskID, modContentParserVersion, code, message, revision, now)
		}
	}

	// Idempotency: same sha1 already succeeded.
	if !force && mod.SHA1 != "" {
		current, currentErr := a.repo.HasCurrentScopedParse(ctx, packID, modID, modContentParserVersion, environmentSHA256)
		if currentErr != nil {
			return nil, currentErr
		}
		if current {
			if run, err := a.repo.GetModContentRunBySHA(ctx, mod.ID, mod.SHA1); err == nil && run.Status == "succeeded" {
				return &ParseResult{TotalFiles: run.TotalFiles, ParsedCount: run.ParsedCount, DynamicCount: run.DynamicCount, ErrorCount: run.ErrorCount}, nil
			}
			return &ParseResult{}, nil
		}
	}

	if progress != nil {
		progress(10, "fetching verified content archive")
	}
	var archiveBytes, languageBytes []byte
	var acquired acquiredModArchive
	var declaredVersion, archiveLocation, descriptorPath string
	if mod.ModID == "minecraft" {
		declaredVersion = pack.MCVersion
		archiveLocation = "mojang:client:" + declaredVersion
		descriptorPath = "mojang:version_metadata"
		archiveBytes, err = a.loadMinecraftClientArchive(ctx, declaredVersion)
		if err == nil {
			languageBytes, _ = a.loadVanillaLanguage(ctx, declaredVersion, "zh_cn")
		}
	} else {
		acquired, err = a.fetchModContentArchive(ctx, mod)
		archiveBytes, archiveLocation = acquired.Bytes, acquired.Location
	}
	if err != nil {
		message := "无法读取模组文件，请检查实例文件或下载来源"
		slog.Warn("mod archive unavailable", "pack_id", packID, "mod_id", modID, "task_id", taskID, "cause", err.Error())
		a.finishModContentRun(ctx, runID, mod.PackID, mod.ID, mod.SHA1, "failed", 0, 0, 0, 0, message, now)
		recordScopedFailure("archive_fetch_failed", err.Error())
		return nil, &task.TaskError{Code: "archive_fetch_failed", Message: message, Retryable: true}
	}
	actualSHA1, actualSHA256, actualSHA512, verifyErr := validateMeasuredDownload(mod.SHA1, "", archiveBytes)
	if verifyErr != nil {
		a.finishModContentRun(ctx, runID, mod.PackID, mod.ID, mod.SHA1, "failed", 0, 0, 0, 0, "archive checksum mismatch", now)
		recordScopedFailure("archive_hash_mismatch", verifyErr.Error())
		return nil, &task.TaskError{Code: "archive_hash_mismatch", Message: "content archive checksum mismatch"}
	}
	if progress != nil {
		progress(30, "extracting content")
	}
	extracted, err := extractModContentArchive(ctx, bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		message := "无法提取模组内容，请检查文件完整性"
		if errors.Is(err, ErrJarTooLarge) {
			message = "模组文件超过 200 MB 解析限制"
		} else if errors.Is(err, ErrJarContentTooLarge) {
			message = "模组可解析内容超过 500 MB 限制，未保存不完整结果"
		} else if errors.Is(err, ErrJarTooManyEntries) {
			message = "模组归档条目超过 100000 个解析限制"
		}
		a.finishModContentRun(ctx, runID, mod.PackID, mod.ID, mod.SHA1, "failed", 0, 0, 0, 0, message, now)
		recordScopedFailure("extract_failed", err.Error())
		return nil, &task.TaskError{Code: "extract_failed", Message: message}
	}
	if mod.ModID == "minecraft" {
		extracted.ModID, extracted.Version, extracted.Loader = "minecraft", declaredVersion, "builtin"
		metadata, _ := json.Marshal(map[string]string{"loader": "builtin", "modid": "minecraft", "version": declaredVersion, "source": descriptorPath})
		extracted.Metadata = ContentItem{Kind: "metadata", Path: descriptorPath, Key: "minecraft:metadata", Payload: metadata}
		if len(languageBytes) > 0 {
			extracted.Langs = append(extracted.Langs, ContentItem{Kind: "lang", Path: "assets/minecraft/lang/zh_cn.json", Key: "minecraft:lang/zh_cn", Payload: json.RawMessage(languageBytes)})
			extracted.Stats.TotalFiles++
			extracted.Stats.ParsedCount++
		}
	} else {
		declaredVersion = extracted.Version
		descriptorPath = extracted.Metadata.Path
	}
	canonicalModID := normalizeDeclaredModID(extracted.ModID)
	if canonicalModID == "" || (mod.ModID != "" && canonicalModID != mod.ModID) {
		recordScopedFailure("mod_identity_mismatch", "archive mod id does not match selected mod")
		return nil, &task.TaskError{Code: "mod_identity_mismatch", Message: "archive mod id does not match selected mod"}
	}
	selectedBeforeRecovery := mod
	adoptHashSource := acquired.HashSource != nil && mod.Source == "local" && mod.ProjectID == "" && mod.VersionID == ""
	if acquired.HashSource != nil {
		members, err := a.repo.ListPackMods(ctx, packID)
		if err != nil {
			return nil, err
		}
		for _, member := range members {
			if member.ID != mod.ID && member.ModID == canonicalModID {
				return nil, &task.TaskError{Code: "duplicate_mod_identity", Message: "the same mod id already exists in this pack"}
			}
		}
		if err := a.restoreRecoveredModArchive(ctx, mod, archiveBytes); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			message := "无法恢复缺失模组文件，请检查实例目录或已存在文件"
			recordScopedFailure("archive_restore_failed", err.Error())
			a.finishModContentRun(ctx, runID, mod.PackID, mod.ID, mod.SHA1, "failed", 0, 0, 0, 0, message, now)
			return nil, &task.TaskError{Code: "archive_restore_failed", Message: message, Retryable: true}
		}
		// Only fill an unknown source. Existing release selections remain pins.
		if adoptHashSource {
			mod.Source, mod.ProjectID, mod.VersionID = string(provider.Modrinth), acquired.HashSource.ProjectID, acquired.HashSource.ID
		}
	}
	mod.ModID, mod.SHA1, mod.FileName, mod.Status, mod.UpdatedAt = canonicalModID, actualSHA1, nonEmptyString(mod.FileName, canonicalModID+"-"+declaredVersion+".jar"), "installed", a.now().UnixMilli()
	selection := verifiedPackSelection(mod, declaredVersion, actualSHA256, actualSHA512, archiveLocation, int64(len(archiveBytes)), mod.UpdatedAt)
	if canonicalModID == "minecraft" {
		selection.Acquisition, selection.Platform = "mojang", ""
		selection.RequestedVersion = declaredVersion
		selection.ExternalProjectID, selection.ExternalReleaseID = "", ""
	}
	if len(languageBytes) > 0 {
		langSHA1, langSHA256, _ := measuredArchive(languageBytes)
		selection.AdditionalFiles = append(selection.AdditionalFiles, store.PackScopedInput{File: store.PackScopedFile{ID: store.NewGlobalID("file", langSHA256), SHA256: langSHA256, SHA1: langSHA1, SizeBytes: int64(len(languageBytes)), MediaType: "application/json", Location: "mojang:asset:zh_cn:" + declaredVersion, Verified: true}, Role: "language", LogicalPath: "assets/minecraft/lang/zh_cn.json"})
		selection.ManifestSHA256 = manifestHash(actualSHA256, langSHA256)
		selection.VersionID = store.NewGlobalID("version", canonicalModID+"\x00"+declaredVersion+"\x00"+selection.ManifestSHA256)
		selection.SelectionID = store.NewScopedID("selection", packID, mod.ID+"\x00"+selection.VersionID)
		selection.SourceID = store.NewScopedID("source", packID, selection.SelectionID)
	}
	if err := workgate.Checkpoint(ctx); err != nil {
		return nil, err
	}
	if err := a.repo.WithTx(ctx, func(tx *store.Repository) error {
		current, err := tx.GetPackModInPack(ctx, mod.PackID, mod.ID)
		if err != nil {
			return err
		}
		if current.Source != selectedBeforeRecovery.Source || catalogRelevantModChange(selectedBeforeRecovery, current) {
			return fmt.Errorf("selected mod changed while its archive was being read")
		}
		// These are user fields; parsing must not erase edits made during a download.
		mod.Category, mod.Description, mod.Required = current.Category, current.Description, current.Required
		if adoptHashSource {
			if err := tx.SetPackModPlatform(ctx, mod.PackID, mod.ID, mod.Source, mod.ProjectID, mod.VersionID, mod.UpdatedAt); err != nil {
				return err
			}
		}
		if err := tx.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: mod.SHA1, SHA256: actualSHA256, FilePath: archiveLocation, SizeBytes: int64(len(archiveBytes)), ModIDs: []string{canonicalModID}, Loaders: []string{extracted.Loader}, ParsedAt: mod.UpdatedAt}); err != nil {
			return err
		}
		if err := tx.UpdatePackMod(ctx, mod); err != nil {
			return err
		}
		return tx.EnsurePackSelection(ctx, selection)
	}); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, &task.TaskError{Code: "duplicate_mod_identity", Message: "the same mod id already exists in this pack"}
		}
		return nil, &task.TaskError{Code: "selection_write_failed", Message: err.Error()}
	}

	// Re-check after resolving the archive's measured identity and hash.
	if !force {
		current, currentErr := a.repo.HasCurrentScopedParse(ctx, packID, modID, modContentParserVersion, environmentSHA256)
		if currentErr != nil {
			return nil, currentErr
		}
		if current {
			if run, err := a.repo.GetModContentRunBySHA(ctx, mod.ID, mod.SHA1); err == nil && run.Status == "succeeded" {
				return &ParseResult{TotalFiles: run.TotalFiles, ParsedCount: run.ParsedCount, DynamicCount: run.DynamicCount, ErrorCount: run.ErrorCount}, nil
			}
			return &ParseResult{}, nil
		}
	}

	if err := a.repo.UpsertModContentRun(ctx, store.ModContentRunRecord{
		ID: runID, PackID: mod.PackID, ModID: mod.ID, SHA1: mod.SHA1,
		Status: "running", StartedAt: now,
	}); err != nil {
		return nil, &task.TaskError{Code: "db_error", Message: "failed to record parse run"}
	}

	if progress != nil {
		progress(80, "persisting results")
	}
	records := a.toModContentRecords(extracted, mod)
	finishedAt := a.now().UnixMilli()
	configRevision, err := a.repo.GetPackConfigRevision(ctx, packID)
	if err != nil {
		return nil, &task.TaskError{Code: "db_error", Message: "failed to read pack revision"}
	}
	scoped := store.ScopedParse{
		PackID: packID, RunID: runID, SourceID: selection.SourceID, TaskID: taskID,
		ParserVersion: modContentParserVersion, Environment: json.RawMessage(environmentJSON), EnvironmentSHA256: environmentSHA256, ConfigRevision: configRevision,
		InputSHA256: selection.ManifestSHA256,
		File:        *selection.File, AdditionalFiles: selection.AdditionalFiles,
		LogicalPath: selection.LogicalPath, FileRole: selection.FileRole,
		DeclaredModID: canonicalModID, DeclaredVersion: declaredVersion, DescriptorPath: descriptorPath,
		CreatedAt: now, Definitions: scopedDefinitions(packID, runID, records),
	}
	if err := workgate.RetryWhenIdle(ctx, func(commitCtx context.Context) error {
		return a.repo.PersistScopedParse(commitCtx, scoped)
	}); err != nil {
		a.finishModContentRun(ctx, runID, mod.PackID, mod.ID, mod.SHA1, "failed", 0, 0, 0, 0, "scoped database write failed", now)
		return nil, &task.TaskError{Code: "db_error", Message: "failed to persist versioned parse evidence: " + err.Error()}
	}
	// Atomically replace content rows and mark run as succeeded in one
	// transaction so the two can never diverge.
	if err := workgate.RetryWhenIdle(ctx, func(commitCtx context.Context) error {
		return a.repo.ReplaceModContentAndFinishRun(commitCtx, mod.PackID, mod.ID, records, store.ModContentRunRecord{
			ID: runID, PackID: mod.PackID, ModID: mod.ID, SHA1: mod.SHA1,
			Status:     "succeeded",
			TotalFiles: extracted.Stats.TotalFiles, ParsedCount: extracted.Stats.ParsedCount,
			DynamicCount: extracted.Stats.DynamicCount, ErrorCount: extracted.Stats.ErrorCount,
			StartedAt: now, FinishedAt: finishedAt,
		}, scoped.Definitions...)
	}); err != nil {
		a.finishModContentRun(ctx, runID, mod.PackID, mod.ID, mod.SHA1, "failed", 0, 0, 0, 0, "database write failed", now)
		return nil, &task.TaskError{Code: "db_error", Message: "failed to persist extracted content"}
	}

	_ = store.AddModContentEvidence(ctx, a.repo, mod.PackID, "task:"+taskID, now,
		"mod_content.parsed", mod.ID, map[string]any{
			"mod_id": mod.ID, "sha1": mod.SHA1,
			"parsed_count":  extracted.Stats.ParsedCount,
			"dynamic_count": extracted.Stats.DynamicCount,
			"error_count":   extracted.Stats.ErrorCount,
		})

	return &ParseResult{
		TotalFiles:   extracted.Stats.TotalFiles,
		ParsedCount:  extracted.Stats.ParsedCount,
		DynamicCount: extracted.Stats.DynamicCount,
		ErrorCount:   extracted.Stats.ErrorCount,
	}, nil
}

func scopedDefinitions(packID, runID string, records []store.ModContentRecord) []store.ScopedDefinition {
	result := make([]store.ScopedDefinition, 0, len(records))
	for _, record := range records {
		resourceKey := record.Key
		if resourceKey == "" {
			resourceKey = record.Path
		}
		registry := record.Kind
		if record.Kind == "item_model" {
			switch {
			case strings.Contains(record.Path, "/models/item/"):
				registry = "item"
			case isItemOrBlockModel(record.Path):
				registry = "block"
			default:
				registry = "model"
			}
		} else if record.Kind == "tag" {
			registry = "item"
			if strings.Contains(record.Path, "/tags/block") {
				registry = "block"
			}
		}
		parseStatus, runtimeStatus := "parsed", "static"
		if record.ParseError != "" {
			parseStatus = "invalid"
		} else if record.IsDynamic != 0 {
			parseStatus, runtimeStatus = "partial", "dynamic"
		}
		inputNo := 0
		if record.Path == "assets/minecraft/lang/zh_cn.json" {
			inputNo = 1
		}
		diagnostics, _ := json.Marshal(map[string]string{"parse_error": record.ParseError})
		keyID := store.NewScopedID("key", packID, record.Kind+"\x00"+registry+"\x00"+resourceKey)
		result = append(result, store.ScopedDefinition{
			ID: store.NewScopedID("definition", packID, runID+"\x00"+record.ID), KeyID: keyID,
			Kind: record.Kind, Registry: registry, ResourceKey: resourceKey, ArchivePath: record.Path,
			Payload: json.RawMessage(record.Payload), Diagnostics: diagnostics,
			ParseStatus: parseStatus, RuntimeStatus: runtimeStatus, InputNo: inputNo,
		})
	}
	return result
}

// fetchModJarBytes 取得一个模组的 jar 字节。按可靠性依次尝试，全失败才报错：
//
//  1. 已绑定实例的 mods 目录 → 校验后读取本地文件；
//  2. 平台身份（project/version）→ 走 provider 重新下载；
//  3. file_locations 中登记的下载直链 → 直接取回。
//  4. SHA-1 反查精确平台文件 → 实测校验；本函数只读取，恢复由解析流程负责。
//
// 各路径失败原因一并返回；缺少平台身份不会阻断本地导入模组的解析。
func (a *API) fetchModJarBytes(ctx context.Context, mod store.PackModRecord) ([]byte, error) {
	archive, err := a.fetchModContentArchive(ctx, mod)
	return archive.Bytes, err
}

func (a *API) fetchModContentArchive(ctx context.Context, mod store.PackModRecord) (acquiredModArchive, error) {
	var attempted []string
	if data, err := a.readInstanceModArchive(ctx, mod); err == nil {
		return acquiredModArchive{Bytes: data, Location: mod.Source + ":" + mod.ProjectID + ":" + mod.VersionID}, nil
	} else {
		if ctx.Err() != nil {
			return acquiredModArchive{}, ctx.Err()
		}
		attempted = append(attempted, "local: "+err.Error())
	}

	if mod.Source == "modrinth" || mod.Source == "curseforge" {
		switch {
		case mod.ProjectID == "" || mod.VersionID == "":
			attempted = append(attempted, "provider: 缺 project/version id")
		default:
			ad, err := a.p5Adapter(mod.Source)
			if err != nil {
				attempted = append(attempted, "provider: "+err.Error())
				break
			}
			dl, derr := ad.Download(ctx, provider.DownloadRequest{ProjectID: mod.ProjectID, VersionID: mod.VersionID})
			switch {
			case derr != nil:
				attempted = append(attempted, "provider: "+mapProviderError(derr).Error())
			case len(dl.Content) == 0:
				attempted = append(attempted, "provider: 返回空内容")
			case mod.SHA1 != "" && dl.SHA1 != "" && !strings.EqualFold(mod.SHA1, dl.SHA1):
				// 平台给的字节与清单记录的不一致：不能当成功，继续走后面的路。
				attempted = append(attempted, fmt.Sprintf("provider: sha1 不匹配（期望 %s 实得 %s）", mod.SHA1, dl.SHA1))
			default:
				if _, _, _, err := validateMeasuredDownload(mod.SHA1, "", dl.Content); err != nil {
					attempted = append(attempted, "provider: 实测哈希不匹配")
				} else {
					location := nonEmptyString(dl.DownloadURL, mod.Source+":"+mod.ProjectID+":"+mod.VersionID)
					return acquiredModArchive{Bytes: dl.Content, Location: location}, nil
				}
			}
		}
	} else {
		attempted = append(attempted, "provider: source="+mod.Source+" 没有平台身份")
	}

	// 登记过的下载位置不依赖平台元数据。
	locations, lerr := a.repo.ModFileLocations(ctx, mod.SHA1)
	if lerr != nil {
		attempted = append(attempted, "locations: "+lerr.Error())
	}
	for _, loc := range locations {
		if !provider.IsDirectDownloadURL(loc) {
			// 本地路径只经已绑定实例目录读取，不接受任意登记路径。
			attempted = append(attempted, "location "+loc+": 不是可直接取回的地址")
			continue
		}
		if a.directDownloader == nil {
			attempted = append(attempted, "location "+loc+": direct provider downloader is not configured")
			continue
		}
		dl, derr := a.directDownloader.Download(ctx, loc)
		switch {
		case derr != nil:
			attempted = append(attempted, "location "+loc+": "+derr.Error())
		case mod.SHA1 != "" && dl.SHA1 != "" && !strings.EqualFold(mod.SHA1, dl.SHA1):
			attempted = append(attempted, fmt.Sprintf("location %s: sha1 不匹配（期望 %s 实得 %s）", loc, mod.SHA1, dl.SHA1))
		default:
			if _, _, _, err := validateMeasuredDownload(mod.SHA1, "", dl.Content); err != nil {
				attempted = append(attempted, "location "+loc+": 实测哈希不匹配")
			} else {
				return acquiredModArchive{Bytes: dl.Content, Location: loc}, nil
			}
		}
	}
	if ctx.Err() != nil {
		return acquiredModArchive{}, ctx.Err()
	}
	if recovered, err := a.recoverModArchiveByHash(ctx, mod); err == nil {
		return recovered, nil
	} else {
		attempted = append(attempted, "hash lookup: "+err.Error())
	}
	return acquiredModArchive{}, fmt.Errorf("%w: 已尝试 %s", ErrJarBytesUnavailable, strings.Join(attempted, "；"))
}

// ListModContent returns paginated extracted content for a mod.
func (a *API) ListModContent(ctx context.Context, packID, modID, kind string, limit int, cursor string) ([]ModContentItem, string, int, *ModContentRun, error) {
	if err := a.ready(); err != nil {
		return nil, "", 0, nil, err
	}
	if kind != "" && !validContentKinds[kind] {
		return nil, "", 0, nil, ErrInvalidContentKind
	}
	if _, err := a.repo.GetPackModInPack(ctx, packID, modID); err != nil {
		return nil, "", 0, nil, &DomainError{Status: 404, Code: "mod_not_found", Message: "mod not found in this pack"}
	}
	if limit <= 0 || limit > 5000 {
		limit = 100
	}
	run, err := a.repo.LatestModContentRun(ctx, modID)
	if err != nil {
		return nil, "", 0, nil, ErrModContentNotParsed
	}
	records, nextCursor, total, err := a.repo.ListModContent(ctx, packID, modID, kind, limit, cursor)
	if err != nil {
		return nil, "", 0, nil, err
	}
	items := make([]ModContentItem, 0, len(records))
	for _, r := range records {
		items = append(items, toModContentItem(r))
	}
	return items, nextCursor, total, toModContentRun(run), nil
}

// GetModContent returns one extracted content row by id.
func (a *API) GetModContent(ctx context.Context, packID, modID, contentID string) (ModContentItem, error) {
	if err := a.ready(); err != nil {
		return ModContentItem{}, err
	}
	r, err := a.repo.GetModContent(ctx, packID, modID, contentID)
	if err != nil {
		return ModContentItem{}, err
	}
	return toModContentItem(r), nil
}

// GetModContentRun returns the latest parse run for a mod.
func (a *API) GetModContentRun(ctx context.Context, packID, modID string) (*ModContentRun, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	if _, err := a.repo.GetPackModInPack(ctx, packID, modID); err != nil {
		return nil, &DomainError{Status: 404, Code: "mod_not_found", Message: "mod not found in this pack"}
	}
	run, err := a.repo.LatestModContentRun(ctx, modID)
	if err != nil {
		return nil, ErrModContentNotParsed
	}
	return toModContentRun(run), nil
}

// --- internal helpers ---

func (a *API) finishModContentRun(ctx context.Context, runID, packID, modID, sha1, status string, totalFiles, parsedCount, dynamicCount, errorCount int, errorMessage string, startedAt int64) {
	finished := a.now().UnixMilli()
	_ = a.repo.UpsertModContentRun(ctx, store.ModContentRunRecord{
		ID: runID, PackID: packID, ModID: modID, SHA1: sha1, Status: status,
		TotalFiles: totalFiles, ParsedCount: parsedCount, DynamicCount: dynamicCount,
		ErrorCount: errorCount, ErrorMessage: errorMessage,
		StartedAt: startedAt, FinishedAt: finished,
	})
}

func (a *API) toModContentRecords(ext *ExtractedContent, mod store.PackModRecord) []store.ModContentRecord {
	now := a.now().UnixMilli()
	all := make([]ContentItem, 0, 64)
	if ext.Metadata.Kind != "" {
		all = append(all, ext.Metadata)
	}
	all = append(all, ext.Recipes...)
	all = append(all, ext.Items...)
	all = append(all, ext.Structures...)
	all = append(all, ext.Worldgen...)
	all = append(all, ext.LootTables...)
	all = append(all, ext.Advancements...)
	all = append(all, ext.Tags...)
	all = append(all, ext.Langs...)
	all = append(all, ext.Textures...)
	all = append(all, ext.ItemIcons...)

	out := make([]store.ModContentRecord, 0, len(all))
	for i, item := range all {
		payload := item.Payload
		if len(payload) == 0 {
			payload = json.RawMessage(`{}`)
		}
		out = append(out, store.ModContentRecord{
			ID:     fmt.Sprintf("mc-%s-%06d", mod.ID, i),
			PackID: mod.PackID, ModID: mod.ID,
			Modid: ext.ModID, Version: ext.Version,
			Kind: item.Kind, Path: item.Path, Key: item.Key,
			Payload: string(payload), IsDynamic: boolInt64(item.IsDynamic),
			ParseError: item.ParseError, ParsedAt: now,
		})
	}
	return out
}

func toModContentItem(r store.ModContentRecord) ModContentItem {
	return ModContentItem{
		ID: r.ID, Kind: r.Kind, Path: r.Path, Key: r.Key,
		Payload: json.RawMessage(r.Payload), IsDynamic: r.IsDynamic != 0,
		ParseError: r.ParseError,
	}
}

func toModContentRun(r store.ModContentRunRecord) *ModContentRun {
	run := &ModContentRun{
		Status: r.Status, ParsedCount: r.ParsedCount, DynamicCount: r.DynamicCount,
		ErrorCount: r.ErrorCount, TotalFiles: r.TotalFiles, ErrorMessage: r.ErrorMessage,
	}
	if r.FinishedAt > 0 {
		run.ParsedAt = time.UnixMilli(r.FinishedAt).UTC().Format(time.RFC3339)
	}
	return run
}

func boolInt64(v bool) int64 {
	if v {
		return 1
	}
	return 0
}
