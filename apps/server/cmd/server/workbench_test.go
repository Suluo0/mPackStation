package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackagedWorkbench(t *testing.T) {
	output := t.TempDir()
	web := filepath.Join(output, "web")
	if err := os.MkdirAll(filepath.Join(web, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{
		"index.html":     "<main>workbench</main>",
		"assets/site.js": "/* browser bundle */",
	} {
		if err := os.WriteFile(filepath.Join(web, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(output, "outside.txt"), []byte("private"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := openPackagedWeb(filepath.Join(output, "mpackstation.exe"))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	api := http.NewServeMux()
	api.HandleFunc("GET /api/readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("ready"))
	})
	handler := workbenchHandler(api, root.FS())
	for _, test := range []struct {
		method, route string
		code          int
		body          string
	}{
		{"GET", "/?tool=run", 200, "workbench"},
		{"HEAD", "/", 200, ""},
		{"GET", "/resume", 200, "workbench"},
		{"GET", "/assets/site.js", 200, "browser bundle"},
		{"GET", "/assets/missing.js", 404, "404"},
		{"GET", "/api/readyz", 200, "ready"},
		{"GET", "/api/missing", 404, "404"},
		{"GET", "/api", 404, "404"},
		{"POST", "/", 404, "404"},
		{"GET", "/outside.txt", 404, "404"},
		{"GET", "/%2e%2e/outside.txt", 404, "404"},
	} {
		t.Run(test.method+" "+test.route, func(t *testing.T) {
			request := httptest.NewRequest(test.method, test.route, nil)
			request.Header.Set("Accept", "text/html")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.code || !strings.Contains(response.Body.String(), test.body) {
				t.Fatalf("got %d %q", response.Code, response.Body)
			}
		})
	}
}
