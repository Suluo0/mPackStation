package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

func TestProjectFileContentExternalEditUsesObservedRevision(t *testing.T) {
	handler, packID, root := projectFilesFixture(t)
	entry := pfCreate(t, handler, packID, "external-content", "external.txt", "before")
	old := derefString(t, entry.Revision)
	content := []byte("after external edit")
	if err := os.WriteFile(filepath.Join(root, "external.txt"), content, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)
	current := fmt.Sprintf("%x", sum)
	url := "/api/packs/" + packID + "/project-files/" + derefString(t, entry.EntryID) + "/content"
	for _, headers := range []map[string]string{nil, {"If-None-Match": `"` + old + `"`}, {"If-Match": `"` + current + `"`}} {
		res := pfDo(t, handler, http.MethodGet, url, headers, "")
		if res.Code != http.StatusOK || res.Body.String() != string(content) || res.Header().Get("ETag") != `"`+current+`"` {
			t.Fatalf("external read: %d body=%q ETag=%q", res.Code, res.Body.String(), res.Header().Get("ETag"))
		}
	}
	res := pfDo(t, handler, http.MethodGet, url, map[string]string{"If-None-Match": `"` + current + `"`}, "")
	if res.Code != http.StatusNotModified || res.Body.Len() != 0 {
		t.Fatalf("current revision conditional: %d %q", res.Code, res.Body.String())
	}
	res = pfDo(t, handler, http.MethodGet, url, map[string]string{"If-Match": `"` + old + `"`}, "")
	pfWant(t, res, http.StatusPreconditionFailed, "revision_conflict")
	// Observing external bytes does not silently accept them into the write journal.
	res = pfDo(t, handler, http.MethodGet, strings.TrimSuffix(url, "/content"), nil, "")
	if res.Header().Get("ETag") != `"`+old+`"` {
		t.Fatal("a read changed the registered revision")
	}
}

// These cases are the transport half of docs/active/api/project-files.md 前置第 6 条: eight routes, the
// quoted-64-hex If-Match/ETag form, the cache rule that every GET in this area is private/no-store, and the
// `reused` flag riding in the body of the three writes that have one. Nothing here re-tests the domain
// judgements — service/project_file_service_test.go already pins those; these pin what a caller on the wire
// can observe, which is where a handler is allowed to be wrong even when the service is right.

func projectFilesFixture(t *testing.T) (http.Handler, string, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "project-files-http.db"))
	if err != nil {
		t.Fatal(err)
	}
	// Windows refuses to reclaim a temp directory holding an open database file, and the handler under test
	// keeps no handle of its own to close.
	t.Cleanup(func() { _ = db.Close() })
	app := service.New(db)
	pack, err := app.CreatePack(context.Background(), service.CreatePackInput{Name: "Project Files HTTP", MCVersion: "1.20.1", Loader: "fabric"}, "pf-http")
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "instance")
	// The instance directory is created rather than merely named: the module binds a root it can list, and
	// the database file stays in the temp dir above it so it can never appear as a listed entry.
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := store.NewRepository(db).SetPackInstanceDir(context.Background(), pack.ID, filepath.Clean(root)); err != nil {
		t.Fatal(err)
	}
	return newRouter(app, newTaskAPIForTest(db), nil, nil, "test"), pack.ID, root
}

