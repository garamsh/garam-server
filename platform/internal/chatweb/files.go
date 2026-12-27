package chatweb

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// files serves the chat's build: a file by its path, and the index of a
// directory that has one. No directory is listed.
func (s *server) files() http.Handler {
	served := http.FileServerFS(s.cfg.Files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "."
		}
		info, err := fs.Stat(s.cfg.Files, name)
		if err == nil && info.IsDir() {
			_, err = fs.Stat(s.cfg.Files, path.Join(name, "index.html"))
		}
		if err != nil {
			http.NotFound(w, r)
			return
		}
		// A release replaces the files under the same names.
		w.Header().Set("Cache-Control", "no-cache")
		served.ServeHTTP(w, r)
	})
}
