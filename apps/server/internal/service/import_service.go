package service

import (
	"archive/zip"
	"context"
	"crypto/sha1" //nolint:gosec // 与 mrpack 清单算法一致，非安全用途
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/config"
	"mpackstation/internal/provider"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

const (
	ImportSourceCurseForgeURL = "curseforge_url"
	ImportSourceModrinthURL   = "modrinth_url"
	ImportSourceLocalZip      = "local_zip"
)

var (
	// ErrImportInvalidSource means the URL is well-formed https but its host
	// does not belong to the declared platform (semantic, 422).
	ErrImportInvalidSource = errors.New("invalid import source")
	ErrImportUnsafeArchive = errors.New("unsafe import archive")
	// ErrImportExpired means the preview expired before being consumed (410).
	ErrImportExpired = errors.New("import preview expired")
	// ErrImportConsumed means the preview was already consumed and the original
	// task can no longer be located (409 import_preview_consumed).
	ErrImportConsumed = errors.New("import preview consumed")
)

type ImportPreviewInput struct {
	Source  string
	URL     string
	Content []byte
	// Path 是本机整合包文件的绝对路径（2026-10-05 用户定稿：导入不走内容上传，
	// 后端直接读盘）。与 Content 二选一；local_zip 来源两者都接受。
	Path string `json:"path"`
}

// ImportPreview is the two-phase import handshake DTO. D-4: keys are always
// present; packName is "" when the source does not declare one yet (URL
// sources resolve the name at task time).
type ImportPreview struct {
	ID         string `json:"id"`
	Token      string `json:"token"`
	InputHash  string `json:"inputHash"`
	Source     string `json:"source"`
	ExpiresAt  string `json:"expiresAt"`
	EntryCount int    `json:"entryCount"`
	PackName   string `json:"packName"`
}

type ImportConfirmInput struct {
	PreviewID, Token, InputHash, IdempotencyKey string
}

type ImportService struct {
	repo    *store.Repository
	queue   *task.Queue
	dataDir string
	now     func() time.Time
	// registry 是组合根注入的 provider 适配器表，与 API 共用同一个实例：
	// 设置页热注册 CurseForge key 时导入侧同步生效。导入不自己造适配器。
	registry         *provider.Registry
	directDownloader *provider.DirectDownloadExecutor
	stager           *blobstore.Stager
	projectRoot      func() (string, error)
	downloadWorkers  int
}

func NewImportService(db *sql.DB, readers ...*sql.DB) *ImportService {
	s := &ImportService{now: time.Now, projectRoot: config.ResolveProjectRoot, downloadWorkers: config.Default().DownloadConcurrency, directDownloader: provider.NewDirectDownloadExecutor(provider.URLPolicy{}, nil)}
	if db == nil {
		return s
	}
	s.repo = repositoryWithReaders(db, readers)
	s.dataDir, _ = s.repo.DatabaseDir(context.Background())
	return s
}

// SetDownloadConcurrency sets the import worker budget at process composition.
func (s *ImportService) SetDownloadConcurrency(workers int) {
	s.downloadWorkers = workers
}

// SetTaskQueue injects the process queue used for import submissions.
func (s *ImportService) SetTaskQueue(q *task.Queue) {
	if s != nil {
		s.queue = q
	}
}

// SetDirectDownloader injects the provider-owned URL policy executor.
func (s *ImportService) SetDirectDownloader(d *provider.DirectDownloadExecutor) {
	if s != nil {
		s.directDownloader = d
	}
}

// SetStager injects the shared bounded staging adapter used for imported files.
func (s *ImportService) SetStager(stager *blobstore.Stager) {
	if s != nil {
		s.stager = stager
	}
}

// SetProviderRegistry 注入 provider 适配器（组合根调用一次）。
func (s *ImportService) SetProviderRegistry(r *provider.Registry) {
	if s != nil {
		s.registry = r
	}
}

// importAdapter 取既有 provider 适配器。清单只是"要哪些模组"的清单，下载一律
// 走这条既有管道，导入侧不再自带下载器。
func (s *ImportService) importAdapter(kind string) (provider.Adapter, error) {
	name := provider.Modrinth
	if kind == "curseforge_manifest" {
		name = provider.CurseForge
	}
	if s.registry == nil {
		return nil, &task.TaskError{Code: "import_provider_unavailable", Message: "provider 适配器未装配"}
	}
	ad, err := s.registry.Get(string(name))
	if err != nil {
		msg := fmt.Sprintf("%s 适配器不可用", name)
		if name == provider.CurseForge {
			msg += "：CurseForge 清单的模组要用 CF API 下载，请先在设置里配置 CurseForge Key"
		}
		return nil, &task.TaskError{Code: "import_provider_unavailable", Message: msg}
	}
	return ad, nil
}

func (s *ImportService) Inspect(ctx context.Context, in ImportPreviewInput) (ImportPreview, error) {
	if s == nil || s.repo == nil {
		return ImportPreview{}, ErrUnavailable
	}
	in.Source = normalizeImportSource(in.Source)
	if err := validateImportInput(in); err != nil {
		return ImportPreview{}, err
	}
	data := in.Content
	if in.Source != ImportSourceLocalZip {
		if err := validateImportURL(in.URL, in.Source); err != nil {
			return ImportPreview{}, err
		}
		data = []byte(in.URL)
	}
	h := sha256.Sum256(data)
	inputHash := hex.EncodeToString(h[:])
	id := newID("import")
	tokenBytes := sha256.Sum256([]byte(fmt.Sprintf("%s:%d", id, s.now().UnixNano())))
	token := hex.EncodeToString(tokenBytes[:])
	// 本机路径来源（2026-10-05 用户定稿）：后端直接读盘，不走 base64 内容上传。
	// 暂存文件（base64 上传的落点）在导入完成后会清掉；用户自己的原文件永不删除。
	userPath := strings.TrimSpace(in.Path)
	if in.Source == ImportSourceLocalZip && userPath != "" {
		if !filepath.IsAbs(userPath) {
			return ImportPreview{}, ErrInvalidArgument
		}
		fi, err := os.Stat(userPath)
		if err != nil || fi.IsDir() {
			return ImportPreview{}, ErrImportUnsafeArchive
		}
		if !strings.EqualFold(filepath.Ext(userPath), ".zip") && !strings.EqualFold(filepath.Ext(userPath), ".mrpack") {
			return ImportPreview{}, ErrImportUnsafeArchive
		}
		entryCount, packName, err := inspectArchive(userPath, true)
		if err != nil {
			return ImportPreview{}, err
		}
		now := s.now()
		exp := now.Add(10 * time.Minute)
		h := sha256.Sum256([]byte(fmt.Sprintf("path:%s:%d", userPath, fi.Size())))
		inputHash := hex.EncodeToString(h[:])
		id := newID("import")
		tokenBytes := sha256.Sum256([]byte(fmt.Sprintf("%s:%d", id, s.now().UnixNano())))
		token := hex.EncodeToString(tokenBytes[:])
		if err := s.repo.CreateImportPreview(ctx, store.ImportPreviewRecord{ID: id, TokenHash: hashToken(token), InputHash: inputHash, Source: in.Source, StagedPath: userPath, ExpiresAt: sql.NullInt64{Int64: exp.UnixMilli(), Valid: true}, CreatedAt: sql.NullInt64{Int64: now.UnixMilli(), Valid: true}}); err != nil {
			return ImportPreview{}, err
		}
		return ImportPreview{ID: id, Token: token, InputHash: inputHash, Source: in.Source, ExpiresAt: exp.UTC().Format(time.RFC3339Nano), EntryCount: entryCount, PackName: packName}, nil
	}
	stageDir := filepath.Join(s.dataDir, "tmp")
	if stageDir == "tmp" || stageDir == "." {
		stageDir = os.TempDir()
	}
	if err := os.MkdirAll(stageDir, 0o700); err != nil {
		return ImportPreview{}, err
	}
	stage, err := os.CreateTemp(stageDir, "mpack-import-*")
	if err != nil {
		return ImportPreview{}, err
	}
	stageName := stage.Name()
	defer stage.Close()
	if _, err := stage.Write(data); err != nil {
		_ = os.Remove(stageName)
		return ImportPreview{}, err
	}
	if err := stage.Sync(); err != nil {
		_ = os.Remove(stageName)
		return ImportPreview{}, err
	}
	entryCount, packName, err := inspectArchive(stageName, in.Source == ImportSourceLocalZip)
	if err != nil {
		_ = os.Remove(stageName)
		return ImportPreview{}, err
	}
	now := s.now()
	exp := now.Add(10 * time.Minute)
	if err := s.repo.CreateImportPreview(ctx, store.ImportPreviewRecord{ID: id, TokenHash: hashToken(token), InputHash: inputHash, Source: in.Source, StagedPath: stageName, ExpiresAt: sql.NullInt64{Int64: exp.UnixMilli(), Valid: true}, CreatedAt: sql.NullInt64{Int64: now.UnixMilli(), Valid: true}}); err != nil {
		_ = os.Remove(stageName)
		return ImportPreview{}, err
	}
	return ImportPreview{ID: id, Token: token, InputHash: inputHash, Source: in.Source, ExpiresAt: exp.UTC().Format(time.RFC3339Nano), EntryCount: entryCount, PackName: packName}, nil
}

func (s *ImportService) Confirm(ctx context.Context, in ImportConfirmInput) (*task.Task, bool, error) {
	if s == nil || s.repo == nil || s.queue == nil {
		return nil, false, ErrUnavailable
	}
	if strings.TrimSpace(in.PreviewID) == "" || strings.TrimSpace(in.Token) == "" || strings.TrimSpace(in.IdempotencyKey) == "" {
		return nil, false, ErrInvalidArgument
	}
	if strings.TrimSpace(in.InputHash) == "" || len(in.InputHash) != 64 {
		return nil, false, ErrInvalidArgument
	}
	p, err := s.repo.GetImportPreview(ctx, in.PreviewID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, false, fmt.Errorf("%w: unknown import preview", ErrInvalidArgument)
		}
		return nil, false, err
	}
	if p.TokenHash != hashToken(in.Token) {
		return nil, false, fmt.Errorf("%w: token does not match preview", ErrInvalidArgument)
	}
	if p.InputHash != in.InputHash {
		return nil, false, &DomainError{Status: 422, Code: "import_input_mismatch", Message: "inputHash does not match the previewed input"}
	}
	if p.ConsumedAt.Valid {
		// Same input confirmed again: replay the original task (D-6). Only when
		// the original task is gone do we surface 409 import_preview_consumed.
		if p.ConsumedTaskID != "" {
			if t, gerr := s.queue.Get(ctx, p.ConsumedTaskID); gerr == nil {
				return t, true, nil
			}
		}
		return nil, false, ErrImportConsumed
	}
	if p.ExpiresAt.Valid && p.ExpiresAt.Int64 <= s.now().UnixMilli() {
		return nil, false, ErrImportExpired
	}
	if _, err := s.repo.ConsumeImportPreview(ctx, in.PreviewID, p.TokenHash, in.InputHash, s.now().UnixMilli()); err != nil {
		if errors.Is(err, store.ErrConflict) {
			// Lost a concurrent consume race: re-read and replay that outcome.
			p2, gerr := s.repo.GetImportPreview(ctx, in.PreviewID)
			if gerr == nil && p2.ConsumedAt.Valid && p2.ConsumedTaskID != "" {
				if t, terr := s.queue.Get(ctx, p2.ConsumedTaskID); terr == nil {
					return t, true, nil
				}
			}
			return nil, false, ErrImportConsumed
		}
		return nil, false, err
	}
	payload, _ := json.Marshal(map[string]string{"previewId": p.ID})
	t, reused, err := s.queue.Submit(ctx, task.SubmitRequest{Kind: task.KindImport, Title: "Import pack", Payload: payload, IdempotencyKey: in.IdempotencyKey})
	if err != nil {
		return nil, false, err
	}
	if err := s.repo.SetImportPreviewConsumedTask(ctx, p.ID, t.ID); err != nil {
		return nil, false, err
	}
	return t, reused, nil
}