func pfDo(t *testing.T, handler http.Handler, method, path string, headers map[string]string, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	res := httptest.NewRecorder()
	req := p3Request(t, method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	handler.ServeHTTP(res, req)
	return res
}

func pfDecode(t *testing.T, res *httptest.ResponseRecorder, target any) {
	t.Helper()
	if err := json.Unmarshal(res.Body.Bytes(), target); err != nil {
		t.Fatalf("response is not JSON: %v (body=%s)", err, res.Body.String())
	}
}

func pfErrorCode(t *testing.T, res *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	pfDecode(t, res, &body)
	return body.Error.Code
}

func pfErrorDetails(t *testing.T, res *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body struct {
		Error struct {
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	pfDecode(t, res, &body)
	return body.Error.Details
}

func pfWant(t *testing.T, res *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if res.Code != status || pfErrorCode(t, res) != code {
		t.Fatalf("want %d %s, got %d %s body=%s", status, code, res.Code, pfErrorCode(t, res), res.Body.String())
	}
}

// pfCreate is the one shape every case below starts from: a file written through the contract's own POST.
func pfCreate(t *testing.T, handler http.Handler, packID, key, name, content string) service.ProjectFileEntry {
	t.Helper()
	res := pfDo(t, handler, http.MethodPost, "/api/packs/"+packID+"/project-files",
		map[string]string{"Idempotency-Key": key},
		`{"kind":"file","name":`+jsonName(name)+`,"contentBase64":"`+base64.StdEncoding.EncodeToString([]byte(content))+`"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create %s: %d %s", name, res.Code, res.Body.String())
	}
	var out struct {
		service.ProjectFileEntry
		Reused bool `json:"reused"`
	}
	pfDecode(t, res, &out)
	if out.Reused {
		t.Fatalf("create %s reported reused on a fresh key: %s", name, res.Body.String())
	}
	if out.EntryID == nil || out.Kind != "file" {
		t.Fatalf("create %s returned no identity: %+v", name, out)
	}
	return out.ProjectFileEntry
}

func jsonName(name string) string {
	raw, err := json.Marshal(name)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func derefString(t *testing.T, s *string) string {
	t.Helper()
	if s == nil {
		t.Fatal("want a non-null string, got null")
	}
	return *s
}

// TestProjectFileFingerprintIfMatchParser pins the header form the contract fixes in 「revision 的形式」: an
// opaque quoted 64-character lowercase hex digest, with the existing integer parser left alone so the two
// semantics keep coexisting.
func TestProjectFileFingerprintIfMatchParser(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  string
		ok    bool
	}{
		{"quoted lowercase", `"3f2a1b"`, "", false},
		{"full quoted fingerprint", `"` + strings.Repeat("a", 64) + `"`, strings.Repeat("a", 64), true},
		{"unquoted is not an ETag", strings.Repeat("a", 64), "", false},
		{"uppercase is not the stored form", `"` + strings.Repeat("A", 64) + `"`, "", false},
		{"63 characters", `"` + strings.Repeat("a", 63) + `"`, "", false},
		{"65 characters", `"` + strings.Repeat("a", 65) + `"`, "", false},
		{"non hex", `"` + strings.Repeat("g", 64) + `"`, "", false},
		{"empty header", "", "", false},
		{"star", `"*"`, "", false},
		{"integer form is a different header", `"3"`, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/x", nil)
			if tc.value != "" {
				req.Header.Set("If-Match", tc.value)
			}
			got, ok := parseIfMatchFingerprint(req)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("parseIfMatchFingerprint(%q) = %q,%v want %q,%v", tc.value, got, ok, tc.want, tc.ok)
			}
		})
	}
	// The integer parser must not be widened: content drafts and task drafts still speak in integers.
	integer := httptest.NewRequest(http.MethodPut, "/x", nil)
	integer.Header.Set("If-Match", `"`+strings.Repeat("a", 64)+`"`)
	if _, ok := parseIfMatch(integer); ok {
		t.Fatal("parseIfMatch accepted a fingerprint, which would collapse two header semantics into one")
	}
}

// TestProjectFileListEndpointIsOneBoundedLevelWithHeaders checks the read side of the contract: one level,
// bounded page, whole-level total, and the cache header the contract now states as a rule for every GET here.
func TestProjectFileListEndpointIsOneBoundedLevelWithHeaders(t *testing.T) {
	handler, packID, _ := projectFilesFixture(t)
	base := "/api/packs/" + packID + "/project-files"
	pfCreate(t, handler, packID, "k-list-a", "a.json", "first")
	pfCreate(t, handler, packID, "k-list-b", "b.json", "second")

	res := pfDo(t, handler, http.MethodGet, base+"?limit=1", nil, "")
	if res.Code != http.StatusOK {
		t.Fatalf("list: %d %s", res.Code, res.Body.String())
	}
	if cc := res.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Fatalf("list Cache-Control=%q want %q", cc, "private, no-store")
	}
	var page service.ProjectFilePage
	pfDecode(t, res, &page)
	if len(page.Items) != 1 || page.Total != 2 || page.NextCursor == nil || !strings.HasPrefix(derefString(t, page.NextCursor), "pfv1.") || page.Cursor == nil {
		t.Fatalf("list bounded page: items=%d total=%d cursor=%v", len(page.Items), page.Total, page.NextCursor)
	}
	first := page.Items[0]
	if first.Kind != "file" || first.EntryID == nil || first.DirectoryID != nil || first.Path != "a.json" || first.Name != "a.json" {
		t.Fatalf("list row shape: %+v", first)
	}
	if first.Revision == nil || len(derefString(t, first.Revision)) != 64 {
		t.Fatalf("list row revision: %+v", first)
	}

	firstCursor := derefString(t, page.Cursor)
	pfCreate(t, handler, packID, "k-list-c", "c.json", "created after first page")
	res = pfDo(t, handler, http.MethodGet, base+"?cursor="+derefString(t, page.NextCursor), nil, "")
	pfDecode(t, res, &page)
	if len(page.Items) != 1 || page.Items[0].Name != "b.json" || page.NextCursor != nil || page.Total != 2 {
		t.Fatalf("second page: %+v", page)
	}

	res = pfDo(t, handler, http.MethodGet, base+"?limit=1&cursor="+firstCursor, nil, "")
	pfDecode(t, res, &page)
	if page.Total != 2 || len(page.Items) != 1 || page.Items[0].Name != "a.json" {
		t.Fatalf("back to original page: %+v", page)
	}
	res = pfDo(t, handler, http.MethodGet, base+"?limit=3", nil, "")
	pfDecode(t, res, &page)
	if page.Total != 3 || len(page.Items) != 3 || page.Items[2].Name != "c.json" {
		t.Fatalf("new observation: %+v", page)
	}
	res = pfDo(t, handler, http.MethodGet, base+"?cursor=pfv1.expired.1", nil, "")
	pfWant(t, res, http.StatusConflict, "project_directory_snapshot_expired")

	for _, q := range []string{"limit=0", "limit=101", "limit=abc", "cursor=a%2Fb.json"} {
		res = pfDo(t, handler, http.MethodGet, base+"?"+q, nil, "")
		pfWant(t, res, http.StatusBadRequest, "invalid_argument")
	}
	res = pfDo(t, handler, http.MethodGet, base+"?directoryId=pdir-nope", nil, "")
	pfWant(t, res, http.StatusNotFound, "project_file_directory_not_found")

	// A directory created through the contract can be listed by its own id.
	res = pfDo(t, handler, http.MethodPost, base, map[string]string{"Idempotency-Key": "k-list-dir"}, `{"kind":"directory","name":"sub"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create directory: %d %s", res.Code, res.Body.String())
	}
	var dirRow struct {
		DirectoryID *string `json:"directoryId"`
		EntryID     *string `json:"entryId"`
		Reused      bool    `json:"reused"`
	}
	pfDecode(t, res, &dirRow)
	if dirRow.DirectoryID == nil || dirRow.EntryID != nil {
		t.Fatalf("directory row must carry only directoryId: %+v", dirRow)
	}
	res = pfDo(t, handler, http.MethodGet, base+"?directoryId="+derefString(t, dirRow.DirectoryID), nil, "")
	if res.Code != http.StatusOK {
		t.Fatalf("list inside directory: %d %s", res.Code, res.Body.String())
	}
	pfDecode(t, res, &page)
	if len(page.Items) != 0 || page.Total != 0 {
		t.Fatalf("empty directory page: %+v", page)
	}
}

// TestProjectFileMetadataEndpointCarriesETagAndNoStore pins that the metadata read is what a writer uses to
// obtain its expectation: the ETag is the quoted revision, and nothing about this address may be cached.
func TestProjectFileMetadataEndpointCarriesETagAndNoStore(t *testing.T) {
	handler, packID, _ := projectFilesFixture(t)
	entry := pfCreate(t, handler, packID, "k-meta", "meta.json", "payload")
	revision := derefString(t, entry.Revision)

	res := pfDo(t, handler, http.MethodGet, "/api/packs/"+packID+"/project-files/"+derefString(t, entry.EntryID), nil, "")
	if res.Code != http.StatusOK {
		t.Fatalf("metadata: %d %s", res.Code, res.Body.String())
	}
	if got := res.Header().Get("ETag"); got != `"`+revision+`"` {
		t.Fatalf("ETag=%q want the quoted revision %q", got, revision)
	}
	if cc := res.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Fatalf("metadata Cache-Control=%q", cc)
	}
	var row map[string]any
	pfDecode(t, res, &row)
	for _, key := range []string{"kind", "entryId", "directoryId", "path", "name", "size", "mode", "revision", "indexed", "modifiedAt"} {
		if _, ok := row[key]; !ok {
			t.Errorf("metadata body is missing key %q (keys=%v)", key, len(row))
		}
	}

	res = pfDo(t, handler, http.MethodGet, "/api/packs/"+packID+"/project-files/pfile-neverminted", nil, "")
	pfWant(t, res, http.StatusNotFound, "project_file_entry_not_found")
}

// TestProjectFileContentEndpointServesBytesAndHonorsConditionals is the only endpoint in this contract that
// answers with bytes instead of the envelope, so its headers are the whole protocol.
func TestProjectFileContentEndpointServesBytesAndHonorsConditionals(t *testing.T) {
	handler, packID, _ := projectFilesFixture(t)
	entry := pfCreate(t, handler, packID, "k-content", "content.json", "hello bytes")
	revision := derefString(t, entry.Revision)
	path := "/api/packs/" + packID + "/project-files/" + derefString(t, entry.EntryID) + "/content"

	res := pfDo(t, handler, http.MethodGet, path, nil, "")
	if res.Code != http.StatusOK || res.Body.String() != "hello bytes" {
		t.Fatalf("content: %d %q", res.Code, res.Body.String())
	}
	if got := res.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("Content-Type=%q", got)
	}
	if got := res.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options=%q", got)
	}
	if got := res.Header().Get("ETag"); got != `"`+revision+`"` {
		t.Fatalf("content ETag=%q", got)
	}
	if got := res.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("content Cache-Control=%q", got)
	}

	res = pfDo(t, handler, http.MethodGet, path, map[string]string{"If-None-Match": `"` + revision + `"`}, "")
	if res.Code != http.StatusNotModified || res.Body.Len() != 0 {
		t.Fatalf("If-None-Match hit: %d body=%q", res.Code, res.Body.String())
	}
	res = pfDo(t, handler, http.MethodGet, path, map[string]string{"If-Match": `"` + strings.Repeat("b", 64) + `"`}, "")
	pfWant(t, res, http.StatusPreconditionFailed, "revision_conflict")
	res = pfDo(t, handler, http.MethodGet, path, map[string]string{"If-Match": "not-a-quoted-etag"}, "")
	pfWant(t, res, http.StatusBadRequest, "invalid_argument")

	res = pfDo(t, handler, http.MethodGet, "/api/packs/"+packID+"/project-files/pfile-neverminted/content", nil, "")
	pfWant(t, res, http.StatusNotFound, "project_file_entry_not_found")
}

