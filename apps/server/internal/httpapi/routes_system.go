package httpapi

import (
	"encoding/json"
	"log/slog"
	"mpackstation/internal/logging"
	"mpackstation/internal/service"
	"net/http"
	"strconv"
	"time"
)

func registerSystemRoutes(mux *http.ServeMux, app *service.API, version string) {
	mux.HandleFunc("GET /api/healthz", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "version": version})
	})
	// 工程日志回看（B1）：日志本身写文件，这里只是把内存里最近 N 条读出来，
	// 供「运行栏」在没有会话的时候也能看见后端最近发生了什么。
	// since= 传上次返回的 next_seq 即可只拿增量。
	mux.HandleFunc("GET /api/logs/tail", func(w http.ResponseWriter, r *http.Request) {
		lg, ok := slog.Default().Handler().(*logging.Logger)
		if !ok {
			WriteJSON(w, http.StatusOK, map[string]any{"items": []any{}, "nextSeq": 0, "level": "info"})
			return
		}
		since, _ := strconv.ParseUint(r.URL.Query().Get("since"), 10, 64)
		limit := queryLimit(r, "limit", 200)
		if limit < 0 {
			limit = 200
		}
		items, next := lg.Tail(since, limit)
		WriteJSON(w, http.StatusOK, map[string]any{
			"items": items, "nextSeq": next, "level": lg.Level().String(),
		})
	})
	// Instance identity: which data directory does the process on THIS port
	// actually serve. Startup scripts assert on this before running any write
	// case, so a port collision fails loudly instead of writing into another
	// instance's database. Read-only, no token (see service.InstanceIdentity).
	mux.HandleFunc("GET /api/health/identity", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusOK, app.InstanceIdentity())
	})
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		if err := appReady(app, r); err != nil {
			apiError(w, r, http.StatusServiceUnavailable, "not_ready", "service is not ready")
			return
		}
		health, err := app.SystemHealth(r.Context())
		if err != nil {
			apiError(w, r, http.StatusServiceUnavailable, "not_ready", "service is not ready")
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"status": "ready", "version": version, "db": true, "storageWritable": health.StorageWritable, "time": time.Now().UnixMilli()})
	})
	mux.HandleFunc("GET /api/readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := appReady(app, r); err != nil {
			apiError(w, r, http.StatusServiceUnavailable, "not_ready", "service is not ready")
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"status": "ready", "version": version, "db": true, "time": time.Now().UnixMilli()})
	})
	mux.HandleFunc("GET /api/system/health", func(w http.ResponseWriter, r *http.Request) {
		v, err := app.SystemHealth(r.Context())
		if err != nil {
			writeError(w, r, err)
		} else {
			WriteJSON(w, http.StatusOK, v)
		}
	})
	mux.HandleFunc("GET /api/system/status", func(w http.ResponseWriter, r *http.Request) {
		v, err := app.SystemStatus(r.Context())
		if err != nil {
			writeError(w, r, err)
		} else {
			WriteJSON(w, http.StatusOK, v)
		}
	})
	// CurseForge key management (settings page). PUT validates the key against
	// the live platform before persisting; DELETE clears the stored key. Both
	// take effect immediately, no restart needed. The key value is never
	// returned by any read endpoint.
	mux.HandleFunc("PUT /api/system/providers/curseforge/key", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Key string `json:"key"`
		}
		if !decodeJSON(w, r, &in) {
			return
		}
		if err := app.SetCurseForgeKey(r.Context(), in.Key); err != nil {
			writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /api/system/providers/curseforge/key", func(w http.ResponseWriter, r *http.Request) {
		if err := app.ClearCurseForgeKey(r.Context()); err != nil {
			writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// 项目根目录（2026-10-05）：导入的整合包按每个项目一个目录落在这里面。
	// 设置保存在 OS 用户配置目录的 appsettings.json，跨重启生效。
	mux.HandleFunc("GET /api/system/project-root", func(w http.ResponseWriter, r *http.Request) {
		path, err := app.GetProjectRoot()
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"path": path})
	})
	mux.HandleFunc("PUT /api/system/project-root", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Path string `json:"path"`
		}
		if !decodeJSON(w, r, &in) {
			return
		}
		if err := app.SetProjectRoot(in.Path); err != nil {
			writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/tools/prism/install", func(w http.ResponseWriter, r *http.Request) {
		t, reused, err := app.SubmitPrismInstall(r.Context())
		if err != nil {
			writeError(w, r, err)
			return
		}
		if t == nil {
			WriteJSON(w, http.StatusOK, map[string]any{"started": false, "reason": "already_installed"})
			return
		}
		WriteJSON(w, http.StatusAccepted, map[string]any{"started": true, "reused": reused, "taskId": t.ID})
	})
	mux.HandleFunc("POST /api/tools/prism/login", func(w http.ResponseWriter, r *http.Request) {
		if err := app.LaunchPrismLogin(r.Context()); err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusAccepted, map[string]any{"launched": true})
	})
	// 运行目标解析：选了包就有目录（用户 2026-10-06 口径）。
	// 最近安装的目录 > <dataDir>/instances/<包名> 兜底，同时带回最新 ready
	// mrpack 产物让「安装游戏文件」可以零参数起步。
	mux.HandleFunc("GET /api/packs/{packId}/run-target", func(w http.ResponseWriter, r *http.Request) {
		t, err := app.PackRunTargetForDirectory(r.Context(), r.PathValue("packId"), r.URL.Query().Get("minecraftDir"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, t)
	})
	// B4 收口：把「这个包跑在哪个目录」显式绑定到包上。换了目录就调一次，
	// 之后运行面板永远直接落到这里，不再走推导链。
	mux.HandleFunc("POST /api/packs/{packId}/run-target/bind", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			MinecraftDir string `json:"minecraftDir"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, r, &service.DomainError{Status: 400, Code: "bad_request", Message: err.Error()})
			return
		}
		t, err := app.BindPackInstanceDir(r.Context(), r.PathValue("packId"), body.MinecraftDir)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, t)
	})
	mux.HandleFunc("POST /api/launcher/install", func(w http.ResponseWriter, r *http.Request) {
		var p service.LauncherInstallPayload
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			writeError(w, r, &service.DomainError{Status: 400, Code: "bad_request", Message: err.Error()})
			return
		}
		t, _, err := app.SubmitLauncherInstall(r.Context(), p)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusAccepted, map[string]any{"taskId": t.ID})
	})
	mux.HandleFunc("POST /api/launcher/install/{taskId}/recover", func(w http.ResponseWriter, r *http.Request) {
		item, err := app.RecoverLauncherInstall(r.Context(), r.PathValue("taskId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusAccepted, map[string]any{"taskId": item.ID})
	})
	launch := func(aiDebug bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var p service.LauncherLaunchPayload
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				writeError(w, r, &service.DomainError{Status: 400, Code: "bad_request", Message: err.Error()})
				return
			}
			p.AIDebug = aiDebug
			t, _, err := app.SubmitLauncherLaunch(r.Context(), p)
			if err != nil {
				writeError(w, r, err)
				return
			}
			WriteJSON(w, http.StatusAccepted, map[string]any{"taskId": t.ID})
		}
	}
	mux.HandleFunc("POST /api/launcher/launch", launch(false))
	mux.HandleFunc("POST /api/launcher/launch-ai-debug", launch(true))
	// 已安装版本查询：启动要用内核实际装出来的版本目录 ID，前端必须先能看到它，
	// 否则只能拿包的 mc_version 去猜（缺陷 O2）。
	mux.HandleFunc("GET /api/launcher/installs", func(w http.ResponseWriter, r *http.Request) {
		list, err := app.ListLauncherInstalls(r.Context(), r.URL.Query().Get("packId"), r.URL.Query().Get("minecraftDir"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"installs": list})
	})
	// 内存推荐：按物理内存 + mods/ 里的模组数给出堆区间与 JVM 调优参数。
	// 启动任务在缺参时也走同一套算法兜底，避免前端与服务端两个口径。
	mux.HandleFunc("GET /api/launcher/memory", func(w http.ResponseWriter, r *http.Request) {
		plan, err := app.LauncherMemoryPlan(r.Context(), r.URL.Query().Get("minecraftDir"), r.URL.Query().Get("version"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, plan)
	})
	mux.HandleFunc("GET /api/meta/mc-versions", func(w http.ResponseWriter, r *http.Request) {
		v, err := app.MCVersions(r.Context())
		if err != nil {
			writeError(w, r, err)
		} else {
			WriteJSON(w, http.StatusOK, v)
		}
	})
}
