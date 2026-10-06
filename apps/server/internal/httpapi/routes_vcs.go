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
	// 改动列表（含物化：没有 pack-log.json 就没有可跟踪对象）。
	mux.HandleFunc("GET /api/packs/{packId}/vcs/status", func(w http.ResponseWriter, r *http.Request) {
		st, err := app.VCSStatus(r.Context(), r.PathValue("packId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, st)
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

	// 提交。paths 为空 = 全部（IDEA 的「全选」）。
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
}