func (s *ImportService) RegisterTaskHandler(reg *task.Registry) error {
	if s == nil || reg == nil {
		return errors.New("task registry is nil")
	}
	return reg.Register(task.KindImport, task.HandlerFunc(s.handleImportTask))
}
func (s *ImportService) RegisterTaskHandlerOnQueue(q *task.Queue) error {
	if s == nil || q == nil {
		return errors.New("task queue is nil")
	}
	return q.RegisterHandler(task.KindImport, task.HandlerFunc(s.handleImportTask))
}

// importInputVersion 指纹化「这次导入真正要处理的输入」：预览 ID 加上暂存压缩包
// 的内容摘要。大小与修改时间只是提示，不是内容身份——同长度替换、时间戳可回写，
// 都骗得过它；只有摘要把被真正解析和落盘的那份字节固定下来（B-14）。
// 文件读不到就没有可验证的输入版本，此时不予授权而不是放行。
func importInputVersion(stagedPath, previewID string) (string, error) {
	f, err := os.Open(stagedPath)
	if err != nil {
		return "", &task.TaskError{Code: "import_input_unreadable", Message: "导入输入不可读：" + err.Error()}
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", &task.TaskError{Code: "import_input_unreadable", Message: "导入输入不可读：" + err.Error()}
	}
	return digestFields([]byte(previewID), h.Sum(nil)), nil
}