// TestProjectFileCreateEndpointReplayAndConflict covers the POST branch that the contract calls the easiest
// pair to conflate: the same key with the same payload is a replay, the same key with another payload is 422.
func TestProjectFileCreateEndpointReplayAndConflict(t *testing.T) {
	handler, packID, _ := projectFilesFixture(t)
	base := "/api/packs/" + packID + "/project-files"
	body := func(name, content string) string {
		return `{"kind":"file","name":` + jsonName(name) + `,"contentBase64":"` + base64.StdEncoding.EncodeToString([]byte(content)) + `"}`
	}

	res := pfDo(t, handler, http.MethodPost, base, map[string]string{"Idempotency-Key": "k-new"}, body("new.json", "one"))
	if res.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", res.Code, res.Body.String())
	}
	var first struct {
		service.ProjectFileEntry
		Reused bool `json:"reused"`
	}
	pfDecode(t, res, &first)
	etag := derefString(t, first.Revision)

	res = pfDo(t, handler, http.MethodPost, base, map[string]string{"Idempotency-Key": "k-new"}, body("new.json", "one"))
	var replay struct {
		service.ProjectFileEntry
		Reused bool `json:"reused"`
	}
	if res.Code != http.StatusCreated {
		t.Fatalf("replay status: %d %s", res.Code, res.Body.String())
	}
	pfDecode(t, res, &replay)
	if !replay.Reused || replay.EntryID == nil || derefString(t, replay.EntryID) != derefString(t, first.EntryID) {
		t.Fatalf("replay must return the original entry with reused=true: %+v", replay)
	}

	res = pfDo(t, handler, http.MethodPost, base, map[string]string{"Idempotency-Key": "k-new"}, body("new.json", "two"))
	pfWant(t, res, http.StatusUnprocessableEntity, "idempotency_conflict")
	details := pfErrorDetails(t, res)
	if got, _ := details["idempotencyKey"].(string); got != "k-new" {
		t.Fatalf("idempotency_conflict details must name the key: %v", details)
	}

	res = pfDo(t, handler, http.MethodPost, base, nil, body("nokey.json", "one"))
	pfWant(t, res, http.StatusBadRequest, "invalid_argument")
	res = pfDo(t, handler, http.MethodPost, base, map[string]string{"Idempotency-Key": "k-shape"}, `{"kind":"file","name":"nested/deep.json","contentBase64":"AAA="}`)
	pfWant(t, res, http.StatusBadRequest, "invalid_argument")
	res = pfDo(t, handler, http.MethodPost, base, map[string]string{"Idempotency-Key": "k-kind"}, `{"kind":"symlink","name":"x"}`)
	pfWant(t, res, http.StatusBadRequest, "invalid_argument")
	res = pfDo(t, handler, http.MethodPost, base, map[string]string{"Idempotency-Key": "k-unknown-field"}, `{"kind":"file","name":"x","contentBase64":"AAA=","extra":1}`)
	pfWant(t, res, http.StatusBadRequest, "invalid_argument")

	// The write policy is a service fact, but 403 with a root-relative path in details is a transport promise.
	res = pfDo(t, handler, http.MethodPost, base, map[string]string{"Idempotency-Key": "k-policy"}, body("mods", "one"))
	if res.Code == http.StatusForbidden {
		details := pfErrorDetails(t, res)
		if p, _ := details["path"].(string); p != "mods" || strings.Contains(p, `\`) || strings.Contains(p, ":") {
			t.Fatalf("403 details.path must be the root-relative name, never an absolute path: %v", details)
		}
	}
	_ = etag
}

// TestProjectFileSaveEndpointReplacesBytesAndMovesTheRevision checks that PUT answers with the *new* revision
// in both the body and the ETag — a caller that keeps the old one would 412 on its own next write.
func TestProjectFileSaveEndpointReplacesBytesAndMovesTheRevision(t *testing.T) {
	handler, packID, _ := projectFilesFixture(t)
	entry := pfCreate(t, handler, packID, "k-save", "save.json", "v1")
	id := derefString(t, entry.EntryID)
	old := derefString(t, entry.Revision)
	path := "/api/packs/" + packID + "/project-files/" + id
	put := func(key, ifMatch, content string) *httptest.ResponseRecorder {
		return pfDo(t, handler, http.MethodPut, path, map[string]string{"Idempotency-Key": key, "If-Match": ifMatch},
			`{"contentBase64":"`+base64.StdEncoding.EncodeToString([]byte(content))+`"}`)
	}

	res := put("k-save-2", `"`+old+`"`, "v2")
	if res.Code != http.StatusOK {
		t.Fatalf("save: %d %s", res.Code, res.Body.String())
	}
	var saved struct {
		service.ProjectFileEntry
		Reused bool `json:"reused"`
	}
	pfDecode(t, res, &saved)
	next := derefString(t, saved.Revision)
	if next == old || saved.Reused || derefString(t, saved.EntryID) != id {
		t.Fatalf("save must move the revision and keep the identity: %+v", saved)
	}
	if got := res.Header().Get("ETag"); got != `"`+next+`"` {
		t.Fatalf("save ETag=%q want the new revision", got)
	}

	res = put("k-save-2", `"`+old+`"`, "v2")
	pfDecode(t, res, &saved)
	if res.Code != http.StatusOK || !saved.Reused || derefString(t, saved.Revision) != next {
		t.Fatalf("replayed save must return the recorded result with reused=true: %d %+v", res.Code, saved)
	}

	res = put("k-save-3", `"`+old+`"`, "v3-conditional")
	pfWant(t, res, http.StatusPreconditionFailed, "revision_conflict")
	if d := pfErrorDetails(t, res); d["expected"] != old {
		t.Fatalf("412 details must carry the expected fingerprint: %v", d)
	}
	res = pfDo(t, handler, http.MethodPut, path, map[string]string{"Idempotency-Key": "k-save-4"}, `{"contentBase64":"AAA="}`)
	pfWant(t, res, http.StatusBadRequest, "invalid_argument")
	res = pfDo(t, handler, http.MethodPut, path, map[string]string{"If-Match": `"` + next + `"`}, `{"contentBase64":"AAA="}`)
	pfWant(t, res, http.StatusBadRequest, "invalid_argument")
	res = pfDo(t, handler, http.MethodPut, "/api/packs/"+packID+"/project-files/pfile-neverminted",
		map[string]string{"Idempotency-Key": "k-save-5", "If-Match": `"` + next + `"`}, `{"contentBase64":"AAA="}`)
	pfWant(t, res, http.StatusNotFound, "project_file_entry_not_found")
}

// TestProjectFileMoveEndpointCarriesIdentity pins the point of addressing by id at all: the path changes, the
// id does not, and a move that would change nothing is refused instead of reported as a success.
func TestProjectFileMoveEndpointCarriesIdentity(t *testing.T) {
	handler, packID, _ := projectFilesFixture(t)
	moved := pfCreate(t, handler, packID, "k-move-src", "move-src.json", "moving")
	occupied := pfCreate(t, handler, packID, "k-move-dst", "taken.json", "occupied")
	id := derefString(t, moved.EntryID)
	revision := derefString(t, moved.Revision)
	path := "/api/packs/" + packID + "/project-files/" + id + "/move"
	move := func(key, ifMatch, name string) *httptest.ResponseRecorder {
		return pfDo(t, handler, http.MethodPost, path, map[string]string{"Idempotency-Key": key, "If-Match": ifMatch},
			`{"parentDirectoryId":null,"name":`+jsonName(name)+`}`)
	}

	res := move("k-move-1", `"`+revision+`"`, "moved.json")
	if res.Code != http.StatusOK {
		t.Fatalf("move: %d %s", res.Code, res.Body.String())
	}
	var after struct {
		service.ProjectFileEntry
		Reused bool `json:"reused"`
	}
	pfDecode(t, res, &after)
	if after.Path != "moved.json" || derefString(t, after.EntryID) != id {
		t.Fatalf("move must change the path and carry the identity: %+v", after)
	}

	res = move("k-move-1", `"`+revision+`"`, "moved.json")
	pfDecode(t, res, &after)
	if res.Code != http.StatusOK || !after.Reused || after.Path != "moved.json" {
		t.Fatalf("replayed move of a finished intent: %d %+v", res.Code, after)
	}

	res = move("k-move-2", `"`+revision+`"`, "moved.json")
	pfWant(t, res, http.StatusBadRequest, "invalid_argument")
	res = move("k-move-3", `"`+revision+`"`, "taken.json")
	pfWant(t, res, http.StatusConflict, "project_file_conflict")
	if d := pfErrorDetails(t, res); d["reason"] != "target_exists" {
		t.Fatalf("occupied target must say so: %v", d)
	}
	res = move("k-move-4", `"`+revision+`"`, "moved.json")
	pfWant(t, res, http.StatusBadRequest, "invalid_argument")
	res = pfDo(t, handler, http.MethodPost, path, map[string]string{"Idempotency-Key": "k-move-5"}, `{"parentDirectoryId":null,"name":"x.json"}`)
	pfWant(t, res, http.StatusBadRequest, "invalid_argument")
	// The entry the move left behind is still addressable — the other file was never touched.
	res = pfDo(t, handler, http.MethodGet, "/api/packs/"+packID+"/project-files/"+derefString(t, occupied.EntryID), nil, "")
	if res.Code != http.StatusOK {
		t.Fatalf("unrelated entry: %d %s", res.Code, res.Body.String())
	}
}

// TestProjectFileDeleteEndpointIsNoContentThenGone pins both halves of the 410 decision: an empty 204 that a
// replay cannot tell apart from the first call, and a later read that answers 410 rather than 404.
func TestProjectFileDeleteEndpointIsNoContentThenGone(t *testing.T) {
	handler, packID, _ := projectFilesFixture(t)
	entry := pfCreate(t, handler, packID, "k-del", "gone.json", "deleting")
	id := derefString(t, entry.EntryID)
	revision := derefString(t, entry.Revision)
	path := "/api/packs/" + packID + "/project-files/" + id

	res := pfDo(t, handler, http.MethodDelete, path, map[string]string{"Idempotency-Key": "k-del-1", "If-Match": `"` + revision + `"`}, "")
	if res.Code != http.StatusNoContent || res.Body.Len() != 0 {
		t.Fatalf("delete must be an empty 204: %d body=%q", res.Code, res.Body.String())
	}
	res = pfDo(t, handler, http.MethodDelete, path, map[string]string{"Idempotency-Key": "k-del-1", "If-Match": `"` + revision + `"`}, "")
	if res.Code != http.StatusNoContent || res.Body.Len() != 0 {
		t.Fatalf("a replayed delete answers the same empty 204 (reused has nowhere to ride): %d body=%q", res.Code, res.Body.String())
	}

	res = pfDo(t, handler, http.MethodGet, path, nil, "")
	pfWant(t, res, http.StatusGone, "project_file_gone")
	if d := pfErrorDetails(t, res); d["path"] != "gone.json" {
		t.Fatalf("410 must name the path it retired: %v", d)
	}
	res = pfDo(t, handler, http.MethodGet, path+"/content", nil, "")
	pfWant(t, res, http.StatusGone, "project_file_gone")
}

// TestProjectFileChangesEndpointPollsTheSequence is the contract's only progress mechanism: integer cursors,
// a pending backlog count, and 400s for cursors that are not integers.
func TestProjectFileChangesEndpointPollsTheSequence(t *testing.T) {
	handler, packID, _ := projectFilesFixture(t)
	pfCreate(t, handler, packID, "k-changes-a", "one.json", "a")
	pfCreate(t, handler, packID, "k-changes-b", "two.json", "b")
	base := "/api/packs/" + packID + "/project-files/changes"

	res := pfDo(t, handler, http.MethodGet, base, nil, "")
	if res.Code != http.StatusOK {
		t.Fatalf("changes: %d %s", res.Code, res.Body.String())
	}
	if cc := res.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Fatalf("changes Cache-Control=%q", cc)
	}
	var page service.ProjectFileChangePage
	pfDecode(t, res, &page)
	if len(page.Items) < 2 || page.Total < 2 || page.NextCursor != nil {
		t.Fatalf("changes page: items=%d total=%d cursor=%v", len(page.Items), page.Total, page.NextCursor)
	}
	for _, row := range page.Items {
		if row.Sequence <= 0 || row.Path == "" || row.OperationID == "" || row.Status != "pending" || row.CreatedAt == "" {
			t.Fatalf("change row shape: %+v", row)
		}
	}

	res = pfDo(t, handler, http.MethodGet, base+"?limit=1", nil, "")
	pfDecode(t, res, &page)
	if len(page.Items) != 1 || page.NextCursor == nil || page.Total != len(page.Items)+1 || page.Total < 2 {
		t.Fatalf("bounded first page must hand back a cursor and the whole backlog: items=%d cursor=%v total=%d", len(page.Items), page.NextCursor, page.Total)
	}
	res = pfDo(t, handler, http.MethodGet, base+"?cursor="+derefString(t, page.NextCursor), nil, "")
	pfDecode(t, res, &page)
	if len(page.Items) == 0 {
		t.Fatal("cursor did not continue the sequence")
	}
	for _, q := range []string{"cursor=abc", "cursor=-1", "limit=0", "limit=101"} {
		res = pfDo(t, handler, http.MethodGet, base+"?"+q, nil, "")
		pfWant(t, res, http.StatusBadRequest, "invalid_argument")
	}
}

// TestProjectFileRoutesCoverTheEightEndpoints is the registration check the contract's 前置第 6 条 asks for:
// eight routes reached by newRouter's chain, and no project-files handler anywhere else.
func TestProjectFileRoutesCoverTheEightEndpoints(t *testing.T) {
	handler, packID, _ := projectFilesFixture(t)
	entry := pfCreate(t, handler, packID, "k-routes", "routes.json", "x")
	id := derefString(t, entry.EntryID)
	writes := []struct {
		method, path string
	}{
		{http.MethodGet, "/api/packs/" + packID + "/project-files"},
		{http.MethodGet, "/api/packs/" + packID + "/project-files/changes"},
		{http.MethodGet, "/api/packs/" + packID + "/project-files/" + id},
		{http.MethodGet, "/api/packs/" + packID + "/project-files/" + id + "/content"},
		{http.MethodPost, "/api/packs/" + packID + "/project-files"},
		{http.MethodPut, "/api/packs/" + packID + "/project-files/" + id},
		{http.MethodPost, "/api/packs/" + packID + "/project-files/" + id + "/move"},
		{http.MethodDelete, "/api/packs/" + packID + "/project-files/" + id},
	}
	// The fallback envelope is what an unmounted address answers (httpapi.go's fallbackEnvelopeMiddleware
	// writes 404 not_found for a path no pattern matched and 405 method_not_allowed for a path a *different*
	// method matches), so those two codes are the negatives this check looks for. An earlier version looked
	// for a "route_not_found" code that exists nowhere in the tree, which made both branches dead: the same
	// eight requests passed against an unregistered router because the first line's condition could not
	// fire. Measured in h07g7d-routes-unregistered-probe.txt, where nine of these ten tests fail while the
	// header parser — the only case that touches no route — stays green.
	for _, w := range writes {
		res := pfDo(t, handler, w.method, w.path, map[string]string{"Idempotency-Key": "k-routes-w", "If-Match": `"` + strings.Repeat("0", 64) + `"`}, "")
		if code := pfErrorCode(t, res); res.Code == http.StatusNotFound && code == "not_found" {
			t.Fatalf("%s %s answered the fallback envelope, so it is not registered", w.method, w.path)
		}
		if res.Code == http.StatusMethodNotAllowed {
			t.Fatalf("%s %s answered 405, so this method has no pattern under this path", w.method, w.path)
		}
	}
	// One address the contract does not define must still answer the fallback, or the check above would also
	// pass on a router that mounted the whole area under a prefix that swallows everything.
	res := pfDo(t, handler, http.MethodGet, "/api/packs/"+packID+"/project-files/"+derefString(t, entry.EntryID)+"/unknown", nil, "")
	if res.Code != http.StatusNotFound || pfErrorCode(t, res) != "not_found" {
		t.Fatalf("undefined sub-path must reach the fallback: %d %s", res.Code, pfErrorCode(t, res))
	}
}
