package tests

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/7DedSins/Almagest/server/internal/account"
	"github.com/7DedSins/Almagest/server/internal/api"
	"github.com/7DedSins/Almagest/server/internal/blobs"
	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/events"
	"github.com/7DedSins/Almagest/server/internal/library"
)

// apiTest is the whole web side of the server, with the made-up pages of webdist_test.go.
type apiTest struct {
	*accountTest
	options api.Options
	server  *api.Server
	handler http.Handler
	log     *lockedBuffer
	// stopping tells the server that the program ends.
	stopping func()
	// t and compare are for the comparison of every answer with the API reference. A test with its own table of addresses sets compare to false.
	t       *testing.T
	compare bool
}

func newAPITest(t *testing.T, proxies ...string) *apiTest {
	t.Helper()
	a := &apiTest{accountTest: newAccountTest(t), log: &lockedBuffer{}, t: t, compare: true}
	// No library at all. Tests that need some use newManageTest.
	libraries, err := library.New(t.Context(), config.Config{}, a.catalog, a.dataDir, library.Options{})
	storeOK(t, err)
	stopping, stop := context.WithCancel(context.Background())
	a.stopping = stop
	t.Cleanup(stop)
	options := api.Options{Copies: a.newCopies(t, libraries, 0), DB: a.db, Libraries: libraries, Events: events.NewHub(), Stopping: stopping.Done(), Catalog: a.catalog, DataDir: a.dataDir, Accounts: a.s, Pages: webHandler(t, webSite()), Logger: slog.New(slog.NewJSONHandler(a.log, nil)), Now: a.now}

	for _, proxy := range proxies {
		options.TrustedProxies = append(options.TrustedProxies, netip.MustParsePrefix(proxy))
	}

	a.start(options)
	return a
}

// start makes the server. Tests that change an option start it again.
func (a *apiTest) start(options api.Options) {
	a.options = options
	a.server = api.New(options)
	a.handler = a.server.Handler()
}

// newCopies makes the cache of book copies. minFree is the room that must stay free on the disk.
func (a *apiTest) newCopies(t *testing.T, libraries *library.Service, minFree int64) *blobs.Cache {
	t.Helper()
	cache, err := blobs.New(t.Context(), blobs.Options{DataDir: a.dataDir, Hashes: a.catalog, Source: libraries.Source, MaxSize: 1 << 30, MinFree: minFree,
		Logger: slog.New(slog.NewJSONHandler(a.log, nil))})
	storeOK(t, err)
	// t.Context() has ended when this runs, so every copy stops. The database is closed after it.
	t.Cleanup(cache.Wait)

	return cache
}

func (a *apiTest) useLibraries(libraries *library.Service) {
	a.options.Libraries = libraries
	a.options.Copies = a.newCopies(a.t, libraries, 0)
	a.start(a.options)
}

// send makes one request from 192.0.2.1, the address that httptest uses. headers are pairs: name, value.
func (a *apiTest) send(method, path, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")

	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "from" {
			r.RemoteAddr = headers[i+1]
		} else {
			r.Header.Set(headers[i], headers[i+1])
		}
	}

	w := httptest.NewRecorder()
	a.handler.ServeHTTP(w, r)

	if a.compare {
		checkReference(a.t, r, body, w)
	}

	return w
}

// table replaces the addresses of the server by those of a test.
func (a *apiTest) table(routes ...api.Route) {
	a.handler, a.compare = a.server.HandlerFor(routes), false
}

const setupPath = "/api/v1/auth/setup"

// setupBody is the JSON of a setup request.
func setupBody(t *testing.T, code, username, password string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"code": code, "username": username, "password": password})
	storeOK(t, err)
	return string(body)
}

// wantProblem checks the fixed form of a mistake (RFC 9457).
func wantProblem(t *testing.T, w *httptest.ResponseRecorder, status int, name string) string {
	t.Helper()
	var problem struct {
		Type, Title, Detail string
		Status              int
	}

	decoder := json.NewDecoder(w.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&problem); err != nil {
		t.Errorf("%s: the answer %d is not a problem: %v", name, w.Code, err)
		return ""
	}

	if w.Code != status || problem.Status != status || problem.Type != "urn:almagest:problem:"+name || problem.Title == "" || problem.Detail == "" {
		t.Errorf("answer = %d %+v, want %d %s", w.Code, problem, status, name)
	}

	if media, cache := w.Header().Get("Content-Type"), w.Header().Get("Cache-Control"); media != "application/problem+json" || cache != "no-store" {
		t.Errorf("%s: Content-Type = %q, Cache-Control = %q", name, media, cache)
	}

	return problem.Detail
}

