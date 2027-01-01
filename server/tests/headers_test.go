package tests

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/7DedSins/Almagest/server/internal/httpx"
	"github.com/7DedSins/Almagest/server/internal/webdist"
)

const (
	cspHeader = "Content-Security-Policy"
	strictCSP = "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

func TestSecureHeaders(t *testing.T) {
	const ownPolicy = "default-src 'self'"
	cases := []struct {
		name   string
		status int
		policy string
		handle http.HandlerFunc
	}{
		{"ok", http.StatusOK, strictCSP, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}},
		{"not found", http.StatusNotFound, strictCSP, http.NotFound},
		{"method not allowed", http.StatusMethodNotAllowed, strictCSP, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}},
		{"redirect", http.StatusFound, strictCSP, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		}},
		{"implicit ok", http.StatusOK, strictCSP, func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, "ok")
		}},
		{"page override", http.StatusOK, ownPolicy, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set(cspHeader, ownPolicy)
			fmt.Fprint(w, "page")
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := map[string]string{
				"X-Content-Type-Options":     "nosniff",
				"Referrer-Policy":            "no-referrer",
				"Cross-Origin-Opener-Policy": "same-origin",
				"Permissions-Policy":         "camera=(), microphone=(), geolocation=(), payment=(), usb=()",
				cspHeader:                    tc.policy,
			}

			w := webRequest(httpx.SecureHeaders(tc.handle), http.MethodGet, "/")
			resp := w.Result()
			defer resp.Body.Close()

			if resp.StatusCode != tc.status {
				t.Errorf("status = %d, want %d", resp.StatusCode, tc.status)
			}

			for name, value := range want {
				got := resp.Header.Values(name)

				if len(got) != 1 || got[0] != value {
					t.Errorf("%s = %q, want one value %q", name, got, value)
				}
			}

			if got := resp.Header.Values("Strict-Transport-Security"); len(got) != 0 {
				t.Errorf("Strict-Transport-Security = %q, want no header", got)
			}
		})
	}
}

func TestWebdistPagePolicy(t *testing.T) {
	const first = "first();\nnext();"
	const second = " second(); "
	const external = "external();"
	site := fstest.MapFS{
		"index.html": {Data: []byte("<script type=\"module\">" + strings.ReplaceAll(first, "\n", "\r\n") +
			"</script><script src='site.js'>" + external + "</script>")},
		"200.html":   {Data: []byte("<script>" + second + "</script><script>" + first + "</script>")},
		"other.html": {Data: []byte("<script>unlisted();</script>")},
		"site.js":    {Data: []byte(external)},
	}

	h := httpx.SecureHeaders(webHandler(t, site))
	want := "default-src 'none'; script-src 'self' " + scriptHash(first) + " " + scriptHash(second) +
		"; style-src 'self'; style-src-attr 'unsafe-inline'; img-src 'self' data:; font-src 'self'; " +
		"connect-src 'self'; media-src 'self'; frame-src 'self'; worker-src 'self'; manifest-src 'self'; " +
		"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

	for _, path := range []string{"/", "/library/1", "/200.html", "/other.html", "/reader", "/readme", "/book/read"} {
		w := webRequest(h, http.MethodGet, path)
		got := w.Result().Header.Values(cspHeader)

		if w.Code != http.StatusOK || len(got) != 1 || got[0] != want {
			t.Errorf("%s: status = %d, CSP = %q, want 200 and %q", path, w.Code, got, want)
		}
	}

	reader := "default-src 'none'; script-src 'self' " + scriptHash(first) + " " + scriptHash(second) +
		"; style-src 'self' 'unsafe-inline' blob:; style-src-attr 'unsafe-inline'; img-src data: blob:; font-src 'self' data: blob:; " +
		"connect-src 'self'; media-src 'none'; frame-src blob:; worker-src 'self'; manifest-src 'self'; " +
		"base-uri 'none'; form-action 'none'; frame-ancestors 'self'"

	for _, path := range []string{"/read", "/read/", "/read/a/b"} {
		w := webRequest(h, http.MethodGet, path)
		got := w.Result().Header.Values(cspHeader)

		if w.Code != http.StatusOK || len(got) != 1 || got[0] != reader {
			t.Errorf("%s: status = %d, CSP = %q, want 200 and %q", path, w.Code, got, reader)
		}
	}

	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/site.js", http.StatusOK},
		{"/missing.js", http.StatusNotFound},
	} {
		w := webRequest(h, http.MethodGet, tc.path)

		if got := w.Result().Header.Get(cspHeader); w.Code != tc.status || got != strictCSP {
			t.Errorf("%s: status = %d, CSP = %q, want %d and %q", tc.path, w.Code, got, tc.status, strictCSP)
		}
	}
}

