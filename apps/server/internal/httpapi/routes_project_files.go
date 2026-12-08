package httpapi

import (
	"encoding/base64"
	"net/http"
	"strings"

	"mpackstation/internal/service"
)

// These are the eight endpoints docs/active/api/project-files.md 前置第 6 条 publishes. The handlers do what
// every other route file in this package does and no more: read the headers and query and body into the
// shapes the contract names, hand them to the eight service methods, and translate whatever comes back
// through writeError. Every judgement that needs the disk or the journal — which of 412, 409 and 422 a
// failed write earns, whether a path is a shape error or an unusable path, whether an id was retired —
// already lives in service/project_file_service.go, and its DomainError is writeHTTPError's first branch,
// so this file adds no case to that switch and must not start deciding those things here.

// registerProjectFileRoutes mounts the project-file area: four bounded reads, three writes with expectations,
// one create that branches into a file or a directory, and the change-sequence poll.
func registerProjectFileRoutes(mux *http.ServeMux, app *service.API) {
	mux.HandleFunc("POST /api/packs/{packId}/project-files/register", func(w http.ResponseWriter, r *http.Request) {
		var input service.RegisterProjectFilesInput
		if !decodeJSON(w, r, &input) {
			return
		}
		result, err := app.RegisterProjectFiles(r.Context(), r.PathValue("packId"), r.Header.Get("Idempotency-Key"), input)
		if err != nil {
			writeError(w, r, err)
			return
		}
		projectFileNoStore(w)
		WriteJSON(w, http.StatusOK, result)
	})
	// A listing is one level of one directory that an external writer may have changed a moment ago, so
	// neither a shared cache nor this browser's own may answer it later; the contract fixes this for all
	// four reads here rather than leaving it to each handler.
	mux.HandleFunc("GET /api/packs/{packId}/project-files", func(w http.ResponseWriter, r *http.Request) {
		// A missing limit stays zero so the service applies its own default; an out-of-range or
		// non-numeric one arrives as -1 and the service turns it into the 400 the contract promises.
		limit := queryLimit(r, "limit", 0)
		page, err := app.ListProjectFiles(r.Context(), r.PathValue("packId"),
			r.URL.Query().Get("directoryId"), r.URL.Query().Get("cursor"), limit)
		if err != nil {
			writeError(w, r, err)
			return
		}
		projectFileNoStore(w)
		WriteJSON(w, http.StatusOK, page)
	})
	mux.HandleFunc("GET /api/packs/{packId}/project-files/changes", func(w http.ResponseWriter, r *http.Request) {
		limit := queryLimit(r, "limit", 0)
		page, err := app.ListProjectFileChanges(r.Context(), r.PathValue("packId"), r.URL.Query().Get("cursor"), limit)
		if err != nil {
			writeError(w, r, err)
			return
		}
		projectFileNoStore(w)
		WriteJSON(w, http.StatusOK, page)
	})
	// The metadata read is what a writer uses to obtain its expectation, so the ETag is the answer's own
	// revision and no other header may let a stale copy of it survive.
	mux.HandleFunc("GET /api/packs/{packId}/project-files/{entryId}", func(w http.ResponseWriter, r *http.Request) {
		row, err := app.GetProjectFile(r.Context(), r.PathValue("packId"), r.PathValue("entryId"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		projectFileNoStore(w)
		setProjectFileETag(w, row.Revision)
		WriteJSON(w, http.StatusOK, row)
	})
	// Bytes leave as bytes. The semantics of a project file belong to the paths and the parse layer, so this
	// does not guess a media type, and the conditional headers are the whole protocol for this address.
	mux.HandleFunc("GET /api/packs/{packId}/project-files/{entryId}/content", func(w http.ResponseWriter, r *http.Request) {
		entryID := r.PathValue("entryId")
		var ifMatch string
		if r.Header.Get("If-Match") != "" {
			fingerprint, ok := parseIfMatchFingerprint(r)
			if !ok {
				writeError(w, r, service.ErrInvalidArgument)
				return
			}
			ifMatch = fingerprint
		}
		row, body, err := app.ReadProjectFileContent(r.Context(), r.PathValue("packId"), entryID, ifMatch)
		if err != nil {
			writeError(w, r, err)
			return
		}
		projectFileNoStore(w)
		setProjectFileETag(w, row.Revision)
		// The reader already holds the fingerprint it will compare against, so a conditional that hits costs
		// the caller nothing but the bytes.
		if etag := etagToken(r.Header.Get("If-None-Match")); row.Revision != nil && etag != "" && etag == *row.Revision {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	})
	// One call makes one entry, file or directory, and the idempotency key is required even for a create:
	// the contract makes the intent record (or the directory row's origin key) the replay credential, so a
	// create without a key has no answer to give the retry that will inevitably happen.
	mux.HandleFunc("POST /api/packs/{packId}/project-files", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Kind              string  `json:"kind"`
			Name              string  `json:"name"`
			ParentDirectoryID *string `json:"parentDirectoryId"`
			ContentBase64     *string `json:"contentBase64"`
		}
		if !decodeJSON(w, r, &body) {
			return
		}
		// A create that carries no body at all is the service's case to refuse: it owns the 「kind=file 必须带
		// contentBase64」 judgement, so the handler only decodes what is present. A save has no such branch to
		// fall through to — its body is content and nothing else — so there an absent field is answered here.
		content, ok := projectFileContent(w, r, body.ContentBase64, false)
		if !ok {
			return
		}
		row, reused, err := app.CreateProjectFile(r.Context(), r.PathValue("packId"), service.CreateProjectFileInput{
			IdempotencyKey:    r.Header.Get("Idempotency-Key"),
			Kind:              body.Kind,
			Name:              body.Name,
			ParentDirectoryID: derefDirectoryID(body.ParentDirectoryID),
			Content:           content,
		})
		if err != nil {
			writeError(w, r, err)
			return
		}
		projectFileNoStore(w)
		setProjectFileETag(w, row.Revision)
		WriteJSON(w, http.StatusCreated, projectFileWriteResponse{ProjectFileEntry: row, Reused: reused})
	})
	// A save replaces the whole body, so an expectation is not optional here. parseIfMatchFingerprint is
	// strict enough that a missing or malformed If-Match cannot be mistaken for "do not check".
	mux.HandleFunc("PUT /api/packs/{packId}/project-files/{entryId}", func(w http.ResponseWriter, r *http.Request) {
		ifMatch, ok := requireIfMatchFingerprint(w, r)
		if !ok {
			return
		}
		var body struct {
			ContentBase64 *string `json:"contentBase64"`
		}
		if !decodeJSON(w, r, &body) {
			return
		}
		content, ok := projectFileContent(w, r, body.ContentBase64, true)
		if !ok {
			return
		}
		row, reused, err := app.SaveProjectFile(r.Context(), r.PathValue("packId"), r.PathValue("entryId"),
			r.Header.Get("Idempotency-Key"), ifMatch, content)
		if err != nil {
			writeError(w, r, err)
			return
		}
		projectFileNoStore(w)
		// The new revision is the caller's next expectation; answering with the one it just sent would make
		// its next write fail against its own success.
		setProjectFileETag(w, row.Revision)
		WriteJSON(w, http.StatusOK, projectFileWriteResponse{ProjectFileEntry: row, Reused: reused})
	})
	mux.HandleFunc("POST /api/packs/{packId}/project-files/{entryId}/move", func(w http.ResponseWriter, r *http.Request) {
		ifMatch, ok := requireIfMatchFingerprint(w, r)
		if !ok {
			return
		}
		var body struct {
			Name              string  `json:"name"`
			ParentDirectoryID *string `json:"parentDirectoryId"`
		}
		if !decodeJSON(w, r, &body) {
			return
		}
		row, reused, err := app.MoveProjectFile(r.Context(), r.PathValue("packId"), r.PathValue("entryId"),
			r.Header.Get("Idempotency-Key"), ifMatch, derefDirectoryID(body.ParentDirectoryID), body.Name)
		if err != nil {
			writeError(w, r, err)
			return
		}
		projectFileNoStore(w)
		setProjectFileETag(w, row.Revision)
		WriteJSON(w, http.StatusOK, projectFileWriteResponse{ProjectFileEntry: row, Reused: reused})
	})
	// 204 with an empty body, which is why the replay flag has nowhere to ride here — the contract records
	// that as a decision, and service.DeleteProjectFile still returns the bool the handler drops.
	mux.HandleFunc("DELETE /api/packs/{packId}/project-files/{entryId}", func(w http.ResponseWriter, r *http.Request) {
		ifMatch, ok := requireIfMatchFingerprint(w, r)
		if !ok {
			return
		}
		if _, err := app.DeleteProjectFile(r.Context(), r.PathValue("packId"), r.PathValue("entryId"),
			r.Header.Get("Idempotency-Key"), ifMatch); err != nil {
			writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// projectFileWriteResponse is one written entry plus the replay flag. Embedding the entry keeps a single
// object shape for a write's result, identical to the one the listing and the metadata read produce, so a
// caller cannot get two answers about the same entry that disagree about their keys.
type projectFileWriteResponse struct {
	service.ProjectFileEntry
	Reused bool `json:"reused"`
}

func projectFileNoStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store")
}

func setProjectFileETag(w http.ResponseWriter, revision *string) {
	if revision != nil && *revision != "" {
		w.Header().Set("ETag", `"`+*revision+`"`)
	}
}

// parseIfMatchFingerprint reads the opaque quoted 64-character lowercase hex digest this area uses as its
// revision. It is deliberately a separate parser from parseIfMatch rather than a widening of it: content
// and task drafts address an integer revision with the same header name, and one parser that accepted both
// would silently accept a stale integer expectation as a fingerprint.
func parseIfMatchFingerprint(r *http.Request) (string, bool) {
	value := etagToken(r.Header.Get("If-Match"))
	if len(value) != 64 {
		return "", false
	}
	for _, c := range value {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", false
		}
	}
	return value, true
}

// etagToken unwraps an entity-tag to its opaque value. Anything not spelled as a quoted pair is not an
// ETag this area recognizes, which is what turns a bare or wildcard If-Match into a 400 instead of a
// precondition the caller did not ask for.
func etagToken(header string) string {
	header = strings.TrimSpace(header)
	if len(header) < 2 || header[0] != '"' || header[len(header)-1] != '"' {
		return ""
	}
	return header[1 : len(header)-1]
}

// requireIfMatchFingerprint is the missing-header case the contract refuses instead of treating as "no
// precondition": the module's Save requires a non-empty expectation, so the host must answer the shape
// question itself rather than trade a 400 for whatever the module's ErrPath becomes.
func requireIfMatchFingerprint(w http.ResponseWriter, r *http.Request) (string, bool) {
	ifMatch, ok := parseIfMatchFingerprint(r)
	if !ok {
		writeError(w, r, service.ErrInvalidArgument)
		return "", false
	}
	return ifMatch, true
}

// projectFileContent decodes the base64 body a write carries. An undecodable value is a structural problem
// with the request, so it earns the same 400 as a shapeless name, and the error message says nothing about
// the bytes beyond noting that they did not decode.
func projectFileContent(w http.ResponseWriter, r *http.Request, encoded *string, required bool) ([]byte, bool) {
	if encoded == nil {
		if required {
			writeError(w, r, service.ErrInvalidArgument)
			return nil, false
		}
		return nil, true
	}
	content, err := base64.StdEncoding.DecodeString(*encoded)
	if err != nil {
		writeError(w, r, service.ErrInvalidArgument)
		return nil, false
	}
	return content, true
}

// derefDirectoryID spells an absent or explicit-null parent the same way: the bound project root. The
// contract accepts `"parentDirectoryId":null` as "no parent", so a null is not a directory id to look up.
func derefDirectoryID(id *string) string {
	if id == nil {
		return ""
	}
	return *id
}
