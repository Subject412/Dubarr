// Package webui serves the embedded SPA document root.
package webui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// New returns an HTTP handler that serves the SPA embedded at root
// (backend/web).
//
// Routing rules:
//   - /api and /api/* always 404; the SPA never answers API paths.
//   - /, /index.html and extensionless deep links (e.g. /vault,
//     /library/radarr/12) serve index.html with Cache-Control: no-cache and a
//     strong ETag derived from the index bytes, so a rebuilt index revalidates
//     and stale tabs can recover.
//   - Existing regular files are served from root; files under /assets/ carry
//     immutable cache headers because their names are content-hashed.
//   - Missing paths that look like assets (under /assets/ or carrying a file
//     extension) return 404 instead of the index document. This keeps a stale
//     tab from executing index.html as JavaScript. SPA routes must therefore
//     stay extensionless; a dotted deep link would need this rule revisited.
func New(root fs.FS) (http.Handler, error) {
	index, err := fs.ReadFile(root, "index.html")
	if err != nil {
		return nil, fmt.Errorf("embedded index.html: %w", err)
	}
	sum := sha256.Sum256(index)
	etag := `"` + hex.EncodeToString(sum[:]) + `"`

	files := http.FileServerFS(root)

	serveIndex := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", etag)
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "api" || strings.HasPrefix(name, "api/") {
			http.NotFound(w, r)
			return
		}
		if name == "" || name == "." || name == "index.html" {
			serveIndex(w, r)
			return
		}
		if info, statErr := fs.Stat(root, name); statErr == nil && info.Mode().IsRegular() {
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		if name == "assets" || strings.HasPrefix(name, "assets/") || path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		serveIndex(w, r)
	}), nil
}
