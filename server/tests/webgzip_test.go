package tests

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// largeSite has a script and a page that are worth packing, and two files that are not.
func largeSite() (fstest.MapFS, string) {
	script := strings.Repeat("export const words = 'the same words again';\n", 200)
	site := webSite()
	site["_app/immutable/app.js"] = &fstest.MapFile{Data: []byte(script)}
	site["index.html"] = &fstest.MapFile{Data: []byte("<html>" + strings.Repeat("<p>Start</p>", 300) + "</html>")}
	// A font is packed already, and a tiny file would only grow.
	site["_app/immutable/font.woff2"] = &fstest.MapFile{Data: []byte(strings.Repeat("font", 2000))}
	return site, script
}

func webGet(h http.Handler, path string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)

	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func unpack(t *testing.T, body io.Reader) string {
	t.Helper()
	reader, err := gzip.NewReader(body)

	if err != nil {
		t.Fatal(err)
	}

	text, err := io.ReadAll(reader)
	storeOK(t, err)
	return string(text)
}

func TestWebdistGzip(t *testing.T) {
	site, script := largeSite()
	h := webHandler(t, site)

	for _, accepted := range []string{"gzip", "gzip, deflate, br", "br;q=1.0, GZIP;q=0.5", "deflate,gzip"} {
		w := webGet(h, "/_app/immutable/app.js", "Accept-Encoding", accepted)

		if w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" || w.Body.Len() > len(script)/10 {
			t.Fatalf("%q = %d %v with %d bytes, want a small packed answer", accepted, w.Code, w.Header(), w.Body.Len())
		}

		if got := w.Header(); !strings.HasPrefix(got.Get("Content-Type"), "text/javascript") || got.Get("Cache-Control") != immutable || got.Get("Vary") != "Accept-Encoding" {
			t.Errorf("headers = %v", got)
		}

		if unpack(t, w.Body) != script {
			t.Error("the unpacked script is another one")
		}
	}

	// Who does not ask for it gets the plain file. The caches in between are told that there are two.
	for _, accepted := range []string{"", "br", "identity", "gzip;q=0", "gzip; q=0.0, br", "xgzip"} {
		w := webGet(h, "/_app/immutable/app.js", "Accept-Encoding", accepted)

		if w.Code != 200 || w.Header().Get("Content-Encoding") != "" || w.Body.String() != script || w.Header().Get("Vary") != "Accept-Encoding" {
			t.Errorf("%q = %d %v, want the plain script", accepted, w.Code, w.Header())
		}
	}

	for _, path := range []string{"/_app/immutable/font.woff2", "/robots.txt", "/_app/immutable/site.css"} {
		if w := webGet(h, path, "Accept-Encoding", "gzip"); w.Code != 200 || w.Header().Get("Content-Encoding") != "" {
			t.Errorf("%s = %d %v, want it as it is", path, w.Code, w.Header())
		}
	}
}

// A page has the same policy and the same rules for caches, packed or not. The policy is made from the plain text.
func TestWebdistGzipPages(t *testing.T) {
	site, _ := largeSite()
	h := webHandler(t, site)
	plain, packed := webGet(h, "/"), webGet(h, "/", "Accept-Encoding", "gzip")
	storeWant(t, packed.Header().Get("Content-Encoding"), "gzip")
	storeWant(t, unpack(t, packed.Body), plain.Body.String())

	for _, name := range []string{"Content-Security-Policy", "Cache-Control", "Content-Type"} {
		if plain.Header().Get(name) == "" || plain.Header().Get(name) != packed.Header().Get(name) {
			t.Errorf("%s = %q plain and %q packed", name, plain.Header().Get(name), packed.Header().Get(name))
		}
	}

	// A cache that knows only one of the two forms must not take it for the other one.
	if plain.Header().Get("ETag") == packed.Header().Get("ETag") {
		t.Error("both forms have the same tag")
	}

	// The other addresses behave as before.
	storeWant(t, webGet(h, "/index.html", "Accept-Encoding", "gzip").Code, 301)
	storeWant(t, webGet(h, "/missing.js", "Accept-Encoding", "gzip").Code, 404)
	storeWant(t, webGet(h, "/api/x", "Accept-Encoding", "gzip").Code, 404)
}

// A browser that has the newest page already gets 304 without a body. A new build is seen at once, because its text is different.
func TestWebdistUnchanged(t *testing.T) {
	site, _ := largeSite()
	h := webHandler(t, site)
	tags := map[string]bool{}

	for _, headers := range [][]string{{}, {"Accept-Encoding", "gzip"}} {
		for _, path := range []string{"/", "/library/1"} {
			first := webGet(h, path, headers...)
			tag := first.Header().Get("ETag")

			if len(tag) < 10 || tags[tag] {
				t.Fatalf("%s %v: ETag = %q, want one of its own", path, headers, tag)
			}

			tags[tag] = true
			again := webGet(h, path, append([]string{"If-None-Match", tag}, headers...)...)

			if again.Code != 304 || again.Body.Len() != 0 || again.Header().Get("Content-Security-Policy") == "" {
				t.Errorf("%s again = %d with %d bytes, %v", path, again.Code, again.Body.Len(), again.Header())
			}

			site["index.html"].Data = append(site["index.html"].Data, ' ')
			site["200.html"].Data = append(site["200.html"].Data, ' ')

			if w := webGet(webHandler(t, site), path, append([]string{"If-None-Match", tag}, headers...)...); w.Code != 200 {
				t.Errorf("%s in a new build = %d, want 200", path, w.Code)
			}

			h = webHandler(t, site)
		}
	}
}

// TestWebdistRealSize is the limit for the first visit: 90 KB of scripts and 20 KB of styles, packed.
func TestWebdistRealSize(t *testing.T) {
	h, err := webdistHandler()
	storeOK(t, err)
	page := webGet(h, "/").Body.String()
	sizes := map[string]int{}

	for _, ref := range webAssets.FindAllString(page, -1) {
		w := webGet(h, strings.TrimPrefix(ref, "."), "Accept-Encoding", "gzip")
		storeWant(t, w.Code, 200)
		kind := ref[strings.LastIndex(ref, ".")+1:]
		sizes[kind] += w.Body.Len()
	}

	t.Logf("first page: %d bytes of scripts, %d bytes of styles", sizes["js"], sizes["css"])

	if sizes["js"] == 0 || sizes["js"] > 90_000 || sizes["css"] == 0 || sizes["css"] > 20_000 {
		t.Errorf("sizes = %v, want at most 90,000 bytes of scripts and 20,000 of styles, and some of both", sizes)
	}
}