// shortIDOf returns the trailing identifier fragment used in project directory
// names: long enough to disambiguate, short enough to stay readable.
func shortIDOf(id string) string {
	if len(id) > 8 {
		return id[len(id)-8:]
	}
	return id
}

func (s *ImportService) handleImportTask(ctx context.Context, ex *task.Execution) (returnErr error) {
	var payload struct {
		PreviewID string `json:"previewId"`
	}
	if err := json.Unmarshal(ex.Task.Payload, &payload); err != nil || payload.PreviewID == "" {
		return &task.TaskError{Code: "invalid_payload", Message: "invalid import task payload"}
	}
	p, err := s.repo.GetImportPreview(ctx, payload.PreviewID)
	if err != nil {
		return err
	}
	// 业务副作用要的是提交授权，不是「ctx 还活着」（B-14）：下面会建包、建项目目录、
	// 下载并落盘上百个文件，任何一步都必须先证明这一轮执行仍然拥有这个操作，
	// 且被提交的输入与刚校验过的输入是同一个。
	inputVersion, err := importInputVersion(p.StagedPath, payload.PreviewID)
	if err != nil {
		return err
	}
	auth, err := ex.Authorize(ctx, task.Operation{
		Kind: task.KindImport, PackID: ex.Task.PackID, Key: payload.PreviewID,
	}, task.StatusRunning, inputVersion)
	if err != nil {
		return err
	}
	if err := ex.Progress(ctx, 5, "parsing manifest"); err != nil {
		return err
	}
	mft, err := parseImportManifest(p.StagedPath)
	if err != nil {
		return &task.TaskError{Code: "import_parse_failed", Message: "pack archive could not be parsed: " + err.Error()}
	}
	// 项目目录（2026-10-05 用户定稿）：导入的整合包按「每个项目一个目录」落盘，
	// 模组文件直接放进 mods/，并写我们自己的 metadata.json 记录。项目根目录
	// 在设置里可改（appsettings.json，OS 用户配置目录）。目录名要用包 ID，
	// 所以 ID 在提交前先生成，目录本身在提交成功后再落盘（外部动作不进事务）。
	resolveRoot := s.projectRoot
	if resolveRoot == nil {
		resolveRoot = config.ResolveProjectRoot
	}
	root, err := resolveRoot()
	if err != nil {
		return &task.TaskError{Code: "import_project_root", Message: err.Error()}
	}
	api := &API{repo: s.repo, now: s.now}
	// 清单里的名字/版本/加载器仍要过与同步建包同一套校验；否则非法清单会在
	// 提交之后才炸，留下一个半成品包。
	if err := validateCreate(CreatePackInput{Name: mft.Name, MCVersion: mft.MCVersion, Loader: mft.Loader, LoaderVersion: mft.LoaderVersion}); err != nil {
		return &task.TaskError{Code: "import_invalid_pack", Message: err.Error()}
	}
	ids := packIDs{pack: newID("pack"), version: newID("packver")}
	packedAt := s.now().UnixMilli()

	// 建包是第一步不可逆写入。它必须和「这一轮仍然拥有该操作」在同一事务里：
	// 授权读取之后、写入之前的取消/暂停/失权都会让事务内的 fence 重新核对失败，
	// 于是这里不会留下包，也不会留下审计（B-14）。
	var pack store.PackRecord
	var projDir string
	commitErr := ex.CommitEffect(ctx, auth, inputVersion, func(ctx context.Context, tx *store.Repository) error {
		repo := s.repo.OnTaskTransaction(tx)
		name := mft.Name
		input := CreatePackInput{Name: name, MCVersion: mft.MCVersion, Loader: mft.Loader, LoaderVersion: mft.LoaderVersion}
		candidate, _, cerr := api.createPackRows(ctx, repo, ids, packedAt, input, "task:"+ex.Task.ID)
		// 同名包占名（包括软删行——packs.name 的 UNIQUE 不区分状态）：名字追加短后缀
		// 重试一次。导入不许因为重名半途失败（2026-10-05 用户指令）。
		if cerr != nil && strings.Contains(cerr.Error(), "pack_name_duplicate") {
			name = fmt.Sprintf("%s (%s)", mft.Name, s.now().Format("0102-1504"))
			input.Name = name
			candidate, _, cerr = api.createPackRows(ctx, repo, ids, packedAt, input, "task:"+ex.Task.ID)
		}
		if cerr != nil {
			return cerr
		}
		projDir = filepath.Join(root, config.SanitizeDirName(name)+"-"+shortIDOf(candidate.ID))
		if serr := repo.SetPackInstanceDir(ctx, candidate.ID, projDir); serr != nil {
			return serr
		}
		pack = candidate
		return nil
	})
	if commitErr != nil {
		if IsConflict(commitErr) {
			return &task.TaskError{Code: "import_pack_conflict", Message: "导入建包冲突：" + commitErr.Error()}
		}
		return commitErr
	}
	// 包已落库，但「装到哪个目录」是目录真正存在之后才有意义的事实。目录创建是
	// 幂等的外部动作，失败就让任务重试；数据库侧的绑定已在上面的 fence 内完成。
	modsDir := filepath.Join(projDir, "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		return &task.TaskError{Code: "import_project_dir", Message: "create project directory failed: " + err.Error()}
	}
	if s.stager == nil {
		return &task.TaskError{Code: "import_staging_unavailable", Message: "导入文件暂存未装配"}
	}
	operation, err := s.stager.Begin(ctx, "import:"+ex.Task.ID)
	if err != nil {
		return &task.TaskError{Code: "import_staging_unavailable", Message: "无法取得导入暂存预算：" + err.Error()}
	}
	defer func() {
		if err := operation.Close(); err != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("close import staging operation: %w", err))
		}
	}()

	// 模组下载一律走既有 provider 管道，导入只负责「清单 → 下载请求」的翻译：
	//  - Modrinth 清单：files[].downloads[0] 是 CDN 直链，形如
	//    https://cdn.modrinth.com/data/<projectID>/versions/<versionID>/<file>，
	//    取其中两段 ID 即可复用「按版本下载」。
	//  - CurseForge 清单：只有 projectID/fileID（fileID 就是版本 ID），同一管道。
	adapter, aerr := s.importAdapter(mft.Kind)
	if aerr != nil {
		return aerr
	}

	// 心跳独立于下载：单个模组要下几十秒到几分钟（Cobblemon 122MB 实测
	// 50 秒+），期间没有 Progress 上报，30 秒任务租约照样过期——Progress
	// 是同时续租的唯一入口（见 task.Queue.Progress）。
	var lastPct atomic.Int64
	lastPct.Store(10)
	stopBeat := make(chan struct{})
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stopBeat:
				return
			case <-t.C:
				_ = ex.Progress(ctx, float64(lastPct.Load()), "downloading…")
			}
		}
	}()

	// 清单条目是一条条彼此独立的文件，因此并发取。串行会让整包耗时等于
	// 「所有条目之和」（实测 1.1GB / 171 个模组的包，单连接约 100KB/s，
	// 串行要 3 小时以上），并发把每个文件的建连与慢启动开销重叠掉。
	total := len(mft.Files)
	workers := min(max(1, s.downloadWorkers), max(1, total))
	dlCtx, cancelDownload := context.WithCancel(ctx)
	defer cancelDownload()

	type fetchOutcome struct {
		index int
		err   error
	}
	jobs := make(chan int)
	outcomes := make(chan fetchOutcome)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				outcomes <- fetchOutcome{index: i, err: s.fetchImportFile(dlCtx, operation, adapter, &mft.Files[i], mft.Kind, projDir)}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for i := 0; i < total; i++ {
			select {
			case jobs <- i:
			case <-dlCtx.Done():
				return
			}
		}
	}()
	go func() {
		wg.Wait()
		close(outcomes)
	}()

	// 进度只在主协程上报：task.Queue.Progress 是「续租 + 落库」的入口，
	// 并发调用没有必要，也容易把租约时序搞乱。
	done := 0
	var firstErr error
	for outcome := range outcomes {
		if outcome.err != nil {
			if firstErr == nil {
				firstErr = outcome.err
				// 首个失败即收敛：不再派发新条目，在途的等它跑完再退出。
				cancelDownload()
			}
			continue
		}
		done++
		pct := 10 + 80*float64(done)/float64(max(1, total))
		lastPct.Store(int64(pct))
		_ = ex.Progress(ctx, pct, fmt.Sprintf("downloading %d/%d", done, total))
	}
	close(stopBeat)
	if firstErr != nil {
		return firstErr
	}
	if done != total {
		return &task.TaskError{Code: "import_download_failed",
			Message: fmt.Sprintf("下载未完成：%d/%d", done, total)}
	}

	// overrides/：构建产物把平台之外的 jar 直接放在包里（overrides/mods/*.jar），
	// 这部分不联网，解压落盘即可。顺序固定先 overrides/ 后 client-overrides/，
	// 同路径后者胜出（mrpack 规范）。
	if _, err := extractOverrides(p.StagedPath, projDir); err != nil {
		return &task.TaskError{Code: "import_overrides_failed", Message: err.Error()}
	}

	// 包自己携带的模组（清单 downloads 为空）：overrides/ 解压完字节就位了，
	// 这里补上实测哈希与体积，让它们和下载来的模组一样进台账。
	// 字节没到位就如实报错 —— 清单声明了、包里却没有，是个坏包，不能静默跳过。
	for i := range mft.Files {
		spec := &mft.Files[i]
		if !spec.CarriedInPack {
			continue
		}
		abs, perr := safeImportPath(projDir, spec.Path)
		if perr != nil {
			return &task.TaskError{Code: "import_unsafe_path", Message: "清单里的模组路径不合法：" + spec.Path}
		}
		sha1Hex, sha256Hex, ok := fileHashes(abs)
		if !ok {
			return &task.TaskError{Code: "import_carried_file_missing",
				Message: fmt.Sprintf("包内声明了 %s，但 overrides/ 里没有这个文件的字节", filepath.Base(spec.Path))}
		}
		if spec.Sha1 != "" && !strings.EqualFold(spec.Sha1, sha1Hex) {
			return &task.TaskError{Code: "import_carried_file_mismatch",
				Message: fmt.Sprintf("包内 %s 的 sha1 与清单声明不一致（期望 %s，实得 %s）",
					filepath.Base(spec.Path), spec.Sha1, sha1Hex)}
		}
		fi, _ := os.Stat(abs)
		spec.Sha1, spec.SHA256 = sha1Hex, sha256Hex
		if fi != nil {
			spec.Size = fi.Size()
		}
	}

	// 自有 metadata 记录：项目目录里的模组台账（我们自己的格式，不依赖平台清单）。
	meta := map[string]any{
		"format":   "mpackstation-project",
		"version":  1,
		"imported": s.now().UnixMilli(),
		"source":   map[string]any{"kind": mft.Kind, "archive": filepath.Base(p.StagedPath)},
		"pack":     map[string]any{"name": mft.Name, "mcVersion": mft.MCVersion, "loader": mft.Loader, "loaderVersion": mft.LoaderVersion},
	}
	mods := make([]map[string]any, 0, len(mft.Files))
	assets := make([]map[string]any, 0)
	for _, spec := range mft.Files {
		e := map[string]any{"fileName": filepath.Base(spec.Path), "sha1": spec.Sha1, "size": spec.Size, "required": spec.Required}
		e["path"] = filepath.ToSlash(spec.Path)
		if mft.Kind == "modrinth_index" {
			e["origin"] = map[string]any{"provider": "modrinth", "url": spec.URL}
		} else {
			e["origin"] = map[string]any{"provider": "curseforge", "projectID": spec.CFProject, "fileID": spec.CFFile}
		}
		if importFileKind(spec.Path) == "mod" {
			mods = append(mods, e)
		} else {
			e["kind"] = importFileKind(spec.Path)
			assets = append(assets, e)
		}
	}
	meta["mods"] = mods
	meta["files"] = assets
	rawMeta, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(projDir, "metadata.json"), rawMeta, 0o644); err != nil {
		return &task.TaskError{Code: "import_project_meta", Message: "write metadata.json failed: " + err.Error()}
	}

	// 台账入库：每个模组一条 pack_mods，**连同它的来源身份与获取方式一起落库**。
	//
	// 只记文件名与 sha1 是不够的 —— 那样记下来的模组没有出处，下游想重新拿到
	// 这份字节时无从下手（批量解析报 local mod has no persisted jar bytes、
	// 构建报 188 个模组没有可下载地址、物品目录把全部模组判为未解析，三件事
	// 都是这一个原因）。清单里其实已经带了身份和地址，这里只是别把它们丢掉。
	platform := importPlatformName(mft.Kind)
	for i := range mft.Files {
		spec := &mft.Files[i]
		if err := ex.Progress(ctx, 90+8*float64(i)/float64(max(1, len(mft.Files))), "recording "+filepath.Base(spec.Path)); err != nil {
			return err
		}
		if importFileKind(spec.Path) != "mod" {
			origin, _ := json.Marshal(map[string]any{"import_kind": mft.Kind, "path": spec.Path, "download_url": spec.URL})
			if _, err := api.registerImportedAsset(ctx, pack.ID, *spec, origin); err != nil {
				return &task.TaskError{Code: "import_record_failed", Message: fmt.Sprintf("项目文件记录失败：%s（%v）", filepath.Base(spec.Path), err)}
			}
			continue
		}
		display := strings.TrimSuffix(filepath.Base(spec.Path), filepath.Ext(spec.Path))
		in := ImportedModInput{
			DisplayName: display, FileName: filepath.Base(spec.Path),
			SHA1: spec.Sha1, SHA256: spec.SHA256, Size: spec.Size, Required: spec.Required,
			DownloadURL: strings.TrimSpace(spec.URL),
		}
		if rel := strings.TrimSpace(spec.Path); rel != "" {
			in.LocalPath = filepath.ToSlash(rel)
		}
		// 能反解出平台身份就带上：这是下游重新取回字节的首选路径，
		// 也是让这个模组从「无名字节块」变回「某个平台的某个版本」的关键。
		if pid, vid, ok := importDownloadIDs(spec, mft.Kind); ok {
			in.PlanSource, in.PlanProjectID, in.PlanVersionID = platform, pid, vid
		}
		if _, err := api.AddImportedPackMod(ctx, pack.ID, in, "task:"+ex.Task.ID); err != nil {
			return &task.TaskError{Code: "import_record_failed", Message: fmt.Sprintf("模组记录失败：%s（%v）", filepath.Base(spec.Path), err)}
		}
	}
	// C4：导入收尾只写**一条汇总**。以前是「每登记一个模组写一条 Added local xxx」，
	// 一次导入就是 189 条，占掉 activities 九成，真正的动作全被淹掉。
	// 导入本身是一条动作 —— 用户看到的是「导入了 189 个模组」，不是 189 条记录。
	if aerr := s.repo.AddActivity(ctx, store.ActivityRecord{
		ID: newID("activity"), PackID: pack.ID, Kind: "pack", Action: "import",
		Text: fmt.Sprintf("导入了 %d 个模组、%d 个项目文件（%s · %s）", len(mods), len(assets), mft.MCVersion, mft.Loader),
		At:   s.now().UnixMilli(),
	}, map[string]any{"mod_count": len(mods), "file_count": len(assets), "source": mft.Kind}, "task:"+ex.Task.ID); aerr != nil {
		slog.Warn("import summary activity failed", "pack_id", pack.ID, "err", aerr.Error())
	}

	// 暂存临时文件（base64 上传落点）清掉；用户自己的原文件永不删除。
	if isStagedTemp(p.StagedPath, s.dataDir) {
		_ = os.Remove(p.StagedPath)
	}
	return ex.Progress(ctx, 100, fmt.Sprintf("imported %d mods, %d files → %s", len(mods), len(assets), projDir))
}

