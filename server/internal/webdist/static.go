package webdist

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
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

	return New(sub)
}

// New takes the web build and returns a handler for its pages and files.
// "/" needs index.html and "/library/1" needs 200.html, so both must exist before it starts.
func New(files fs.FS) (http.Handler, error) {
	names := []string{"index.html", "200.html"}
	pages := make([][]byte, 0, len(names))

	for _, name := range names {
		if err := statFile(files, name); err != nil {
			return nil, fmt.Errorf("web build has no %s: run \"npm run build\" in web/ and copy web/build to dist: %w", name, err)
		}

		page, err := fs.ReadFile(files, name)

		if err != nil {
			return nil, fmt.Errorf("read web build page %s: %w", name, err)
		}

		pages = append(pages, page)
	}

	policy := pagePolicy(pages...)
	reading := readerPolicy(pages...)
	copies, err := packFiles(files)

	if err != nil {
		return nil, fmt.Errorf("pack the web build: %w", err)
	}

	serveFile := func(w http.ResponseWriter, r *http.Request, name string) {
		// index.html and other .html files get the page policy. Other files keep the strict policy.
		if strings.HasSuffix(name, ".html") {
			pageCSP := policy

			if name == "200.html" && (r.URL.Path == "/read" || strings.HasPrefix(r.URL.Path, "/read/")) {
				pageCSP = reading
			}

			w.Header().Set("Content-Security-Policy", pageCSP)
		}

		// A cache between us and the browser must keep both forms apart.
		w.Header().Set("Vary", "Accept-Encoding")
		file := copies[name]
		w.Header().Set("ETag", `"`+file.tag+`"`)

		// "/index.html" only leads to "/", and Go does that below.
		if file.packed == nil || !acceptsGzip(r) || r.URL.Path == "/index.html" {
			http.ServeFileFS(w, r, files, name)
			return
		}

		w.Header().Set("Content-Encoding", "gzip")
		// The packed form is another text, so it needs another tag.
		w.Header().Set("ETag", `"`+file.tag+`-gzip"`)
		// ServeContent takes the type from the name. The zero time means that nobody knows when the file was changed.
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(file.packed))
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// "no-cache" makes the browser ask again each time, so a new build is seen at once.
		w.Header().Set("Cache-Control", "no-cache")

		// POST to "/" gets 405 because pages and files only answer GET and HEAD.
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		// "/" sends index.html with no-cache, so the next build can replace the page.
		if r.URL.Path == "/" {
			serveFile(w, r, "index.html")
			return
		}

		name := strings.TrimPrefix(r.URL.Path, "/")
		route := strings.TrimSuffix(name, "/")

		// "/../outside.txt" gets 404 because a build path cannot contain ".." as a part.
		if !fs.ValidPath(route) || route == "." {
			http.NotFound(w, r)
			return
		}

		// "/robots.txt" sends the file because it exists in the build.
		if name == route && statFile(files, name) == nil {
			// "/_app/immutable/" files can be cached for a year. Each name has a fingerprint
			// of the file's content, so a new build gives changed files new names.
			if strings.HasPrefix(name, "_app/immutable/") {
				w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
			}

			// "/index.html" keeps Go's redirect with no-cache so a new build can replace it.
			serveFile(w, r, name)
			return
		}

		first, _, _ := strings.Cut(route, "/")

		// "/api/v1/x" gets 404. Missing files under these names never get the app page.
		switch first {
		case "_app", "api", "opds", "dav":
			http.NotFound(w, r)
			return
		}

		// "/favicon.ico" gets 404. A dot in the last part marks a request for a file.
		if strings.Contains(path.Base(route), ".") {
			http.NotFound(w, r)
			return
		}

		// "/library/1" has no file, so the app page 200.html is sent and the app decides.
		serveFile(w, r, "200.html")
	}), nil
}

// "_app" is a folder, so statFile returns an error and no list is shown.
func statFile(files fs.FS, name string) error {
	info, err := fs.Stat(files, name)

	if err != nil {
		return err
	}

	if !info.Mode().IsRegular() {
		return &fs.PathError{Op: "stat regular file", Path: name, Err: fs.ErrInvalid}
	}

	return nil
}
