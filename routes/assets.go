package routes

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
)

func DashboardAssets(directory string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		requestPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		prefix, _, _ := strings.Cut(requestPath, "/")
		if prefix == "api" || prefix == "v1" || prefix == "v1beta" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Not found"})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		root, err := os.OpenRoot(directory)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer root.Close()
		files := root.FS()
		if info, err := fs.Stat(files, requestPath); err == nil && info.Mode().IsRegular() {
			http.ServeFileFS(w, r, files, requestPath)
			return
		}
		if path.Ext(requestPath) != "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, files, "index.html")
	}
}
