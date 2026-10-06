// mPackStation 本地服务入口：只做进程装配（参数、数据目录、单实例锁、
// 数据库、HTTP server、优雅退出），路由与中间件在 internal/httpapi。
package main

import (
	"context"
	"database/sql"
	"flag"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"mpackstation/internal/config"
	"mpackstation/internal/httpapi"
	"mpackstation/internal/instlock"
	"mpackstation/internal/logging"
	"mpackstation/internal/provider"
	"mpackstation/internal/service"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

var version = "dev"

// providerRegistry assembles real provider adapters. Modrinth works without a
// token for public catalog reads; CurseForge is enabled when a key exists —
// the CURSEFORGE_API_KEY environment variable wins, then the secrets file in
// the user config dir, then the key saved from the settings page (secrets
// table, migrated to the file on first sight). (https://console.curseforge.com).
func providerRegistry(db *sql.DB) *provider.Registry {
	adapters := []provider.Adapter{}
	// Adapter paths already carry the API version prefix (/v2, /v1), so the
	// base URLs must be bare hosts.
	mr, err := provider.NewHTTPAdapter(provider.Modrinth, "https://api.modrinth.com", os.Getenv("MODRINTH_TOKEN"), nil)
	if err == nil {
		adapters = append(adapters, mr)
	}
	key := os.Getenv("CURSEFORGE_API_KEY")
	if key == "" {
		// 密钥文件（OS 用户配置目录，2026-10-05）：/tmp 开发库重启即清，
		// 凭据跨重启靠这份文件。读失败静默退回数据库。
		if secrets, ferr := config.LoadSecretsFile(config.SecretsPath()); ferr == nil {
			key = secrets["curseforge_api_key"]
		} else {
			log.Printf("load secrets file: %v", ferr)
		}
	}
	if key == "" && db != nil {
		if saved, err := store.NewRepository(db).GetSecret(context.Background(), "curseforge_api_key"); err == nil {
			key = saved
			// 旧库迁移：数据库里有、文件里没有 → 落一次文件，此后文件为权威。
			if fileSecrets, ferr := config.LoadSecretsFile(config.SecretsPath()); ferr == nil && fileSecrets["curseforge_api_key"] == "" {
				if serr := config.SaveSecretsFile(config.SecretsPath(), map[string]string{"curseforge_api_key": saved}); serr != nil {
					log.Printf("migrate curseforge key to secrets file: %v", serr)
				}
			}
		} else {
			log.Printf("load saved curseforge key: %v", err)
		}
	}
	if key != "" {
		if cf, err := provider.NewHTTPAdapter(provider.CurseForge, "https://api.curseforge.com", key, nil); err == nil {
			adapters = append(adapters, cf)
		}
	}
	return provider.NewRegistry(adapters...)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:18871", "listen address")
	dataDir := flag.String("data", "../../data", "data directory (db, cache, jars)")
	configPath := flag.String("config", "", "config file path (default: the per-OS user config dir, see config.DefaultPath)")
	flag.Parse()

	// 默认配置文件放在用户目录的 OS 约定位置（Windows %APPDATA%\mPackStation、
	// macOS ~/Library/Application Support/mPackStation、Linux ~/.config/mpackstation，
	// 见 config.DefaultPath），不存在的文件/键一律忽略。优先级：
	// 显式 flag > MPACK_* 环境变量 > 配置文件 > 内置默认。
	path := *configPath
	if path == "" {
		path = config.DefaultPath()
	}
	cfg, err := config.Load(path)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	// 只有显式传的 flag 才覆盖配置文件 —— flag 变量自带默认值，直接覆盖会把
	// 配置文件里的设定静默冲掉。
	explicit := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	if explicit["addr"] {
		cfg.ListenAddr = *addr
	}
	if explicit["data"] {
		cfg.DataDir = *dataDir
	}
	if v := os.Getenv("MPACK_DATA"); v != "" {
		cfg.DataDir = v
	}
	if abs, err := filepath.Abs(cfg.DataDir); err == nil {
		cfg.DataDir = abs
	} else {
		log.Fatalf("resolve data directory: %v", err)
	}

	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		log.Fatalf("create data dir: %v", err)
	}

	// 日志底座（B1）：分级 + 按天落文件 + stdout + 环形缓冲供 /api/logs/tail。
	// 放在数据目录建好之后、其余装配之前，这样从 provider 探测到任务执行
	// 的每一条都进得了文件。写不开日志目录不致命 —— 退回只进内存与 stdout。
	logger, logErr := logging.New(logging.Options{
		Dir:      filepath.Join(cfg.DataDir, "logs"),
		Level:    logging.ParseLevel(cfg.LogLevel),
		MaxBytes: cfg.LogMaxBytes,
		Install:  true,
	})
	if logErr != nil {
		log.Printf("file logging disabled: %v", logErr)
		logger = logging.Nop()
		slog.SetDefault(slog.New(logger))
	}
	defer func() { _ = logger.Close() }()
	slog.Info("server starting",
		"version", version, "data_dir", cfg.DataDir,
		"log_level", logger.Level().String(), "listen", cfg.ListenAddr)

	// 单实例锁：避免两个进程同时写同一个 SQLite 数据库。
	lock, err := instlock.Acquire(cfg.DataDir)
	if err != nil {
		log.Fatalf("acquire instance lock: %v", err)
	}
	defer func() {
		if err := lock.Release(); err != nil {
			log.Printf("release instance lock: %v", err)
		}
	}()

	db, err := store.Open(filepath.Join(cfg.DataDir, "mpackstation.db"))
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer db.Close()
	queue, err := task.NewQueue(db)
	if err != nil {
		log.Fatalf("open task queue: %v", err)
	}
	// provider 适配器要在导入服务建好之前装配：导入任务的下载走这条既有管道，
	// 且与 API 共用同一份实例（设置页热注册 key 时导入同步生效）。
	registry := providerRegistry(db)
	workerService := service.NewP7Service(db)
	if err := workerService.RegisterTaskHandlersOnQueue(queue); err != nil {
		log.Fatalf("register task handlers: %v", err)
	}
	importService := service.NewImportService(db)
	importService.SetProviderRegistry(registry)
	if err := importService.RegisterTaskHandlerOnQueue(queue); err != nil {
		log.Fatalf("register import handler: %v", err)
	}
	if _, err := queue.Recover(context.Background()); err != nil {
		log.Fatalf("recover tasks: %v", err)
	}
	worker := task.NewWorker(queue, "server-worker")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		if err := worker.Run(ctx); err != nil && ctx.Err() == nil {
			log.Printf("task worker stopped: %v", err)
		}
	}()

	// 启动后探测一次双平台可达性并写入 settings, 让状态卡片反映真实结果
	// 而不是永远停在"未探测"。尽力而为, 失败不影响启动。
	go func() {
		probe := service.New(db)
		probe.SetProviderRegistry(registry)
		pctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		probe.ProbeProviderStatus(pctx)
	}()

	log.Printf("mpackstation server listening on http://%s (data: %s)", cfg.ListenAddr, cfg.DataDir)
	server := &http.Server{
		Addr: cfg.ListenAddr, Handler: httpapi.NewRouterWithProviders(db, version, registry, queue),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		// 写超时必须盖得住「一次请求里同步下载一个 jar」这类慢操作。
		// 原来是 60s：添加模组要在请求内把文件整个拉下来再算哈希，
		// 慢网下 2MB 就要 60s+，连接被服务端掐断 —— 前端只看到 502
		// provider unavailable，日志里也只剩一句超时，完全看不出是慢还是坏。
		// 本工具只监听回环、单用户，长写超时没有慢连接攻击面。
		WriteTimeout: cfg.HTTPWriteTimeout, IdleTimeout: 120 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("server shutdown: %v", err)
		}
	}()
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
