package tests

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/7DedSins/Almagest/server/internal/webdist"
)

const (
	startHTML = "<html>Start page</html>"
	appHTML   = "<html>App fallback</html>"
	assetCSS  = "body { margin: 0; }"
	noCache   = "no-cache"
	immutable = "private, max-age=31536000, immutable"
	htmlType  = "text/html; charset=utf-8"
	textType  = "text/plain; charset=utf-8"
	notFound  = "404 page not found\n"
)

// webAssets finds the scripts and styles in a page, for example "./_app/immutable/entry/start.D4vz.js".
var webAssets = regexp.MustCompile(`(?:\./|/)_app/[^\s"'<>?#]+`)

// webdistHandler serves the real pages that are built into the program.
var webdistHandler = webdist.Handler

func webSite() fstest.MapFS {
	return fstest.MapFS{
		"index.html":              {Data: []byte(startHTML)},
		"200.html":                {Data: []byte(appHTML)},
		"_app/immutable/site.css": {Data: []byte(assetCSS)},
		"_app/version.txt":        {Data: []byte("1")},
		"api/present.txt":         {Data: []byte("present")},
		"library/example.txt":     {Data: []byte("example")},
		"robots.txt":              {Data: []byte("User-agent: *\n")},
	}
}

func webHandler(t *testing.T, files fs.FS) http.Handler {
	t.Helper()
	h, err := webdist.New(files)

	if err != nil {
		t.Fatal(err)
	}

	return h
}

func webRequest(h http.Handler, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func TestWebdistFiles(t *testing.T) {
	site := webSite()
	h := webHandler(t, site)
	server := httptest.NewServer(h)
	defer server.Close()
	client := server.Client()
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}

	cases := []struct {
		path        string
		status      int
		body        string
		cache       string
		contentType string
		location    string
	}{
		{"/", 200, startHTML, noCache, htmlType, ""},
		{"/200.html", 200, appHTML, noCache, htmlType, ""},
		{"/index.html", 301, "", noCache, "", "./"},
		{"/robots.txt", 200, "User-agent: *\n", noCache, textType, ""},
		{"/_app/immutable/site.css", 200, assetCSS, immutable, "text/css; charset=utf-8", ""},
		{"/_app/version.txt", 200, "1", noCache, textType, ""},
		{"/api/present.txt", 200, "present", noCache, textType, ""},
		{"/_app/immutable/", 404, notFound, noCache, textType, ""},
		{"/_app/immutable", 404, notFound, noCache, textType, ""},
		{"/_app/", 404, notFound, noCache, textType, ""},
		{"/_app", 404, notFound, noCache, textType, ""},
		{"/_app/missing.js", 404, notFound, noCache, textType, ""},
		{"/_app/immutable/missing.js", 404, notFound, noCache, textType, ""},
		{"/api", 404, notFound, noCache, textType, ""},
		{"/api/", 404, notFound, noCache, textType, ""},
		{"/api/v1/x", 404, notFound, noCache, textType, ""},
		{"/opds", 404, notFound, noCache, textType, ""},
		{"/dav/x", 404, notFound, noCache, textType, ""},
		{"/favicon.ico", 404, notFound, noCache, textType, ""},
		{"/a/x.js/", 404, notFound, noCache, textType, ""},
		{"/apiary", 200, appHTML, noCache, htmlType, ""},
		{"/API", 200, appHTML, noCache, htmlType, ""},
		{"/library", 200, appHTML, noCache, htmlType, ""},
		{"/library/", 200, appHTML, noCache, htmlType, ""},
		{"/library/1", 200, appHTML, noCache, htmlType, ""},
		{"/library/1/", 200, appHTML, noCache, htmlType, ""},
		{"/a/b/c", 200, appHTML, noCache, htmlType, ""},
		{"/a.b/c", 200, appHTML, noCache, htmlType, ""},
	}

	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			get := webRequest(h, http.MethodGet, tc.path)

			if get.Code != tc.status || get.Body.String() != tc.body {
				t.Errorf("GET status and body = %d, %q, want %d, %q", get.Code, get.Body, tc.status, tc.body)
			}

			if got := get.Header().Get("Cache-Control"); got != tc.cache {
				t.Errorf("GET Cache-Control = %q, want %q", got, tc.cache)
			}

			if got := get.Header().Get("Content-Type"); got != tc.contentType {
				t.Errorf("GET Content-Type = %q, want %q", got, tc.contentType)
			}

			if got := get.Header().Get("Location"); got != tc.location {
				t.Errorf("GET Location = %q, want %q", got, tc.location)
			}

			head, err := client.Head(server.URL + tc.path)

			if err != nil {
				t.Fatal(err)
			}

			defer head.Body.Close()
			body, err := io.ReadAll(head.Body)

			if err != nil {
				t.Fatal(err)
			}

			if head.StatusCode != get.Code || len(body) != 0 {
				t.Errorf("HEAD status and body = %d, %q, want %d and no body", head.StatusCode, body, get.Code)
			}

			for _, header := range []string{"Cache-Control", "Content-Type", "Location"} {
				got, want := head.Header.Get(header), get.Header().Get(header)

				if got != want {
					t.Errorf("HEAD %s = %q, want GET value %q", header, got, want)
				}
			}
		})
	}
}