func validateImportInput(in ImportPreviewInput) error {
	switch in.Source {
	case ImportSourceLocalZip:
		if len(in.Content) == 0 && strings.TrimSpace(in.Path) == "" {
			return ErrInvalidArgument
		}
	case ImportSourceCurseForgeURL, ImportSourceModrinthURL:
		if strings.TrimSpace(in.URL) == "" {
			return ErrInvalidArgument
		}
	default:
		// source outside the closed enum is a structural error (400).
		return ErrInvalidArgument
	}
	return nil
}
func normalizeImportSource(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "curseforge":
		return ImportSourceCurseForgeURL
	case "modrinth":
		return ImportSourceModrinthURL
	case "local":
		return ImportSourceLocalZip
	default:
		return strings.ToLower(strings.TrimSpace(source))
	}
}
func validateImportURL(raw, source string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" {
		// Not a well-formed https URL: structural error (400).
		return ErrInvalidArgument
	}
	h := strings.ToLower(u.Hostname())
	if source == ImportSourceCurseForgeURL && !(h == "curseforge.com" || strings.HasSuffix(h, ".curseforge.com")) {
		return ErrImportInvalidSource
	}
	if source == ImportSourceModrinthURL && !(h == "modrinth.com" || strings.HasSuffix(h, ".modrinth.com")) {
		return ErrImportInvalidSource
	}
	return nil
}
func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func inspectArchive(path string, required bool) (int, string, error) {
	if !required {
		return 0, "", nil
	}
	r, err := zip.OpenReader(path)
	if err != nil {
		return 0, "", ErrImportUnsafeArchive
	}
	defer r.Close()
	if len(r.File) > 50000 {
		return 0, "", ErrImportUnsafeArchive
	}
	var total int64
	name := ""
	for _, f := range r.File {
		if err := validateArchiveName(f.Name); err != nil {
			return 0, "", err
		}
		if f.UncompressedSize64 > 512<<20 || total+int64(f.UncompressedSize64) > 2<<30 {
			return 0, "", ErrImportUnsafeArchive
		}
		total += int64(f.UncompressedSize64)
		if f.Name == "manifest.json" || f.Name == "modrinth.index.json" {
			b, e := readZipEntry(f)
			if e != nil {
				return 0, "", ErrImportUnsafeArchive
			}
			var m map[string]any
			if json.Unmarshal(b, &m) == nil {
				if v, ok := m["name"].(string); ok {
					name = v
				}
			}
		}
	}
	return len(r.File), name, nil
}
func validateArchiveName(name string) error {
	n := strings.ReplaceAll(name, "\\", "/")
	if n == "" || strings.HasPrefix(n, "/") || strings.Contains(n, ":") || strings.HasPrefix(n, "../") || strings.Contains(n, "/../") || n == ".." {
		return ErrImportUnsafeArchive
	}
	return nil
}
func readZipEntry(f *zip.File) ([]byte, error) {
	r, e := f.Open()
	if e != nil {
		return nil, e
	}
	defer r.Close()
	return io.ReadAll(io.LimitReader(r, 1<<20))
}

