package webdist

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

// dist is the copied web/build tree, packed into the binary at compile time.
// all: keeps _app. A plain embed pattern would skip that directory because the name starts with _.
//
//go:embed all:dist
var files embed.FS

func Handler() (http.Handler, error) {
	// sub is files with the dist/ prefix removed. dist/index.html is then named index.html.
	sub, err := fs.Sub(files, "dist")

	if err != nil {
		return nil, err
	}

	pages := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		// "/" is the page. curl showed that file as index.html, 4220 bytes, Cache-Control no-cache.
		name := r.URL.Path

		if name == "/" {
			name = "/index.html"
		}

		// /_app/immutable/assets/0.BP4NVcOE.css can be cached for a year.
		// /index.html must not be, so the next build can replace the page.
		if strings.HasPrefix(name, "/_app/immutable/") {
			w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		} else if strings.HasSuffix(name, ".html") {
			w.Header().Set("Cache-Control", "no-cache")
		}

		pages.ServeHTTP(w, r)
	}), nil
}
