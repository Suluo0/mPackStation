package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/service"
)

func registerCatalogRoutes(mux *http.ServeMux, app *service.API) {
	mux.HandleFunc("GET /api/packs/{packId}/catalog/search-coverage", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		state, err := app.GetCatalogSearchCoverage(r.Context(), r.PathValue("packId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, state)
	})
	mux.HandleFunc("POST /api/packs/{packId}/catalog/prepare-search", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		state, err := app.PrepareCatalogSearch(r.Context(), r.PathValue("packId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusAccepted, state)
	})
	mux.HandleFunc("GET /api/packs/{packId}/catalog/recipe-override", func(w http.ResponseWriter, r *http.Request) {
		state, err := app.GetRecipeOverride(r.Context(), r.PathValue("packId"), r.URL.Query().Get("id"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		projectFileNoStore(w)
		WriteJSON(w, http.StatusOK, state)
	})
	mux.HandleFunc("PUT /api/packs/{packId}/catalog/recipe-override", func(w http.ResponseWriter, r *http.Request) {
		var input service.SaveRecipeOverrideInput
		if !decodeJSON(w, r, &input) {
			return
		}
		state, err := app.SaveRecipeOverride(r.Context(), r.PathValue("packId"), r.URL.Query().Get("id"), r.Header.Get("Idempotency-Key"), input)
		if err != nil {
			writeError(w, r, err)
			return
		}
		projectFileNoStore(w)
		WriteJSON(w, http.StatusOK, state)
	})
	mux.HandleFunc("GET /api/packs/{packId}/catalog/resources/{keyId}/annotations", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit := 0
		if q.Get("limit") != "" {
			value, err := strconv.Atoi(q.Get("limit"))
			if err != nil || value < 1 {
				writeError(w, r, service.ErrInvalidArgument)
				return
			}
			limit = value
		}
		result, err := app.GetCatalogAnnotations(r.Context(), r.PathValue("packId"), q.Get("generation"), r.PathValue("keyId"), q.Get("view"), q.Get("cursor"), limit)
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		WriteJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /api/packs/{packId}/catalog/resources", func(w http.ResponseWriter, r *http.Request) {
		values := r.URL.Query()
		limit := 0
		if raw := values.Get("limit"); raw != "" {
			var err error
			limit, err = strconv.Atoi(raw)
			if err != nil || limit < 1 {
				writeError(w, r, service.ErrInvalidArgument)
				return
			}
		}
		q := resourcefs.Query{Kind: values.Get("kind"), Registry: values.Get("registry"), Text: values.Get("q"), Locale: values.Get("locale"), Source: values.Get("sourceId"), Generation: values.Get("generation"), Cursor: values.Get("cursor"), Limit: limit, RelatedTo: values.Get("relatedTo"), RelatedRegistry: values.Get("relatedRegistry"), Role: values.Get("role")}
		q.AtKey = values.Get("atKey")
		if raw := values.Get("position"); raw != "" {
			position, err := strconv.Atoi(raw)
			if err != nil || position < 0 {
				writeError(w, r, service.ErrInvalidArgument)
				return
			}
			q.Position = &position
		}
		q.Namespace, q.FilterMode = values.Get("ns"), values.Get("fmode")
		q.ParseState = values.Get("parseState")
		q.OutputText = values.Get("outputText")
		q.Sort, q.Order, q.Seek = values.Get("sort"), values.Get("dir"), values.Get("seek")
		switch values.Get("total") {
		case "", "0":
		case "1":
			q.WithTotal = true
		default:
			writeError(w, r, service.ErrInvalidArgument)
			return
		}
		filters, err := service.ParseCatalogFilters(values.Get("f"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		q.Filters = filters
		result, err := app.QueryCatalogResources(r.Context(), r.PathValue("packId"), q)
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		WriteJSON(w, http.StatusOK, result)
	})
	// The detail route shares the page projection SQL and the page's own summary DTO
	// with the row the caller clicked, so it cannot drift into a second read model.
	mux.HandleFunc("GET /api/packs/{packId}/catalog/resources/{keyId}", func(w http.ResponseWriter, r *http.Request) {
		values := r.URL.Query()
		result, err := app.GetCatalogResourceDetail(r.Context(), r.PathValue("packId"), values.Get("generation"), r.PathValue("keyId"), values.Get("locale"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		WriteJSON(w, http.StatusOK, result)
	})
	// Icon bytes travel apart from icon status: the status rows already ride on the JSON
	// reads, while content is one immutable blob per generation, so this responds with the
	// bytes and nothing else. Which generation answered is not in the body — a caller that
	// needs that fact pins the generation it already holds in the query.
	mux.HandleFunc("GET /api/packs/{packId}/catalog/resources/{keyId}/icon", func(w http.ResponseWriter, r *http.Request) {
		values := r.URL.Query()
		generation := values.Get("generation")
		icon, err := app.ReadCatalogIconBytes(r.Context(), r.PathValue("packId"), generation, r.PathValue("keyId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", icon.Mime)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("ETag", `"`+icon.SHA256+`"`)
		// A pinned generation's bytes never change, so the address can be cached for good.
		// An unpinned read follows the current generation and must not be cached at all.
		if generation == "" {
			w.Header().Set("Cache-Control", "private, no-store")
		} else {
			w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(icon.Data)
	})
	mux.HandleFunc("GET /api/packs/{packId}/catalog/names", func(w http.ResponseWriter, r *http.Request) {
		values := r.URL.Query()
		ids, err := service.ParseCatalogNames(values.Get("ids"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		result, err := app.ResolveCatalogNames(r.Context(), r.PathValue("packId"), ids, values.Get("kind"), values.Get("registry"), values.Get("locale"), values.Get("generation"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		WriteJSON(w, http.StatusOK, result)
	})
	// Tag members are a separate bounded read from tag suggestions: a suggestion
	// gives the tag key and its member count, this gives the members themselves and
	// the definition evidence behind each membership.
	mux.HandleFunc("GET /api/packs/{packId}/catalog/tag-members", func(w http.ResponseWriter, r *http.Request) {
		values := r.URL.Query()
		limit, err := catalogHelperLimit(values.Get("limit"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		wantTotal := false
		switch values.Get("total") {
		case "", "0":
		case "1":
			wantTotal = true
		default:
			writeError(w, r, service.ErrInvalidArgument)
			return
		}
		result, err := app.ListCatalogTagMembers(r.Context(), r.PathValue("packId"), values.Get("generation"), values.Get("tagKeyId"), values.Get("locale"), values.Get("cursor"), limit, wantTotal)
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		WriteJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /api/packs/{packId}/catalog/definition", func(w http.ResponseWriter, r *http.Request) {
		result, err := app.GetCatalogDefinition(r.Context(), r.PathValue("packId"), r.URL.Query().Get("generation"), r.URL.Query().Get("keyId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		WriteJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /api/packs/{packId}/catalog/icon", func(w http.ResponseWriter, r *http.Request) {
		icon, err := app.GetCatalogIconAt(r.Context(), r.PathValue("packId"), r.URL.Query().Get("generation"), r.URL.Query().Get("itemId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", icon.Mime)
		if r.URL.Query().Get("generation") == "" {
			w.Header().Set("Cache-Control", "private, no-store")
		} else {
			w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(icon.Data)
	})
	mux.HandleFunc("GET /api/packs/{packId}/catalog/stats", func(w http.ResponseWriter, r *http.Request) {
		result, err := app.GetCatalogStatsForLocale(r.Context(), r.PathValue("packId"), r.URL.Query().Get("generation"), r.URL.Query().Get("locale"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		WriteJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /api/packs/{packId}/catalog/namespaces", func(w http.ResponseWriter, r *http.Request) {
		values := r.URL.Query()
		limit, err := catalogHelperLimit(values.Get("limit"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		result, err := app.ListCatalogNamespaces(r.Context(), r.PathValue("packId"), values.Get("kind"), values.Get("registry"), values.Get("prefix"), values.Get("generation"), values.Get("cursor"), limit)
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		WriteJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /api/packs/{packId}/catalog/tag-suggestions", func(w http.ResponseWriter, r *http.Request) {
		values := r.URL.Query()
		limit, err := catalogHelperLimit(values.Get("limit"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		result, err := app.SuggestCatalogTags(r.Context(), r.PathValue("packId"), values.Get("registry"), values.Get("needle"), values.Get("generation"), limit)
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		WriteJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /api/packs/{packId}/catalog/filter-counts", func(w http.ResponseWriter, r *http.Request) {
		values := r.URL.Query()
		filters, err := service.ParseCatalogFilters(values.Get("f"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		q := resourcefs.Query{Kind: values.Get("kind"), Registry: values.Get("registry"), Generation: values.Get("generation"), FilterMode: values.Get("fmode"), Filters: filters}
		result, err := app.CountCatalogFilters(r.Context(), r.PathValue("packId"), q)
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		WriteJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /api/packs/{packId}/catalog/status", func(w http.ResponseWriter, r *http.Request) {
		result, err := app.GetCatalogStatus(r.Context(), r.PathValue("packId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("POST /api/packs/{packId}/catalog/rebuild", func(w http.ResponseWriter, r *http.Request) {
		item, err := app.SubmitCatalogInit(r.Context(), r.PathValue("packId"), r.URL.Query().Get("locale"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusAccepted, map[string]any{"taskId": item.ID, "status": item.Status})
	})
	mux.HandleFunc("GET /api/packs/{packId}/catalog", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("view") == "workbench-compact" {
			result, err := app.GetCompactWorkbenchCatalog(r.Context(), r.PathValue("packId"), r.URL.Query().Get("locale"))
			if err != nil {
				writeError(w, r, err)
				return
			}
			WriteJSON(w, http.StatusOK, result)
			return
		}
		var result service.ItemCatalog
		var err error
		switch r.URL.Query().Get("view") {
		case "":
			result, err = app.GetItemCatalog(r.Context(), r.PathValue("packId"), r.URL.Query().Get("locale"))
		case "workbench":
			result, err = app.GetWorkbenchCatalog(r.Context(), r.PathValue("packId"), r.URL.Query().Get("locale"))
		default:
			err = service.ErrInvalidArgument
		}
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /api/packs/{packId}/catalog/items/{itemId...}", func(w http.ResponseWriter, r *http.Request) {
		result, err := app.GetCatalogItem(r.Context(), r.PathValue("packId"), strings.TrimPrefix(r.PathValue("itemId"), "/"), r.URL.Query().Get("locale"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /api/packs/{packId}/catalog/tags/{tagId...}", func(w http.ResponseWriter, r *http.Request) {
		result, err := app.GetCatalogTag(r.Context(), r.PathValue("packId"), r.URL.Query().Get("registry"), strings.TrimPrefix(r.PathValue("tagId"), "/"), r.URL.Query().Get("locale"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, result)
	})
}

// catalogHelperLimit keeps an omitted page size at the service default and
// rejects non-numeric or non-positive values as 400.
func catalogHelperLimit(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 {
		return 0, service.ErrInvalidArgument
	}
	return limit, nil
}