// importManifest 是两类清单的统一中间表示：Modrinth 的 modrinth.index.json 与
// CurseForge 的 manifest.json（zip 包里本来就带，2026-10-05 确认）。字段对齐后
// 下游（下载/记录/写 metadata）不再关心来源差异。
type importManifest struct {
	Kind          string // modrinth_index | curseforge_manifest
	Name          string
	MCVersion     string
	Loader        string
	LoaderVersion string
	Files         []importFileSpec
}

type importFileSpec struct {
	Path      string // 清单里的目标相对路径（mods/xxx.jar）
	Sha1      string // mrpack 清单自带，下载后强校验；CF 下载后现算
	SHA256    string // 实测回写，落库时作为 file_objects 的主键
	Size      int64
	URL       string // mrpack 直链（cdn.modrinth.com）
	Required  bool
	CFProject int64
	CFFile    int64
	// CarriedInPack：这个文件由包自己携带 —— 清单里 downloads 是空数组，
	// 字节放在 overrides/ 里随包分发（mrpack 规范的语义）。
	// 以前解析要求 URL 非空才收，这类文件被整条丢掉，于是「包里明明带着的
	// 模组」既不进 pack_mods、也不出现在构建产物里，用户看到的是凭空少几个。
	CarriedInPack bool
}

