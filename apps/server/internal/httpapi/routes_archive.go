package httpapi

import (
	"encoding/base64"
	"mime"
	"net/http"
	"path"
	"strings"
	"unicode/utf8"

	"mpackstation/internal/service"
)

func registerArchiveRoutes(mux *http.ServeMux, app *service.API) {
	mux.HandleFunc("GET /api/packs/{packId}/mods/{modId}/archive/recipes", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		q := r.URL.Query()
		v, err := app.SearchArchiveRecipes(r.Context(), r.PathValue("packId"), r.PathValue("modId"), q.Get("q"), q.Get("cursor"), q.Get("revision"), queryLimit(r, "limit", 50))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, v)
	})
	mux.HandleFunc("GET /api/packs/{packId}/mods/{modId}/archive", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		limit := queryLimit(r, "limit", 50)
		v, err := app.ListArchiveDirectory(r.Context(), r.PathValue("packId"), r.PathValue("modId"), r.URL.Query().Get("path"), r.URL.Query().Get("cursor"), r.URL.Query().Get("revision"), limit)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, v)
	})
	mux.HandleFunc("GET /api/packs/{packId}/mods/{modId}/archive/file", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		v, err := app.ReadArchiveFile(r.Context(), r.PathValue("packId"), r.PathValue("modId"), r.URL.Query().Get("path"), r.URL.Query().Get("revision"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("ETag", `"`+v.Revision+`"`)
		w.Header().Set("Content-Type", v.MediaType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(v.Path)}))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(v.Body)
	})
	mux.HandleFunc("GET /api/packs/{packId}/mods/{modId}/archive/preview", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		v, err := app.ReadArchiveFile(r.Context(), r.PathValue("packId"), r.PathValue("modId"), r.URL.Query().Get("path"), r.URL.Query().Get("revision"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		text := ""
		image := ""
		truncated := len(v.Body) > 1<<20
		if !truncated {
			if utf8.Valid(v.Body) && !strings.ContainsRune(string(v.Body), '\x00') {
				text = string(v.Body)
			}
			if v.MediaType == "image/png" || v.MediaType == "image/jpeg" || v.MediaType == "image/gif" || v.MediaType == "image/webp" {
				image = "data:" + v.MediaType + ";base64," + base64.StdEncoding.EncodeToString(v.Body)
			}
		}
		WriteJSON(w, http.StatusOK, map[string]any{"path": v.Path, "revision": v.Revision, "size": len(v.Body), "mediaType": v.MediaType, "text": text, "image": image, "truncated": truncated})
	})
	mux.HandleFunc("POST /api/packs/{packId}/archive/index", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var body struct {
			Source string `json:"source"`
			Path   string `json:"path"`
		}
		if !decodeJSON(w, r, &body) {
			return
		}
		v, err := app.IndexArchiveContent(r.Context(), r.PathValue("packId"), body.Source, body.Path)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusAccepted, v)
	})
	mux.HandleFunc("GET /api/packs/{packId}/archive/recipe-relations", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		q := r.URL.Query()
		v, err := app.SearchArchiveRecipeRelations(r.Context(), r.PathValue("packId"), q.Get("item"), q.Get("role"), queryLimit(r, "limit", 30), q.Get("poll") == "1", q.Get("cursor"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, v)
	})
	mux.HandleFunc("GET /api/packs/{packId}/archive/search", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		query := r.URL.Query()
		search := app.SearchArchiveContent
		if query.Get("poll") == "1" {
			search = app.PollArchiveContent
		}
		v, err := search(r.Context(), r.PathValue("packId"), query.Get("source"), query.Get("q"), query.Get("kind"), queryLimit(r, "limit", 50))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, v)
	})
}