func scriptHash(script string) string {
	sum := sha256.Sum256([]byte(script))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

func TestWebdistEmbeddedPagePolicy(t *testing.T) {
	pages, err := webdist.Handler()

	if err != nil {
		t.Fatal(err)
	}

	h := httpx.SecureHeaders(pages)
	scripts := regexp.MustCompile(`(?is)<script(\s[^>]*)?>(.*?)</script\s*>`)
	src := regexp.MustCompile(`(?i)\s+src(?:\s|=|$)`)
	style := regexp.MustCompile(`(?i)<style(?:\s|>)`)
	event := regexp.MustCompile(`(?is)<[a-z][\w:-]*(?:\s+[^>\s=]+(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+))?)*?\s+on[\w:-]+\s*=`)

	for _, path := range []string{"/", "/library/1"} {
		t.Run(path, func(t *testing.T) {
			w := webRequest(h, http.MethodGet, path)
			body := w.Body.String()
			policy := w.Result().Header.Get(cspHeader)
			var scriptSources []string

			for _, part := range strings.Split(policy, ";") {
				fields := strings.Fields(part)

				if len(fields) > 0 && fields[0] == "script-src" {
					scriptSources = fields[1:]
				}
			}

			if w.Code != http.StatusOK || len(scriptSources) == 0 {
				t.Fatalf("status = %d, CSP = %q, want 200 and script sources", w.Code, policy)
			}

			inline := 0

			for _, script := range scripts.FindAllStringSubmatch(body, -1) {
				if src.MatchString(script[1]) {
					continue
				}

				inline++
				hash := scriptHash(strings.ReplaceAll(script[2], "\r\n", "\n"))

				if !slices.Contains(scriptSources, hash) {
					t.Errorf("inline script hash %s missing from %q", hash, scriptSources)
				}
			}

			if inline == 0 {
				t.Error("page has no inline script")
			}

			markup := scripts.ReplaceAllString(body, "")

			if style.MatchString(markup) || event.MatchString(markup) {
				t.Error("page has a style block or an inline event attribute")
			}
		})
	}
}

func TestNewServer(t *testing.T) {
	srv := httpx.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "start")
		w.(http.Flusher).Flush()

		select {
		case <-r.Context().Done():
			return
		case <-time.After(time.Second):
		}

		if r.Context().Err() == nil {
			fmt.Fprint(w, " end")
		}
	}))

	if srv.ReadHeaderTimeout != 10*time.Second || srv.ReadTimeout != 30*time.Second ||
		srv.IdleTimeout != 2*time.Minute || srv.WriteTimeout != 0 {
		t.Fatalf("timeouts = %v, %v, %v, %v, want 10s, 30s, 2m, 0",
			srv.ReadHeaderTimeout, srv.ReadTimeout, srv.IdleTimeout, srv.WriteTimeout)
	}

	const short = 300 * time.Millisecond
	shortServer := &http.Server{
		Handler:           srv.Handler,
		ReadHeaderTimeout: short,
		ReadTimeout:       short,
		IdleTimeout:       short,
		WriteTimeout:      srv.WriteTimeout,
	}

	ln := loopbackListener(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		shortServer.Serve(ln)
	}()

	defer func() {
		shortServer.Close()
		<-done
	}()

	t.Run("partial request", func(t *testing.T) {
		conn, err := net.DialTimeout("tcp", ln.Addr().String(), 2*time.Second)

		if err != nil {
			t.Fatal(err)
		}

		defer conn.Close()

		if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatal(err)
		}

		if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: "); err != nil {
			t.Fatal(err)
		}

		if _, err := io.Copy(io.Discard, conn); err != nil {
			t.Fatalf("partial request did not close cleanly within two seconds: %v", err)
		}
	})

	t.Run("slow response", func(t *testing.T) {
		client := &http.Client{Timeout: 3 * time.Second}
		defer client.CloseIdleConnections()
		resp, err := client.Get("http://" + ln.Addr().String() + "/")

		if err != nil {
			t.Fatal(err)
		}

		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)

		if err != nil || resp.StatusCode != http.StatusOK || string(body) != "start end" {
			t.Fatalf("status = %d, body = %q, err = %v, want 200 and complete response", resp.StatusCode, body, err)
		}
	})
}
