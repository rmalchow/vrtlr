package web

import (
	"bytes"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// staticLocation is one entry of spring.resources.static-locations.
type staticLocation struct {
	dir string // file: directory, or "" for the embedded classpath:/public/
	fs  fs.FS  // embedded
}

// newStatic turns "file:/app/public/,classpath:/public/" into locations.
// classpath:/public/ is the embedded public directory; other classpath:
// locations (META-INF/resources, resources, static) were empty in the jar.
func newStatic(locations []string, embedded fs.FS) []staticLocation {
	var out []staticLocation
	for _, l := range locations {
		switch {
		case strings.HasPrefix(l, "file:"):
			d := strings.TrimPrefix(l, "file:")
			if strings.HasPrefix(d, "//") {
				d = d[2:]
			}
			out = append(out, staticLocation{dir: d})
		case strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(l, "classpath:"), "/"), "/") == "public":
			out = append(out, staticLocation{fs: embedded})
		}
	}
	return out
}

var contentTypes = map[string]string{
	".css": "text/css", ".js": "application/javascript", ".svg": "image/svg+xml", ".png": "image/png",
	".ico": "image/x-icon", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".html": "text/html", ".htm": "text/html", ".txt": "text/plain", ".json": "application/json",
	".xml": "application/xml", ".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf",
	".webp": "image/webp", ".map": "application/json", ".webmanifest": "application/manifest+json",
}

// serveStatic serves p (a cleaned, slash-separated path without leading
// slash) from the first location that has it. It reports false when no
// location has the file.
func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request, p string) bool {
	p = path.Clean("/" + p)[1:]
	if p == "" || strings.HasPrefix(p, "..") {
		return false
	}
	for _, loc := range s.static {
		var data []byte
		var mod time.Time
		if loc.dir != "" {
			fp := filepath.Join(loc.dir, filepath.FromSlash(p))
			st, err := os.Stat(fp)
			if err != nil || st.IsDir() {
				continue
			}
			b, err := os.ReadFile(fp)
			if err != nil {
				continue
			}
			data, mod = b, st.ModTime()
		} else {
			b, err := fs.ReadFile(loc.fs, p)
			if err != nil {
				continue
			}
			data = b
		}
		ct := contentTypes[strings.ToLower(path.Ext(p))]
		if ct == "" {
			ct = http.DetectContentType(data)
		}
		w.Header().Set("Content-Type", ct+";charset=UTF-8") // spring.http.encoding.force: charset on every response
		http.ServeContent(w, r, path.Base(p), mod, bytes.NewReader(data))
		return true
	}
	return false
}
