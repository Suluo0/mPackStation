package httpapi

// routes_vcs.go 暴露 B7 的 Git 能力：改动列表 / 初始化 / 提交 / 历史。
// 形态对标 IDEA 的 Commit 与 Git Log 两个工具窗口。

import (
	"encoding/json"
	"net/http"
	"strconv"

	"mpackstation/internal/service"
)

func registerVCSRoutes(mux *http.ServeMux, app *service.API) {
	mux.HandleFunc("GET /api/packs/{packId}/vcs/backups", func(w http.ResponseWriter, r *http.Request) {
		limit := 0
		if raw := r.URL.Query().Get("limit"); raw != "" {
			var err error
			limit, err = strconv.Atoi(raw)
			if err != nil {
				writeError(w, r, service.ErrInvalidArgument)
				return
			}
		}
		v, err := app.ListVCSBackups(r.Context(), r.PathValue("packId"), r.URL.Query().Get("q"), r.URL.Query().Get("cursor"), limit)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, v)
	})
	mux.HandleFunc("GET /api/packs/{packId}/vcs/backups/{backupId}", func(w http.ResponseWriter, r *http.Request) {
		revision := r.URL.Query().Get("revision")
		if revision == "" {
			revision = "latest"
		}
		v, err := app.PreviewVCSBackup(r.Context(), r.PathValue("packId"), r.PathValue("backupId"), revision)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, v)
	})
	mux.HandleFunc("GET /api/packs/{packId}/vcs/backups/{backupId}/download", func(w http.ResponseWriter, r *http.Request) {
		body, err := app.GetVCSBackupBody(r.Context(), r.PathValue("packId"), r.PathValue("backupId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="snapshot-backup.bin"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	})
	mux.HandleFunc("POST /api/packs/{packId}/vcs/backups/{backupId}/restore", func(w http.ResponseWriter, r *http.Request) {
		var body service.VCSBackupRestoreInput
		if !decodeJSON(w, r, &body) {
			return
		}
		v, err := app.RestoreVCSBackup(r.Context(), r.PathValue("packId"), r.PathValue("backupId"), body, RequestID(r.Context()))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, v)
	})
	mux.HandleFunc("GET /api/packs/{packId}/vcs/conflicts", func(w http.ResponseWriter, r *http.Request) {
		result, err := app.PreviewVCSConflicts(r.Context(), r.PathValue("packId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("POST /api/packs/{packId}/vcs/conflicts/resolve", func(w http.ResponseWriter, r *http.Request) {
		var body service.VCSConflictInput
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, r, service.ErrInvalidArgument)
			return
		}
		result, err := app.ResolveVCSConflicts(r.Context(), r.PathValue("packId"), body, RequestID(r.Context()))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, result)
	})
	// 改动列表（含物化：没有 pack-log.json 就没有可跟踪对象）。
	mux.HandleFunc("GET /api/packs/{packId}/vcs/status", func(w http.ResponseWriter, r *http.Request) {
		st, err := app.VCSStatus(r.Context(), r.PathValue("packId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, st)
	})

	mux.HandleFunc("GET /api/packs/{packId}/vcs/diff", func(w http.ResponseWriter, r *http.Request) {
		diff, err := app.PreviewVCSFileDiff(r.Context(), r.PathValue("packId"), r.URL.Query().Get("path"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		WriteJSON(w, http.StatusOK, diff)
	})

	// 初始化仓库 + 首次提交。
	mux.HandleFunc("POST /api/packs/{packId}/vcs/init", func(w http.ResponseWriter, r *http.Request) {
		st, err := app.VCSInit(r.Context(), r.PathValue("packId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, st)
	})

	// 提交。paths 必须明确选择，空选择拒绝，不自动提交全部。
	mux.HandleFunc("POST /api/packs/{packId}/vcs/commit", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Message string   `json:"message"`
			Paths   []string `json:"paths,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, r, &service.DomainError{Status: 400, Code: "bad_request", Message: err.Error()})
			return
		}
		st, err := app.VCSCommitAll(r.Context(), r.PathValue("packId"), body.Message, body.Paths)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, st)
	})

	mux.HandleFunc("GET /api/packs/{packId}/vcs/history", func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		items, err := app.VCSHistory(r.Context(), r.PathValue("packId"), limit)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"commits": items})
	})
	mux.HandleFunc("POST /api/packs/{packId}/vcs/restore/preview", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Commit string `json:"commit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, r, service.ErrInvalidArgument)
			return
		}
		result, err := app.PreviewVCSRestore(r.Context(), r.PathValue("packId"), body.Commit)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("POST /api/packs/{packId}/vcs/restore", func(w http.ResponseWriter, r *http.Request) {
		var body service.VCSRestoreInput
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, r, service.ErrInvalidArgument)
			return
		}
		result, err := app.RestoreVCS(r.Context(), r.PathValue("packId"), body, RequestID(r.Context()))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, result)
	})
}
