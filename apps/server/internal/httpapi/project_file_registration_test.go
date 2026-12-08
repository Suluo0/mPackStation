package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/service"
)

func TestProjectRegistrationRoutesManagePreviouslyImportedFiles(t *testing.T) {
	handler, packID, root := projectFilesFixture(t)
	os.Mkdir(filepath.Join(root, "config"), 0755)
	filePath := filepath.Join(root, "config", "door.json")
	os.WriteFile(filePath, []byte(`{"item":"minecraft:bamboo_door"}`), 0600)
	before, _ := os.Stat(filePath)
	base := "/api/packs/" + packID + "/project-files"
	res := pfDo(t, handler, http.MethodPost, base+"/register", map[string]string{"Idempotency-Key": "register-dir"}, `{"names":["config"]}`)
	if res.Code != 200 {
		t.Fatal(res.Code, res.Body.String())
	}
	var dirs service.ProjectFileRegistrationResult
	pfDecode(t, res, &dirs)
	if len(dirs.Items) != 1 || dirs.Items[0].DirectoryID == nil {
		t.Fatal(dirs)
	}
	payload, _ := json.Marshal(map[string]any{"directoryId": *dirs.Items[0].DirectoryID, "names": []string{"door.json"}})
	res = pfDo(t, handler, http.MethodPost, base+"/register", map[string]string{"Idempotency-Key": "register-file"}, string(payload))
	if res.Code != 200 {
		t.Fatal(res.Code, res.Body.String())
	}
	var result service.ProjectFileRegistrationResult
	pfDecode(t, res, &result)
	if result.Reused || len(result.Items) != 1 || result.Items[0].EntryID == nil || result.Items[0].Revision == nil {
		t.Fatal(result)
	}
	item := result.Items[0]
	after, _ := os.Stat(filePath)
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("registration changed file mtime")
	}
	url := base + "/" + *item.EntryID
	res = pfDo(t, handler, http.MethodGet, url+"/content", nil, "")
	if res.Code != 200 || !strings.Contains(res.Body.String(), "bamboo_door") {
		t.Fatal(res.Code, res.Body.String())
	}
	res = pfDo(t, handler, http.MethodPut, url, map[string]string{"Idempotency-Key": "edit-existing", "If-Match": `"` + *item.Revision + `"`}, `{"contentBase64":"e30="}`)
	if res.Code != 200 {
		t.Fatal(res.Code, res.Body.String())
	}
	var edited service.ProjectFileEntry
	pfDecode(t, res, &edited)
	if *edited.EntryID != *item.EntryID || *edited.Revision == *item.Revision {
		t.Fatal(edited)
	}
	res = pfDo(t, handler, http.MethodPost, base+"/register", map[string]string{"Idempotency-Key": "register-file"}, string(payload))
	pfDecode(t, res, &result)
	if res.Code != 200 || !result.Reused || *result.Items[0].Revision != *item.Revision {
		t.Fatal(res.Code, result)
	}
	res = pfDo(t, handler, http.MethodPost, base+"/register", map[string]string{"Idempotency-Key": "register-file"}, `{"names":["config"]}`)
	pfWant(t, res, 422, "idempotency_conflict")
}

func TestProjectRegistrationRejectsInvalidMissingProtectedAndOversizedBatches(t *testing.T) {
	handler, packID, root := projectFilesFixture(t)
	base := "/api/packs/" + packID + "/project-files/register"
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("keep"), 0600)
	os.WriteFile(filepath.Join(root, "mods"), []byte("protected"), 0600)
	cases := []struct {
		body   string
		status int
		code   string
	}{
		{`{"names":[]}`, 400, "invalid_argument"},
		{`{"names":["a.txt","A.txt"]}`, 400, "invalid_argument"},
		{`{"names":["../outside"]}`, 400, "invalid_argument"},
		{`{"names":["a.txt","missing"]}`, 404, "project_file_entry_not_found"},
		{`{"names":["mods"]}`, 403, "project_file_read_only"},
	}
	for _, c := range cases {
		res := pfDo(t, handler, http.MethodPost, base, map[string]string{"Idempotency-Key": "bad-batch"}, c.body)
		pfWant(t, res, c.status, c.code)
	}
	file, err := os.Create(filepath.Join(root, "large.bin"))
	if err != nil {
		t.Fatal(err)
	}
	err = file.Truncate(16<<20 + 1)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	res := pfDo(t, handler, http.MethodPost, base, map[string]string{"Idempotency-Key": "large"}, `{"names":["large.bin"]}`)
	pfWant(t, res, 413, "payload_too_large")
	res = pfDo(t, handler, http.MethodGet, strings.TrimSuffix(base, "/register"), nil, "")
	var page service.ProjectFilePage
	pfDecode(t, res, &page)
	for _, item := range page.Items {
		if item.EntryID != nil {
			t.Fatal("failed batch admitted entry", item)
		}
	}
}