// parseImportManifest 从暂存的 zip/mrpack 里解析清单。两种格式都有官方定义：
// mrpack = modrinth.index.json（files[].downloads 是直链）；CF zip = manifest.json
// （files[].projectID/fileID，下载要过 CF API，密钥是硬前置）。
func parseImportManifest(path string) (*importManifest, error) {
	r, e := zip.OpenReader(path)
	if e != nil {
		return nil, e
	}
	defer r.Close()
	out := &importManifest{Name: "Imported pack", MCVersion: "1.20.1", Loader: "fabric"}
	seen := false
	for _, f := range r.File {
		name := strings.TrimPrefix(f.Name, "/")
		if name != "modrinth.index.json" && name != "manifest.json" {
			continue
		}
		b, e := readZipEntry(f)
		if e != nil {
			continue
		}
		var raw map[string]any
		if json.Unmarshal(b, &raw) != nil {
			continue
		}
		seen = true
		if v, ok := raw["name"].(string); ok && v != "" {
			out.Name = v
		}
		switch name {
		case "modrinth.index.json":
			out.Kind = "modrinth_index"
			// mrpack 规范把 MC 版本放在 dependencies.minecraft（字符串值），
			// 没有顶层 minecraft 对象；只认后者会让版本恒为初始默认值。
			if deps, ok := raw["dependencies"].(map[string]any); ok {
				if v, ok := deps["minecraft"].(string); ok && v != "" {
					out.MCVersion = v
				}
				for _, k := range []string{"fabric-loader", "neoforge", "forge", "quilt-loader"} {
					if v, ok := deps[k].(string); ok && v != "" {
						out.Loader = strings.TrimSuffix(k, "-loader")
						out.LoaderVersion = v
						break
					}
				}
			}
			// 兼容非规范的顶层 minecraft.version（早期或第三方生成器）。
			if m, ok := raw["minecraft"].(map[string]any); ok {
				if v, ok := m["version"].(string); ok && v != "" {
					out.MCVersion = v
				}
			}
			files, _ := raw["files"].([]any)
			for _, it := range files {
				fm, ok := it.(map[string]any)
				if !ok {
					continue
				}
				spec := importFileSpec{Path: jsonStr(fm["path"]), Required: true}
				if h, ok := fm["hashes"].(map[string]any); ok {
					spec.Sha1 = jsonStr(h["sha1"])
				}
				if s, ok := fm["fileSize"].(float64); ok {
					spec.Size = int64(s)
				}
				if env, ok := fm["env"].(map[string]any); ok {
					if c, ok := env["client"].(string); ok && c == "unsupported" {
						spec.Required = false
					}
				}
				if dl, ok := fm["downloads"].([]any); ok && len(dl) > 0 {
					spec.URL = jsonStr(dl[0])
				}
				// downloads 为空 = 这个文件的字节由包自己携带（overrides/）。
				// 它不是「这条记录没用」，恰恰相反：它必须在台账里占一行，
				// 否则构建时这个模组就凭空消失了。
				spec.CarriedInPack = spec.URL == ""
				if spec.Path != "" {
					out.Files = append(out.Files, spec)
				}
			}
		case "manifest.json":
			out.Kind = "curseforge_manifest"
			if m, ok := raw["minecraft"].(map[string]any); ok {
				if v, ok := m["version"].(string); ok && v != "" {
					out.MCVersion = v
				}
				if mls, ok := m["modLoaders"].([]any); ok {
					for _, ml := range mls {
						mo, ok := ml.(map[string]any)
						if !ok {
							continue
						}
						id := jsonStr(mo["id"]) // 形如 "forge-47.2.0"
						for _, k := range []string{"neoforge", "forge", "fabric", "quilt"} {
							if strings.HasPrefix(id, k+"-") {
								out.Loader = k
								out.LoaderVersion = strings.TrimPrefix(id, k+"-")
								break
							}
						}
						if out.Loader != "" {
							break
						}
					}
				}
			}
			files, _ := raw["files"].([]any)
			for _, it := range files {
				fm, ok := it.(map[string]any)
				if !ok {
					continue
				}
				pid, _ := fm["projectID"].(float64)
				fid, _ := fm["fileID"].(float64)
				if pid == 0 || fid == 0 {
					continue
				}
				out.Files = append(out.Files, importFileSpec{
					Path:      fmt.Sprintf("mods/cf-%d-%d.jar", int64(pid), int64(fid)),
					CFProject: int64(pid),
					CFFile:    int64(fid),
					Required:  fm["required"] != false,
				})
			}
		}
		if seen {
			break // 正常只有一个清单；并存时以先读到的一份为准
		}
	}
	if !seen {
		return nil, fmt.Errorf("neither modrinth.index.json nor manifest.json in archive")
	}
	if out.Loader == "" {
		out.Loader = "fabric"
	}
	return out, nil
}

func jsonStr(v any) string {
	s, _ := v.(string)
	return s
}

// isStagedTemp 判断路径是不是导入流程自己的暂存文件（base64 上传落点）。
// 用户通过路径导入的原文件不属于我们，永不删除。
func isStagedTemp(path, dataDir string) bool {
	stageDir := filepath.Join(dataDir, "tmp")
	if stageDir == "tmp" || stageDir == "." {
		stageDir = os.TempDir()
	}
	rel, err := filepath.Rel(stageDir, path)
	if err != nil {
		return false
	}
	return !strings.HasPrefix(rel, "..")
}

// importDownloadAttempts / importDownloadRetryDelay 控制单个文件的取回重试。
//
// 真实链路上单点抖动很常见（国际链路 + CDN 边缘节点切换），而导入是「整包
// 原子成功」的语义：一个文件失败，整包白下。实测 anvilcraft 一次
// `provider unavailable` 就让 188 个文件的导入任务直接失败，所以每个文件
// 允许重试，退避 2s/4s。
const (
	importDownloadAttempts   = 3
	importDownloadRetryDelay = 2 * time.Second
)

