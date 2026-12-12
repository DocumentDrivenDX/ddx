package docbrowser

import (
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
)

var contentTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript",
	".css":   "text/css",
	".wasm":  "application/wasm",
	".json":  "application/json",
	".woff2": "font/woff2",
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	name := strings.TrimPrefix(r.URL.Path, "/")
	root := name == ""
	if root {
		name = "index.html"
	}
	if strings.HasSuffix(name, ".gz") {
		http.NotFound(w, r)
		return
	}

	content, err := readAsset(s.app, name)
	if err != nil {
		content, err = readAsset(s.app, name+".gz")
		if err == nil {
			w.Header().Set("Content-Encoding", "gzip")
		}
	}
	if err != nil {
		if root {
			http.Error(w, "browser app not built", http.StatusServiceUnavailable)
		} else {
			http.NotFound(w, r)
		}
		return
	}

	contentType := contentTypes[path.Ext(name)]
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	if r.Method == http.MethodGet {
		_, _ = w.Write(content)
	}
}

func readAsset(app fs.FS, name string) ([]byte, error) {
	if app == nil {
		return nil, fs.ErrNotExist
	}
	return fs.ReadFile(app, name)
}