// publicAddresses is the whole list of what is open without sign-in, besides the page and its files.
// A new line in the server needs a new line here, so nothing becomes public by accident.
var publicAddresses = []string{"GET /healthz", "GET /readyz", "POST /api/v1/auth/login", "POST /api/v1/auth/setup", "POST /api/v1/auth/token"}

func TestPublicAddresses(t *testing.T) {
	a := newAPITest(t)
	var public []string

	for _, route := range a.server.Routes() {
		if route.Access == api.Public {
			public = append(public, route.Method+" "+route.Path)
		} else if w := a.send(route.Method, route.Path, "{}"); w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s = %d without sign-in, want 401", route.Method, route.Path, w.Code)
		}
	}

	slices.Sort(public)
	storeWant(t, public, publicAddresses)
}

// TestAddressWithoutAccess: a line in the table that does not say who may use it is closed.
func TestAddressWithoutAccess(t *testing.T) {
	a := newAPITest(t)
	called := false
	handler := func(w http.ResponseWriter, _ *http.Request) { called = true }
	a.table(
		api.Route{Method: "GET", Path: "/api/v1/forgotten", Handler: handler},
		api.Route{Method: "GET", Path: "/api/v1/strange", Access: 99, Handler: handler},
		api.Route{Method: "GET", Path: "/outside", Handler: handler},
	)

	for _, path := range []string{"/api/v1/forgotten", "/api/v1/strange", "/outside"} {
		wantProblem(t, a.send("GET", path, ""), 401, "setup-needed")
	}

	storeWant(t, called, false)
}

func TestUnknownAPIAddresses(t *testing.T) {
	a := newAPITest(t)
	check := func(name string) {
		t.Helper()

		for _, path := range []string{"/api", "/api/", "/api/v1/books", "/api/v1/auth/", "/api/v1/auth/setup/", "/api/v1/auth/setup/x",
			"/%61pi/v1/books", "/api/v1/covers/x.jpg", "/api/v1/books?q=dune"} {
			for _, method := range []string{"GET", "POST", "DELETE", "OPTIONS"} {
				w := a.send(method, path, "")
				storeWant(t, w.Header().Get("WWW-Authenticate"), "Bearer")
				wantProblem(t, w, 401, name)
			}
		}
	}
	check("setup-needed")

	if detail := wantProblem(t, a.send("GET", "/api", ""), 401, "setup-needed"); !strings.Contains(detail, "almagest setup") {
		t.Errorf("detail = %q, want the name of the command", detail)
	}

	_, err := a.s.CreateOwner(t.Context(), a.code(t), "anna", testPassword)
	storeOK(t, err)
	check("sign-in-needed")

	// The page belongs to everybody, and /apiary is a page and not the API. Everything below /opds asks for an app password, see opds_test.go.
	for path, want := range map[string]string{"/": "", "/library/1": "", "/apiary": "", "/dav": "404"} {
		if w := a.send("GET", path, ""); (w.Code == http.StatusNotFound) != (want == "404") || w.Code == http.StatusUnauthorized {
			t.Errorf("GET %s = %d", path, w.Code)
		}
	}
}

func TestWrongMethod(t *testing.T) {
	a := newAPITest(t)

	for _, method := range []string{"GET", "HEAD", "PUT", "DELETE", "OPTIONS"} {
		w := a.send(method, setupPath, "")
		storeWant(t, w.Header().Get("Allow"), "POST")
		wantProblem(t, w, 405, "method-not-allowed")
	}

	for _, path := range []string{"/healthz", "/readyz"} {
		w := a.send("POST", path, "")
		storeWant(t, w.Header().Get("Allow"), "GET, HEAD")
		storeWant(t, w.Code, http.StatusMethodNotAllowed)
	}
}

func TestHealthAnswers(t *testing.T) {
	a := newAPITest(t)

	for _, path := range []string{"/healthz", "/readyz"} {
		w := a.send("GET", path, "")
		storeWant(t, w.Code, http.StatusOK)
		storeWant(t, w.Body.String(), "ok\n")
	}

	// Without its database the program still runs, but it is not ready. The reason stays inside.
	a.db.Close()
	storeWant(t, a.send("GET", "/healthz", "").Code, http.StatusOK)
	w := a.send("GET", "/readyz", "")
	storeWant(t, w.Code, http.StatusServiceUnavailable)
	storeWant(t, w.Body.String(), "not ready\n")
}