// fetchImportFile 取回清单里的一条文件并落盘，含三条语义：
//
//  1. 断点续传：目标文件已存在且 sha1 与清单一致 → 直接复用，不重复下载；
//  2. 取回路径二选一：条目能翻成平台 ID 就走既有 provider 管道；否则按
//     「地址本身即文件位置」的直链直接取，不要求它有平台身份或凭据；
//  3. 校验：清单自带 sha1 时强校验，不一致即失败 —— 不得把坏文件放过。
//
// 并发调用安全：只读写自己的参数（每个条目一块独立内存）与自己的目标路径。
func (s *ImportService) fetchImportFile(ctx context.Context, operation *blobstore.Operation, adapter provider.Adapter, spec *importFileSpec, kind, projDir string) (returnErr error) {
	rel := strings.TrimSpace(spec.Path)
	label := filepath.Base(rel)
	if label == "" || label == "." {
		label = spec.URL
	}

	// 包自己携带的文件不需要下载 —— 字节在 overrides/ 里，解压那一步会落到
	// 实例目录。这里直接返回，后面的哈希与落库在 overrides 解压之后统一补。
	if spec.CarriedInPack {
		return nil
	}

	// 1) 断点续传：清单已给出目标路径时，先看盘上有没有一致的文件。
	dest := ""
	if rel != "" {
		d, perr := safeImportPath(projDir, rel)
		if perr != nil {
			return &task.TaskError{Code: "import_unsafe_path", Message: "清单里的模组路径不合法：" + rel}
		}
		dest = d
		if spec.Sha1 != "" {
			if sha1Hex, sha256Hex, ok := fileHashes(dest); ok && strings.EqualFold(sha1Hex, spec.Sha1) {
				// 盘上的字符串已经是对的：连实测哈希一起回写，
				// 落库时就不必为了拿 sha256 再读一遍 2GB。
				if fi, ferr := os.Stat(dest); ferr == nil {
					spec.Size = fi.Size()
				}
				spec.Sha1, spec.SHA256 = sha1Hex, sha256Hex
				return nil
			}
		}
	}

	// 2) 取回。整包有近百到两百个文件、每个都要跨国际链路，任何一次抖动
	// 都不该让整包失败，所以单个文件允许重试；校验失败也重试（截断下载
	// 同样会表现为 sha1 不匹配）。
	pid, vid, platformBacked := importDownloadIDs(spec, kind)
	if !platformBacked && !provider.IsDirectDownloadURL(spec.URL) {
		return &task.TaskError{Code: "import_download_unsupported",
			Message: "该模组的下载地址既不是平台可解析的形式，也不是可直接取回的直链：" + spec.URL}
	}
	if platformBacked && adapter == nil {
		return &task.TaskError{Code: "import_provider_unavailable", Message: "provider 适配器未装配"}
	}
	if !platformBacked && s.directDownloader == nil {
		return &task.TaskError{Code: "import_provider_unavailable", Message: "direct provider downloader 未装配"}
	}
	if operation == nil {
		return &task.TaskError{Code: "import_staging_unavailable", Message: "导入任务暂存预算未装配"}
	}
	fileRoot, rootErr := openImportFileRoot(ctx, operation, projDir)
	if rootErr != nil {
		return &task.TaskError{Code: "import_project_dir", Message: rootErr.Error()}
	}
	defer func() {
		if err := fileRoot.Close(); err != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("close import target root: %w", err))
		}
	}()

	var (
		res      provider.DownloadReceipt
		staged   *blobstore.Stage
		verified blobstore.VerifiedReceipt
		err      error
		violate  string
	)
	for attempt := 1; attempt <= importDownloadAttempts; attempt++ {
		violate = ""
		if attempt > 1 {
			delay := time.Duration(attempt-1) * importDownloadRetryDelay
			select {
			case <-ctx.Done():
				return &task.TaskError{Code: "import_download_failed",
					Message: fmt.Sprintf("模组下载失败：%s（%v）", label, ctx.Err())}
			case <-time.After(delay):
			}
		}
		candidate, reserveErr := reserveImportStage(ctx, operation, 200<<20)
		if reserveErr != nil {
			return &task.TaskError{Code: "import_staging_unavailable", Message: fmt.Sprintf("无法取得模组暂存预算：%s（%v）", label, reserveErr)}
		}
		if platformBacked {
			streamer, ok := adapter.(provider.StreamingDownloader)
			if !ok {
				err = errors.New("provider adapter does not support streaming downloads")
			} else {
				res, err = streamer.DownloadTo(ctx, provider.DownloadRequest{ProjectID: pid, VersionID: vid}, candidate)
			}
		} else {
			// 清单给的地址本身就是文件位置（如 CurseForge CDN 直链）：直接取，
			// 不需要平台元数据，也不需要凭据。
			res, err = s.directDownloader.DownloadTo(ctx, spec.URL, candidate)
		}
		if err == nil {
			verified, err = candidate.Seal(ctx, blobstore.ExpectedDigests{SHA1: res.SHA1, SHA256: res.SHA256, Size: res.Size})
		}
		if err == nil && spec.Sha1 != "" && !strings.EqualFold(spec.Sha1, verified.SHA1) {
			violate = fmt.Sprintf("sha1 不匹配（期望 %s，实得 %s）", spec.Sha1, verified.SHA1)
			err = errors.New("sha1 mismatch")
		}
		if err != nil {
			if cleanupErr := candidate.DiscardContext(context.Background()); cleanupErr != nil {
				return &task.TaskError{Code: "import_staging_cleanup_failed",
					Message: fmt.Sprintf("模组下载失败后暂存清理未完成：%s（%v）", label, errors.Join(err, cleanupErr))}
			}
			continue
		}
		staged = candidate
		violate = ""
		break
	}
	if err != nil {
		if violate != "" {
			return &task.TaskError{Code: "import_download_failed",
				Message: fmt.Sprintf("模组校验失败：%s（%s，已重试 %d 次）", label, violate, importDownloadAttempts)}
		}
		return &task.TaskError{Code: "import_download_failed",
			Message: fmt.Sprintf("模组下载失败：%s（%v，已重试 %d 次）", label, err, importDownloadAttempts)}
	}
	defer func() {
		if err := staged.DiscardContext(context.Background()); err != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("discard import stage: %w", err))
		}
	}()

	// 3) 落盘。
	targetRelative := rel
	if dest == "" {
		name := res.FileName
		if name == "" {
			name = filepath.Base(rel)
		}
		if name == "" || name == "." {
			return &task.TaskError{Code: "import_unsafe_path", Message: "无法确定落盘文件名：" + spec.URL}
		}
		targetRelative = "mods/" + name
		d, perr := safeImportPath(projDir, targetRelative)
		if perr != nil {
			return &task.TaskError{Code: "import_unsafe_path", Message: "清单里的模组路径不合法：" + name}
		}
		dest = d
	}
	target, err := fileRoot.Target(targetRelative)
	if err != nil {
		return &task.TaskError{Code: "import_unsafe_path", Message: "清单里的模组路径不合法：" + rel}
	}
	if err := staged.CommitFile(ctx, target); err != nil {
		return &task.TaskError{Code: "import_project_dir", Message: err.Error()}
	}
	spec.Sha1, spec.SHA256, spec.Size = verified.SHA1, verified.SHA256, verified.Size
	return nil
}

