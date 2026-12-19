package httpapi

import (
	"encoding/json"
	"io"

	"mpackstation/internal/service"
	"net/http"
	"strings"
)

func registerModRoutes(mux *http.ServeMux, app *service.API) {
	mux.HandleFunc("GET /api/packs/{packId}/mods/search-sources", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		items, err := app.ListModSearchSources(r.Context(), r.PathValue("packId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	})
	mux.HandleFunc("GET /api/packs/{packId}/mods/{modId}/description", func(w http.ResponseWriter, r *http.Request) {
		value, err := app.GetModDescription(r.Context(), r.PathValue("packId"), r.PathValue("modId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, value)
	})
	mux.HandleFunc("GET /api/packs/{packId}/assets", func(w http.ResponseWriter, r *http.Request) {
		items, err := app.ListPackAssets(r.Context(), r.PathValue("packId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": nil, "total": len(items)})
	})
	mux.HandleFunc("POST /api/packs/{packId}/mods/{modId}/reclassify-resourcepack", func(w http.ResponseWriter, r *http.Request) {
		var body struct{}
		if !decodeJSON(w, r, &body) {
			return
		}
		asset, err := app.ReclassifyResourcepack(r.Context(), r.PathValue("packId"), r.PathValue("modId"), RequestID(r.Context()))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, asset)
	})
	mux.HandleFunc("GET /api/packs/{packId}/mods", func(w http.ResponseWriter, r *http.Request) {
		var v []service.Mod
		var err error
		if r.URL.Query().Get("includeBuiltin") == "true" {
			v, err = app.ListPackContentSources(r.Context(), r.PathValue("packId"))
		} else {
			v, err = app.ListPackMods(r.Context(), r.PathValue("packId"))
		}
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"items": v, "next_cursor": nil, "total": len(v)})
	})
	mux.HandleFunc("POST /api/packs/{packId}/mods", func(w http.ResponseWriter, r *http.Request) {
		var body service.AddModInput
		if !decodeJSON(w, r, &body) {
			return
		}
		v, err := app.AddPackMod(r.Context(), r.PathValue("packId"), body, RequestID(r.Context()))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusCreated, v)
	})
	mux.HandleFunc("POST /api/packs/{packId}/mods/local", func(w http.ResponseWriter, r *http.Request) {
		var body service.LocalModInput
		if !decodeJSON(w, r, &body) {
			return
		}
		v, err := app.AddLocalPackMod(r.Context(), r.PathValue("packId"), body, RequestID(r.Context()))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusCreated, v)
	})
	mux.HandleFunc("POST /api/packs/{packId}/mods/backfill-sources", func(w http.ResponseWriter, r *http.Request) {
		// 存量修复入口：按文件哈希反查平台版本，把导入时丢掉的来源身份与
		// 下载地址补回去。见 service.BackfillPackModSources 的长注释。
		// 请求体可选：不带也能跑（用默认并发度）。这里不复用 decodeJSON，
		// 那个要求 Content-Type: application/json 且拒绝多余字段，
		// 对一个「参数全都有默认值的操作」来说是没必要的门槛。
		var body struct {
			Concurrency int `json:"concurrency"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body)
		}
		v, err := app.BackfillPackModSources(r.Context(), r.PathValue("packId"), body.Concurrency)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, v)
	})
	mux.HandleFunc("PATCH /api/packs/{packId}/mods/{modId}", func(w http.ResponseWriter, r *http.Request) {
		var body service.UpdateModInput
		if !decodeJSON(w, r, &body) {
			return
		}
		v, err := app.UpdatePackMod(r.Context(), r.PathValue("packId"), r.PathValue("modId"), body, RequestID(r.Context()))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, v)
	})
	mux.HandleFunc("DELETE /api/packs/{packId}/mods/{modId}", func(w http.ResponseWriter, r *http.Request) {
		if err := app.RemovePackMod(r.Context(), r.PathValue("packId"), r.PathValue("modId"), RequestID(r.Context())); err != nil {
			writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/packs/{packId}/mod-search", func(w http.ResponseWriter, r *http.Request) {
		// Contract query param is `q`; `query` kept as a legacy alias.
		q := r.URL.Query().Get("q")
		if q == "" {
			q = r.URL.Query().Get("query")
		}
		in := service.ModSearchInput{Provider: r.URL.Query().Get("provider"), Query: q, MCVersion: r.URL.Query().Get("mcVersion"), Loader: r.URL.Query().Get("loader"), Cursor: r.URL.Query().Get("cursor"), Limit: queryLimit(r, "limit", 20)}
		if in.Limit < 0 {
			apiError(w, r, http.StatusBadRequest, "invalid_argument", "limit must be a positive integer")
			return
		}
		// No provider param: fan the query out to every platform concurrently.
		if strings.TrimSpace(in.Provider) == "" {
			v, err := app.ModSearchAll(r.Context(), r.PathValue("packId"), in)
			if err != nil {
				writeError(w, r, err)
				return
			}
			WriteJSON(w, http.StatusOK, v)
			return
		}
		v, err := app.ModSearch(r.Context(), r.PathValue("packId"), in)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, v)
	})
	mux.HandleFunc("GET /api/packs/{packId}/mod-versions", func(w http.ResponseWriter, r *http.Request) {
		provider, projectID := r.URL.Query().Get("provider"), r.URL.Query().Get("projectId")
		if strings.TrimSpace(provider) == "" || strings.TrimSpace(projectID) == "" {
			apiError(w, r, http.StatusBadRequest, "invalid_argument", "provider and projectId are required")
			return
		}
		rawInc := strings.TrimSpace(r.URL.Query().Get("includeIncompatible"))
		includeIncompatible := strings.EqualFold(rawInc, "true") || rawInc == "1"
		v, err := app.ModVersionsWithOptions(r.Context(), r.PathValue("packId"), provider, projectID, includeIncompatible)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"items": v, "next_cursor": nil, "total": len(v)})
	})
	mux.HandleFunc("GET /api/packs/{packId}/mod-recommendations", func(w http.ResponseWriter, r *http.Request) {
		v, err := app.ListCompatRecommendations(r.Context(), r.PathValue("packId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"items": v, "next_cursor": nil, "total": len(v)})
	})
	mux.HandleFunc("POST /api/packs/{packId}/resolve", func(w http.ResponseWriter, r *http.Request) {
		v, err := app.ResolvePack(r.Context(), r.PathValue("packId"), RequestID(r.Context()))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusAccepted, map[string]any{"lock": v, "status": "resolved"})
	})
	mux.HandleFunc("GET /api/packs/{packId}/locks", func(w http.ResponseWriter, r *http.Request) {
		v, err := app.ListLocks(r.Context(), r.PathValue("packId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"items": v, "next_cursor": nil, "total": len(v)})
	})
	mux.HandleFunc("GET /api/packs/{packId}/conflicts", func(w http.ResponseWriter, r *http.Request) {
		v, err := app.ListConflicts(r.Context(), r.PathValue("packId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"items": v, "next_cursor": nil, "total": len(v)})
	})
	mux.HandleFunc("POST /api/packs/{packId}/conflicts/{conflictId}/resolve", func(w http.ResponseWriter, r *http.Request) {
		if err := app.ResolveConflict(r.Context(), r.PathValue("packId"), r.PathValue("conflictId"), "resolved", RequestID(r.Context())); err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"status": "resolved"})
	})
	mux.HandleFunc("POST /api/packs/{packId}/conflicts/{conflictId}/ignore", func(w http.ResponseWriter, r *http.Request) {
		if err := app.ResolveConflict(r.Context(), r.PathValue("packId"), r.PathValue("conflictId"), "ignored", RequestID(r.Context())); err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"status": "ignored"})
	})
	mux.HandleFunc("GET /api/packs/{packId}/health", func(w http.ResponseWriter, r *http.Request) {
		v, err := app.PackHealth(r.Context(), r.PathValue("packId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, v)
	})
}
