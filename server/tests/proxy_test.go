package tests

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestBehindReverseProxy puts Go's own reverse proxy with HTTPS in front of the server, as people do with Caddy or nginx.
func TestBehindReverseProxy(t *testing.T) {
	for _, trusted := range []bool{true, false} {
		m := newManageTest(t)

		if trusted {
			options := m.options
			options.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
			m.apiTest.start(options)
		}

		backend, err := url.Parse(m.serve(t))
		storeOK(t, err)
		front := httptest.NewTLSServer(&httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(backend)
			r.SetXForwarded()
		}})
		t.Cleanup(front.Close)
		// This client knows the certificate of front.
		client := front.Client()
		t.Cleanup(client.CloseIdleConnections)
		send := func(method, path, body string, headers ...string) (*http.Response, string) {
			t.Helper()
			r, err := http.NewRequestWithContext(t.Context(), method, front.URL+path, strings.NewReader(body))
			storeOK(t, err)
			r.Header.Set("Content-Type", "application/json")

			for i := 0; i < len(headers); i += 2 {
				r.Header.Set(headers[i], headers[i+1])
			}

			resp, err := client.Do(r)
			storeOK(t, err)

			if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
				return resp, ""
			}

			defer resp.Body.Close()
			text, err := io.ReadAll(resp.Body)
			storeOK(t, err)
			return resp, string(text)
		}
		resp, text := send("POST", loginPath, loginBody(t, "Anna", testPassword, ""))

		if !trusted {
			if resp.StatusCode != 403 || !strings.Contains(text, "proxy-not-trusted") || !strings.Contains(m.log.String(), `"address":"127.0.0.1"`) {
				t.Errorf("an unknown proxy = %d %s, log = %s", resp.StatusCode, text, m.log)
			}

			continue
		}

		storeWant(t, resp.StatusCode, 200)
		cookie := resp.Cookies()[0]

		if !cookie.Secure || !cookie.HttpOnly {
			t.Errorf("cookie behind HTTPS = %+v, want Secure", cookie)
		}

		// The events come through at once. A proxy that collects them first would make them useless.
		resp, _ = send("GET", eventsPath, "", "Cookie", pair(cookie))
		l := &eventLine{resp: resp, reader: bufio.NewReader(resp.Body), cancel: func() { resp.Body.Close() }}
		defer l.close()
		event, _ := l.next(t, 5*time.Second)
		storeWant(t, event, "resync {}")
		resp, _ = send("POST", logoutPath, "", "Cookie", pair(cookie), csrf, "1")
		storeWant(t, resp.StatusCode, 204)
	}
}
