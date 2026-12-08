package main

import (
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func openPackagedWeb(executable string) (*os.Root, error) {
	root, err := os.OpenRoot(filepath.Join(filepath.Dir(executable), "web"))
	if err != nil {
		return nil, err
	}
	info, err := root.Stat("index.html")
	if err != nil || !info.Mode().IsRegular() {
		root.Close()
		return nil, fs.ErrNotExist
	}
	return root, nil
}

func withWorkbench(api http.Handler) (http.Handler, func()) {
	executable, err := os.Executable()
	if err != nil {
		return api, func() {}
	}
	root, err := openPackagedWeb(executable)
	if err != nil {
		return api, func() {}
	}
	return workbenchHandler(api, root.FS()), func() { _ = root.Close() }
}

func workbenchHandler(api http.Handler, web fs.FS) http.Handler {
	files := http.FileServerFS(web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			api.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			api.ServeHTTP(w, r)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			w.Header().Set("Cache-Control", "no-cache")
			files.ServeHTTP(w, r)
			return
		}
		if fs.ValidPath(name) {
			if file, err := fs.Stat(web, name); err == nil && file.Mode().IsRegular() {
				files.ServeHTTP(w, r)
				return
			}
		}
		if fs.ValidPath(strings.TrimSuffix(name, "/")) && path.Ext(name) == "" &&
			!strings.HasPrefix(r.URL.Path, "/assets/") && strings.Contains(r.Header.Get("Accept"), "text/html") {
			page := r.Clone(r.Context())
			page.URL.Path = "/"
			page.URL.RawPath = ""
			w.Header().Set("Cache-Control", "no-cache")
			files.ServeHTTP(w, page)
			return
		}
		http.NotFound(w, r)
	})
}
