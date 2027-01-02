// Package webui embeds the compiled React Web UI assets for zenith-tui.
package webui

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var distFS embed.FS

// Handler returns an http.Handler serving static assets from the embedded dist
// directory with an SPA fallback to index.html for non-API routes.
func Handler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic("webui: failed to open embedded dist filesystem: " + err.Error())
	}
	fileServer := http.FileServer(http.FS(sub))
	indexHTML, _ := fs.ReadFile(sub, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/event" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "not found"})
			return
		}

		cleaned := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if cleaned == "" || cleaned == "." {
			serveIndex(w, indexHTML)
			return
		}

		info, statErr := fs.Stat(sub, cleaned)
		if statErr == nil && !info.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}
		if statErr == nil && info.IsDir() {
			if idxInfo, idxErr := fs.Stat(sub, path.Join(cleaned, "index.html")); idxErr == nil && !idxInfo.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		serveIndex(w, indexHTML)
	})
}

func serveIndex(w http.ResponseWriter, indexHTML []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(indexHTML)
}