func TestSetupAnswers(t *testing.T) {
	a := newAPITest(t)
	wantProblem(t, a.send("POST", setupPath, setupBody(t, "ABCDE", "anna", testPassword)), 403, "wrong-code")
	code := a.code(t)
	wantProblem(t, a.send("POST", setupPath, setupBody(t, "ABCDE", "anna", testPassword)), 403, "wrong-code")
	wantProblem(t, a.send("POST", setupPath, "{}"), 403, "wrong-code")
	wantProblem(t, a.send("POST", setupPath, setupBody(t, code, "an na", testPassword)), 422, "bad-username")
	wantProblem(t, a.send("POST", setupPath, setupBody(t, code, "anna", "short")), 422, "bad-password")
	w := a.send("POST", setupPath, setupBody(t, code, "anna", testPassword), "Content-Type", "application/json; charset=utf-8")

	if w.Code != http.StatusCreated || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("setup = %d, headers %v, want 201 and JSON that is not kept", w.Code, w.Header())
	}

	var got map[string]string
	storeOK(t, json.Unmarshal(w.Body.Bytes(), &got))
	var id string
	storeOK(t, a.db.QueryRow("SELECT id FROM users").Scan(&id))
	storeWant(t, got, map[string]string{"id": id, "username": "anna", "role": "owner"})

	// Afterwards every body gets the same answer, also one that cannot be read.
	for _, body := range []string{setupBody(t, code, "eve", testPassword), "nonsense", ""} {
		wantProblem(t, a.send("POST", setupPath, body), 409, "setup-done")
	}

	storeWant(t, a.owners(t), "anna owner")
	log := a.log.String()

	if strings.Count(log, "owner account created") != 1 || strings.Contains(log, "anna") || strings.Contains(log, code) || strings.Contains(log, testPassword) {
		t.Errorf("log = %s\nwant one line about the account, without name, code and password", log)
	}
}

func TestSetupBodies(t *testing.T) {
	a := newAPITest(t)
	good := setupBody(t, a.code(t), "anna", testPassword)

	for name, body := range map[string]string{
		"empty": "", "nothing": " null ", "cut off": good[:len(good)-1], "a list": "[" + good + "]", "text": `"x"`, "a number as name": `{"username": 5}`,
		"an unknown field": `{"kode": "x"}`, "two objects": good + good, "rubbish after it": good + "x", "not UTF-8": strings.Replace(good, "anna", "ann\xff", 1),
	} {
		if w := a.send("POST", setupPath, body); w.Code != 400 {
			t.Errorf("%s: %d, want 400", name, w.Code)
		} else {
			wantProblem(t, w, 400, "bad-request")
		}
	}

	// Another website can send a form without asking, but not JSON. The browser asks first, and gets 405.
	for _, media := range []string{"", "text/plain", "application/x-www-form-urlencoded", "application/jsonp", "application/json; ="} {
		wantProblem(t, a.send("POST", setupPath, good, "Content-Type", media), 415, "not-json")
	}

	// 16 KB is 16,384 bytes. Spaces after the object are fine.
	wantProblem(t, a.send("POST", setupPath, good+strings.Repeat(" ", 16385-len(good))), 413, "too-large")
	storeWant(t, a.owners(t), "")
	storeWant(t, a.send("POST", setupPath, good+strings.Repeat(" ", 16384-len(good))).Code, http.StatusCreated)
}

// TestSetupBroken breaks the database. The answer says nothing about it, and the log has no secret.
func TestSetupBroken(t *testing.T) {
	a := newAPITest(t)
	code := a.code(t)
	catalogExec(t, a.db, "CREATE TRIGGER broken BEFORE INSERT ON users BEGIN SELECT RAISE(ABORT, 'disk on fire'); END")
	w := a.send("POST", setupPath, setupBody(t, code, "anna", testPassword))
	text := w.Body.String()
	wantProblem(t, w, 500, "internal")

	if log := a.log.String(); strings.Contains(text, "fire") || !strings.Contains(log, "disk on fire") || strings.Contains(log, "anna") ||
		strings.Contains(log, code) || strings.Contains(log, testPassword) {
		t.Errorf("answer = %s, log = %s, want the reason only in the log, without secrets", text, log)
	}

	storeWant(t, a.owners(t), "")
	catalogExec(t, a.db, "DROP TRIGGER broken")
	storeWant(t, a.send("POST", setupPath, setupBody(t, code, "anna", testPassword)).Code, http.StatusCreated)
}

