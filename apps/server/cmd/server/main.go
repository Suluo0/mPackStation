// mPackStation 本地服务入口：只做进程装配（参数、数据目录、单实例锁、
// 数据库、HTTP server、优雅退出），路由与中间件在 internal/httpapi。
package main

import (
	"context"
	"flag"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"syscall"
	"time"

	"mpackstation/internal/application/composition"
	"mpackstation/internal/config"
	"mpackstation/internal/httpapi"
	"mpackstation/internal/instlock"
	"mpackstation/internal/logging"
	"mpackstation/internal/service"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

var version = "dev"

func main() {
	// Keep collection pressure predictable during large mounted scans. An
	// explicit operator setting still takes precedence over this soft limit.
	if _, set := os.LookupEnv("GOMEMLIMIT"); !set {
		debug.SetMemoryLimit(672 << 20)
	}
	addr := flag.String("addr", config.ListenAddr, "local listen address")
	dataDir := flag.String("data", config.Default().DataDir, "data directory (db, cache, jars)")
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
	overrides := config.Overrides{}
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "addr":
			overrides.ListenAddr = addr
		case "data":
			overrides.DataDir = dataDir
		case "config":
			overrides.RequireFile = true
		}
	})
	cfg, err := config.Load(path, overrides)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	if err := config.VerifyDataDirectory(cfg.DataDir); err != nil {
		log.Fatalf("inspect data directory: %v", err)
	}
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		log.Fatalf("create data dir: %v", err)
	}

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

	databaseStarted := time.Now()
	log.Printf("startup_phase=%s database upgrade and integrity verification starting (schema target: %d)", (databaseStartupObservation{}).phase(), store.CurrentSchemaVersion)
	db, err := store.Open(filepath.Join(cfg.DataDir, "mpackstation.db"))
	observed := databaseStartupObservation{Finished: true, Duration: time.Since(databaseStarted), Err: err}
	if err != nil {
		log.Fatalf("startup_phase=%s open db: %v", observed.phase(), err)
	}
	defer db.Close()
	log.Printf("startup_phase=%s database upgrade and integrity verification complete (schema: %d, elapsed: %s)", observed.phase(), store.CurrentSchemaVersion, observed.Duration.Round(time.Millisecond))
	reader, err := store.OpenReadOnly(filepath.Join(cfg.DataDir, "mpackstation.db"))
	if err != nil {
		log.Fatalf("open database readers: %v", err)
	}
	defer reader.Close()
	queue, err := task.NewQueue(store.NewTaskStore(db, reader))
	if err != nil {
		log.Fatalf("open task queue: %v", err)
	}
	// provider 适配器要在导入服务建好之前装配：导入任务的下载走这条既有管道，
	// 且与 API 共用同一份实例（设置页热注册 key 时导入同步生效）。
	registry, err := composition.ProviderRegistry(db, cfg.ReadOnlySideEffectQPS)
	if err != nil {
		log.Fatalf("configure providers: %v", err)
	}

	services, err := composition.HTTP(db, reader, registry, queue, cfg)
	if err != nil {
		log.Fatalf("assemble application: %v", err)
	}
	if err := composition.RecoverStaging(context.Background(), db); err != nil {
		log.Fatalf("recover import staging: %v", err)
	}
	projectFiles := services.API
	defer services.API.CloseArchiveIndexes()

	if _, err := queue.Recover(context.Background()); err != nil {
		log.Fatalf("recover tasks: %v", err)
	}
	if err := composition.RecoverCatalogPublications(context.Background(), db, time.Now().UnixMilli()); err != nil {
		log.Fatalf("recover interrupted catalog publications: %v", err)
	}
	// 启动恢复是宿主的生命周期入口，不是某次请求的副作用：崩溃在「暂存」与「确认」之间的
	// 写/移动/删除意图，必须在任何 worker、任何 HTTP 之前被重放或被判定，之后新的写入意图
	// 才会被放行。单个根目录的磁盘打不开只让它自己被判 blocked，不牵动其余根目录；
	// 但连结论都写不进存储时，宁可停在启动阶段，也不要带着一个无人知晓的挂起状态开始服务。
	recovered, err := projectFiles.RecoverProjectFiles(context.Background())
	for _, report := range recovered {
		if report.Status == "blocked" {
			log.Printf("project file recovery blocked for pack %s root %s (%s): %s", report.PackID, report.RootID, report.Reason, report.Detail)
		}
	}
	if len(recovered) > 0 {
		log.Printf("project file recovery reconciled %d project root(s)", len(recovered))
	}
	if err != nil {
		log.Fatalf("recover project files: %v", err)
	}
	indexKinds := []task.Kind{task.KindParseModContent, task.KindCatalogInit}
	worker := task.NewWorker(queue, "server-worker")
	worker.Kinds, worker.ExcludeKinds = indexKinds, true
	idleWorker := task.NewWorker(queue, "index-worker")
	// Explicit catalog tasks do not wait for archive browsing to go idle.
	idleWorker.Kinds = indexKinds
	idleWorker.AfterRun = projectFiles.NotifyCatalogWorkerDone
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	projectDispatchDone := make(chan struct{})
	go func() {
		defer close(projectDispatchDone)
		projectFiles.RunProjectFileDispatcher(ctx)
	}()
	defer func() { stop(); <-projectDispatchDone }()
	recoverDone := make(chan struct{})
	go func() {
		defer close(recoverDone)
		ticker := time.NewTicker(cfg.TaskRecoverInterval)
		defer ticker.Stop()
		var nextCacheGC time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := queue.Recover(ctx); err != nil && ctx.Err() == nil {
					log.Printf("recover expired tasks: %v", err)
				}
				if _, err := projectFiles.CleanupProjectWrites(ctx); err != nil && ctx.Err() == nil {
					log.Printf("cleanup completed project writes: %v", err)
				}
				if now := time.Now(); !now.Before(nextCacheGC) && ctx.Err() == nil {
					if err := projectFiles.ScheduleCacheGC(ctx); err != nil {
						log.Printf("schedule cache cleanup: %v", err)
					} else {
						nextCacheGC = now.Add(time.Hour)
					}
				}
			}
		}
	}()
	defer func() { stop(); <-recoverDone }()
	for _, current := range []*task.Worker{worker, idleWorker} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			if err := current.Run(ctx); err != nil && ctx.Err() == nil {
				log.Printf("task worker %s stopped: %v", current.ID, err)
			}
		}()
		defer func() { stop(); <-done }()
	}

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
	handler, closeWeb := withWorkbench(httpapi.NewRouterWithServices(services, version))
	defer closeWeb()
	server := &http.Server{
		Addr: cfg.ListenAddr, Handler: handler,
		ReadHeaderTimeout: cfg.HTTPReadHeaderTimeout, ReadTimeout: cfg.HTTPReadTimeout,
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
	// 退出前给残留的处理器工作一个有限收尾窗口：超时/取消结束的是任务这一轮，
	// 不是 goroutine 本身（B-12）。仍不退出的要留在日志里，不能无声丢弃。
	if left := queue.Drain(context.Background()); len(left) > 0 {
		log.Printf("task handler work still active at exit: %d record(s)", len(left))
	}
}