// reserveImportStage owns transient staging-budget backpressure. The stager
// itself is fail-fast for FD permits to avoid hold-and-wait deadlocks; import
// workers queue here, without consuming download retries, until a bounded
// staging lease is available or the task is cancelled/has waited too long.
func reserveImportStage(ctx context.Context, operation *blobstore.Operation, maxBytes int64) (*blobstore.Stage, error) {
	const maxWait = 30 * time.Second
	deadline := time.NewTimer(maxWait)
	defer deadline.Stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		stage, err := operation.Reserve(ctx, blobstore.StageRequest{MaxBytes: maxBytes})
		if err == nil || !errors.Is(err, blobstore.ErrStageBudget) {
			return stage, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, fmt.Errorf("staging budget remained unavailable for %s: %w", maxWait, err)
		case <-ticker.C:
		}
	}
}

func openImportFileRoot(ctx context.Context, operation *blobstore.Operation, path string) (*blobstore.FileRoot, error) {
	const maxWait = 30 * time.Second
	deadline := time.NewTimer(maxWait)
	defer deadline.Stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		root, err := operation.OpenFileRoot(ctx, path)
		if err == nil || !errors.Is(err, blobstore.ErrStageBudget) {
			return root, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, fmt.Errorf("file root budget remained unavailable for %s: %w", maxWait, err)
		case <-ticker.C:
		}
	}
}

// fileHashes 一次读出盘上文件的 sha1 与 sha256。sha256 是 file_objects 的主键，
// 所以「文件已在盘上」这条捷径也必须有它，否则落库时会缺身份。
// 任何读失败都按「不可用」处理 —— 宁可重下一次，也不要把坏文件当成已下好的。
func fileHashes(path string) (sha1Hex, sha256Hex string, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", false
	}
	defer f.Close()
	h1 := sha1.New() //nolint:gosec // 与 mrpack 清单算法一致，非安全用途
	h256 := sha256.New()
	if _, err := io.Copy(io.MultiWriter(h1, h256), f); err != nil {
		return "", "", false
	}
	return hex.EncodeToString(h1.Sum(nil)), hex.EncodeToString(h256.Sum(nil)), true
}

// fileMatchesSHA1 判断盘上文件的 sha1 是否与期望一致。
func fileMatchesSHA1(path, want string) bool {
	got, _, ok := fileHashes(path)
	return ok && strings.EqualFold(got, want)
}

// importPlatformName 把清单类型翻成 pack_mods.source 认识的两个平台名。
// 清单类型是「包格式」（mrpack / CF zip），平台名是「模组来自哪个站」——
// 本项目里两者一一对应。
func importPlatformName(kind string) string {
	if kind == "curseforge_manifest" {
		return "curseforge"
	}
	return "modrinth"
}

// importDownloadIDs 把一个清单文件翻译成既有下载管道认识的一对 ID。
// Modrinth 从 CDN 直链里取，CurseForge 清单直接给了 projectID/fileID。
func importDownloadIDs(spec *importFileSpec, kind string) (string, string, bool) {
	if kind == "curseforge_manifest" {
		if spec.CFProject == 0 || spec.CFFile == 0 {
			return "", "", false
		}
		return strconv.FormatInt(spec.CFProject, 10), strconv.FormatInt(spec.CFFile, 10), true
	}
	return modrinthIDsFromURL(spec.URL)
}

// modrinthIDsFromURL 从 mrpack 清单的 CDN 直链里取出 projectID/versionID：
// https://cdn.modrinth.com/data/<projectID>/versions/<versionID>/<file>
func modrinthIDsFromURL(raw string) (string, string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i := 0; i+3 < len(parts); i++ {
		if parts[i] == "data" && parts[i+2] == "versions" {
			return parts[i+1], parts[i+3], true
		}
	}
	return "", "", false
}

// safeImportPath 把清单里的相对路径落到项目目录内，拒绝任何越出项目目录的路径。
func safeImportPath(root, rel string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == "" || clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", ErrImportUnsafeArchive
	}
	dest := filepath.Join(root, clean)
	if !strings.HasPrefix(dest, filepath.Clean(root)+string(os.PathSeparator)) {
		return "", ErrImportUnsafeArchive
	}
	return dest, nil
}

// extractOverrides 把 mrpack 的 overrides/ 与 client-overrides/ 解到实例根目录，
// 返回落盘文件数。macOS 的 .DS_Store 一类垃圾条目跳过。
func extractOverrides(archivePath, destRoot string) (int, error) {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return 0, ErrImportUnsafeArchive
	}
	defer r.Close()
	root := filepath.Clean(destRoot)
	count := 0
	for _, group := range []string{"overrides/", "client-overrides/"} {
		for _, f := range r.File {
			if !strings.HasPrefix(f.Name, group) || f.FileInfo().IsDir() {
				continue
			}
			if err := validateArchiveName(f.Name); err != nil {
				return count, err
			}
			rel := strings.TrimPrefix(f.Name, group)
			if rel == "" || strings.HasSuffix(rel, ".DS_Store") {
				continue
			}
			dest, perr := safeImportPath(root, rel)
			if perr != nil {
				return count, perr
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return count, err
			}
			if err := writeZipEntryToFile(f, dest); err != nil {
				return count, err
			}
			count++
		}
	}
	return count, nil
}

// writeZipEntryToFile 流式落盘一个 zip 条目（overrides 里可能有几十 MB 的 jar，
// 不能用 readZipEntry 的 1MB 上限）。
func writeZipEntryToFile(f *zip.File, dest string) error {
	src, err := f.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, io.LimitReader(src, 1<<30)); err != nil {
		_ = out.Close()
		_ = os.Remove(dest)
		return err
	}
	return out.Close()
}