func TestProxyRule(t *testing.T) {
	a := newAPITest(t, "172.18.0.0/16", "fd00::1/128", "fe80::/64")
	refused := func(path string, headers ...string) {
		t.Helper()
		detail := wantProblem(t, a.send("POST", path, "{}", headers...), 403, "proxy-not-trusted")

		if !strings.Contains(detail, "server.trusted_proxies") {
			t.Errorf("detail = %q, want the name of the setting", detail)
		}
	}
	passed := func(headers ...string) {
		t.Helper()
		wantProblem(t, a.send("POST", setupPath, "{}", headers...), 403, "wrong-code")
	}

	for _, header := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Proto", "X-Forwarded-Host", "X-Real-IP"} {
		refused(setupPath, header, "10.0.0.1")
		refused(setupPath, header, "")
		refused("/api/v1/books", header, "10.0.0.1")
		passed("from", "172.18.0.5:1234", header, "10.0.0.1")
	}

	passed()
	passed("from", "[fd00::1]:1234", "X-Forwarded-For", "10.0.0.1")
	// A server that listens on all addresses sees IPv4 like this.
	passed("from", "[::ffff:172.18.0.5]:1234", "X-Forwarded-For", "10.0.0.1")
	// An address of the network card itself has the name of the card behind it.
	passed("from", "[fe80::1%eth0]:1234", "X-Forwarded-For", "10.0.0.1")
	refused(setupPath, "from", "172.19.0.5:1234", "X-Forwarded-For", "172.18.0.5")
	refused(setupPath, "from", "[fd00::2]:1234", "X-Forwarded-For", "10.0.0.1")
	refused(setupPath, "from", "nonsense", "X-Forwarded-For", "10.0.0.1")
	// The page and the health answers are open to everybody anyway.
	storeWant(t, a.send("GET", "/healthz", "", "X-Forwarded-For", "10.0.0.1").Code, http.StatusOK)
	storeWant(t, a.send("GET", "/", "", "X-Forwarded-For", "10.0.0.1").Code, http.StatusOK)
}

// TestProxyRuleLog: the owner learns the address to write in the settings, and a stranger cannot fill the log.
func TestProxyRuleLog(t *testing.T) {
	db, _ := storeTestDB(t, testDir(t))
	defer db.Close()

	synctest.Test(t, func(t *testing.T) {
		log := &lockedBuffer{}
		server := api.New(api.Options{DB: db, Accounts: &account.Service{}, Pages: http.NotFoundHandler(), Logger: slog.New(slog.NewJSONHandler(log, nil))})
		handler := server.Handler()
		send := func() {
			r := httptest.NewRequest("GET", "/api/v1/books", nil)
			r.RemoteAddr = "172.18.0.9:1234"
			r.Header.Set("X-Forwarded-For", "secret-visitor")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			_, err := io.Copy(io.Discard, w.Body)
			storeOK(t, err)
		}
		count := func() int { return strings.Count(log.String(), "trusted_proxies") }

		for range 50 {
			send()
		}

		storeWant(t, count(), 1)

		if text := log.String(); !strings.Contains(text, `"address":"172.18.0.9"`) || strings.Contains(text, "secret-visitor") {
			t.Errorf("log = %s, want the address of the proxy and no header", text)
		}

		time.Sleep(59 * time.Second)
		send()
		storeWant(t, count(), 1)
		time.Sleep(time.Second)
		send()
		send()
		storeWant(t, count(), 2)
	})
}

// TestSetupManyAtOnce: whoever comes second hears that there is an account, and not that something is broken.
func TestSetupManyAtOnce(t *testing.T) {
	a := newAPITest(t)
	body := setupBody(t, a.code(t), "anna", testPassword)
	codes := make(chan int, 4)

	for range cap(codes) {
		go func() { codes <- a.send("POST", setupPath, body).Code }()
	}

	var got []int

	for range cap(codes) {
		got = append(got, <-codes)
	}

	slices.Sort(got)
	storeWant(t, got, []int{201, 409, 409, 409})
}

// TestSignInCheckBroken: without its database, the server cannot know who may come in, so nobody may.
func TestSignInCheckBroken(t *testing.T) {
	a := newAPITest(t)
	a.db.Close()

	for _, request := range [][2]string{{"GET", "/api/v1/books"}, {"POST", setupPath}} {
		wantProblem(t, a.send(request[0], request[1], "{}"), 500, "internal")
	}

	storeWant(t, strings.Count(a.log.String(), "database is closed"), 2)
}