func TestWebdistPost(t *testing.T) {
	h := webHandler(t, webSite())
	w := webRequest(h, http.MethodPost, "/_app/immutable/site.css")

	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET, HEAD" || w.Header().Get("Cache-Control") != noCache {
		t.Errorf("POST status = %d, headers = %v, want 405, Allow GET, HEAD and no-cache", w.Code, w.Header())
	}
}

func TestWebdistRangeCache(t *testing.T) {
	h := webHandler(t, webSite())
	cases := []struct {
		rangeHeader string
		status      int
		immutable   bool
	}{
		{"bytes=0-3", http.StatusPartialContent, true},
		{"bytes=1000-", http.StatusRequestedRangeNotSatisfiable, false},
	}

	for _, tc := range cases {
		t.Run(tc.rangeHeader, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/_app/immutable/site.css", nil)
			r.Header.Set("Range", tc.rangeHeader)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)

			gotImmutable := w.Header().Get("Cache-Control") == immutable

			if w.Code != tc.status || gotImmutable != tc.immutable {
				t.Errorf("range status = %d, headers = %v, want %d and one-year cache = %t", w.Code, w.Header(), tc.status, tc.immutable)
			}
		})
	}
}

func TestWebdistInvalidPathsStayInsideSite(t *testing.T) {
	const outside = "Outside the site root"
	files := fstest.MapFS{"outside.txt": {Data: []byte(outside)}}

	for name, file := range webSite() {
		files["site/"+name] = file
	}

	site, err := fs.Sub(files, "site")

	if err != nil {
		t.Fatal(err)
	}

	h := webHandler(t, site)
	paths := []string{
		"/../outside.txt",
		"/%2e%2e/outside.txt",
		"/outside.txt%00",
		"//outside.txt",
		"/a//outside.txt",
		"/..%5coutside.txt",
		"/..%5capp",
		"/library%5c1",
		"/library%00",
	}

	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			w := webRequest(h, http.MethodGet, path)
			body := w.Body.String()

			if w.Code != http.StatusBadRequest && w.Code != http.StatusNotFound && (w.Code != http.StatusOK || body != appHTML) {
				t.Errorf("status and body = %d, %q, want 400, 404, or 200 with the app page", w.Code, body)
			}

			if strings.Contains(body, outside) || w.Header().Get("Cache-Control") == immutable {
				t.Errorf("invalid path returned body %q and headers %v", w.Body, w.Header())
			}
		})
	}
}

func TestWebdistRequiresBuildPages(t *testing.T) {
	cases := []struct {
		label string
		name  string
		mode  fs.FileMode
	}{
		{"missing index", "index.html", 0},
		{"missing fallback", "200.html", 0},
		{"fallback directory", "200.html", fs.ModeDir},
		{"index special file", "index.html", fs.ModeNamedPipe},
	}

	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			files := webSite()
			delete(files, tc.name)

			if tc.mode != 0 {
				files[tc.name] = &fstest.MapFile{Mode: tc.mode}
			}

			_, err := webdist.New(files)
			want := "web build has no " + tc.name + `: run "npm run build" in web/ and copy web/build to dist`

			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("New error = %v, want %q", err, want)
			}

			cause := fs.ErrNotExist

			if tc.mode != 0 {
				cause = fs.ErrInvalid
			}

			if !errors.Is(err, cause) {
				t.Errorf("New error = %v, want wrapped cause %v", err, cause)
			}
		})
	}
}

func TestWebdistEmbeddedBuild(t *testing.T) {
	h, err := webdist.Handler()

	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/", "/library/1"} {
		t.Run(path, func(t *testing.T) {
			w := webRequest(h, http.MethodGet, path)
			body := w.Body.String()

			if w.Code != http.StatusOK || w.Header().Get("Content-Type") != htmlType {
				t.Fatalf("status = %d, Content-Type = %q, want 200 and HTML", w.Code, w.Header().Get("Content-Type"))
			}

			if path == "/library/1" && !strings.Contains(body, `"/_app/immutable/`) {
				t.Error("fallback HTML has no root-relative immutable asset reference")
			}

			refs := webAssets.FindAllString(body, -1)

			if len(refs) == 0 {
				t.Fatal("HTML has no asset references")
			}

			for _, ref := range refs {
				asset := webRequest(h, http.MethodGet, strings.TrimPrefix(ref, "."))

				if asset.Code != http.StatusOK {
					t.Errorf("asset %q status = %d, want 200", ref, asset.Code)
				}
			}
		})
	}

	w := webRequest(h, http.MethodGet, "/_app/immutable/")

	if w.Code != http.StatusNotFound || w.Body.String() != notFound {
		t.Errorf("immutable directory status and body = %d, %q, want 404 and %q", w.Code, w.Body, notFound)
	}
}
