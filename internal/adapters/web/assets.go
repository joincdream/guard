package web

import (
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
)

//go:embed dist
var embeddedDistFS embed.FS

func newStaticHandler() http.Handler {
	sub, err := fs.Sub(embeddedDistFS, "dist")
	if err != nil {
		return http.NotFoundHandler()
	}
	fileServer := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
			http.NotFound(w, r)
			return
		}

		cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if cleanPath == "" {
			serveEmbeddedIndex(w, sub)
			return
		}
		if info, statErr := fs.Stat(sub, cleanPath); statErr == nil && !info.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}
		serveEmbeddedIndex(w, sub)
	})
}

func serveEmbeddedIndex(w http.ResponseWriter, dist fs.FS) {
	data, err := fs.ReadFile(dist, "index.html")
	if err != nil {
		http.NotFound(w, &http.Request{})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if _, writeErr := w.Write(data); writeErr != nil {
		slog.Default().Warn("failed to write embedded index.html", "error", writeErr)
	}
}
