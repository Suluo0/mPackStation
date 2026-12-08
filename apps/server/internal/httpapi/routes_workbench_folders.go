package httpapi

import (
	"net/http"

	"mpackstation/internal/service"
)

func registerWorkbenchFolderRoutes(mux *http.ServeMux, app *service.API) {
	mux.HandleFunc("GET /api/packs/{packId}/folders", func(w http.ResponseWriter, r *http.Request) {
		items, err := app.ListWorkbenchFolders(r.Context(), r.PathValue("packId"), r.URL.Query().Get("area"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items), "next_cursor": nil})
	})
	mux.HandleFunc("POST /api/packs/{packId}/folders", func(w http.ResponseWriter, r *http.Request) {
		var body service.CreateWorkbenchFolderInput
		if !decodeJSON(w, r, &body) {
			return
		}
		value, err := app.CreateWorkbenchFolder(r.Context(), r.PathValue("packId"), body, RequestID(r.Context()))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusCreated, value)
	})
	mux.HandleFunc("PATCH /api/packs/{packId}/folders/{folderId}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name string `json:"name"`
		}
		if !decodeJSON(w, r, &body) {
			return
		}
		value, err := app.RenameWorkbenchFolder(r.Context(), r.PathValue("packId"), r.PathValue("folderId"), body.Name, RequestID(r.Context()))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, value)
	})
	mux.HandleFunc("DELETE /api/packs/{packId}/folders/{folderId}", func(w http.ResponseWriter, r *http.Request) {
		if err := app.DeleteEmptyWorkbenchFolder(r.Context(), r.PathValue("packId"), r.PathValue("folderId"), RequestID(r.Context())); err != nil {
			writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
