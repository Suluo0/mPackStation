package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// TestProjectFilesClientWireFixture exercises the production routes and can export
// their actual responses for the frontend contract test. It never opens shared data.
func TestProjectFilesClientWireFixture(t *testing.T) {
	handler, packID, root := projectFilesFixture(t)
	base := "/api/packs/" + packID + "/project-files"
	type response struct {
		Name       string            `json:"name"`
		Status     int               `json:"status"`
		Headers    map[string]string `json:"headers"`
		Body       json.RawMessage   `json:"body,omitempty"`
		BodyBase64 *string           `json:"bodyBase64,omitempty"`
	}
	var responses []response
	record := func(name, method, url string, headers map[string]string, body string, status int) response {
		t.Helper()
		res := pfDo(t, handler, method, url, headers, body)
		if res.Code != status {
			t.Fatalf("%s: want %d, got %d %s", name, status, res.Code, res.Body.String())
		}
		out := response{Name: name, Status: status, Headers: map[string]string{}}
		for _, key := range []string{"ETag", "Content-Type", "Cache-Control", "X-Content-Type-Options"} {
			if value := res.Header().Get(key); value != "" {
				out.Headers[key] = value
			}
		}
		if res.Body.Len() > 0 {
			if res.Header().Get("Content-Type") == "application/octet-stream" {
				encoded := base64.StdEncoding.EncodeToString(res.Body.Bytes())
				out.BodyBase64 = &encoded
			} else {
				if !json.Valid(res.Body.Bytes()) {
					t.Fatalf("%s: invalid JSON", name)
				}
				out.Body = append(json.RawMessage(nil), res.Body.Bytes()...)
			}
		}
		responses = append(responses, out)
		return out
	}
	if err := os.WriteFile(filepath.Join(root, "existing.txt"), []byte("not registered"), 0600); err != nil {
		t.Fatal(err)
	}
	record("unregistered-list", http.MethodGet, base, nil, "", 200)
	directory := record("create-directory", http.MethodPost, base, map[string]string{"Idempotency-Key": "fixture-dir"},
		`{"kind":"directory","name":"config"}`, 201)
	var dir struct {
		DirectoryID string `json:"directoryId"`
	}
	if err := json.Unmarshal(directory.Body, &dir); err != nil || dir.DirectoryID == "" {
		t.Fatal("directory identity missing", err)
	}
	content := []byte("竹门\n\x00\xff")
	createBody, _ := json.Marshal(map[string]string{"kind": "file", "name": "door.json", "parentDirectoryId": dir.DirectoryID, "contentBase64": base64.StdEncoding.EncodeToString(content)})
	created := record("create-file", http.MethodPost, base, map[string]string{"Idempotency-Key": "fixture-file"}, string(createBody), 201)
	record("replay-create", http.MethodPost, base, map[string]string{"Idempotency-Key": "fixture-file"}, string(createBody), 201)
	var file struct {
		EntryID  string `json:"entryId"`
		Revision string `json:"revision"`
	}
	if err := json.Unmarshal(created.Body, &file); err != nil || file.EntryID == "" {
		t.Fatal("file identity missing", err)
	}
	url := base + "/" + file.EntryID
	record("metadata", http.MethodGet, url, nil, "", 200)
	record("content", http.MethodGet, url+"/content", nil, "", 200)
	record("not-modified", http.MethodGet, url+"/content", map[string]string{"If-None-Match": `"` + file.Revision + `"`}, "", 304)
	record("child-list", http.MethodGet, base+"?directoryId="+dir.DirectoryID, nil, "", 200)
	record("missing-expectation", http.MethodPut, url, map[string]string{"Idempotency-Key": "fixture-save"}, `{"contentBase64":"eA=="}`, 400)
	saved := record("save", http.MethodPut, url, map[string]string{"Idempotency-Key": "fixture-save", "If-Match": `"` + file.Revision + `"`}, `{"contentBase64":"bmV3"}`, 200)
	if err := json.Unmarshal(saved.Body, &file); err != nil {
		t.Fatal(err)
	}
	record("move", http.MethodPost, url+"/move", map[string]string{"Idempotency-Key": "fixture-move", "If-Match": `"` + file.Revision + `"`}, `{"name":"renamed.json","parentDirectoryId":null}`, 200)
	record("changes", http.MethodGet, base+"/changes?limit=1", nil, "", 200)
	record("delete", http.MethodDelete, url, map[string]string{"Idempotency-Key": "fixture-delete", "If-Match": `"` + file.Revision + `"`}, "", 204)
	record("gone", http.MethodGet, url, nil, "", 410)
	record("register-existing", http.MethodPost, base+"/register", map[string]string{"Idempotency-Key": "fixture-register"}, `{"names":["existing.txt"]}`, 200)
	record("register-replay", http.MethodPost, base+"/register", map[string]string{"Idempotency-Key": "fixture-register"}, `{"names":["existing.txt"]}`, 200)
	if output := os.Getenv("MPACK_PROJECT_FILES_FIXTURE"); output != "" {
		bytes, err := json.MarshalIndent(responses, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(output, append(bytes, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
