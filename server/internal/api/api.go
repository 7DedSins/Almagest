// Package api answers everything that programs ask: the API under /api and the health checks.
package api

import (
	"database/sql"
	"log/slog"
	"net/http"
	"net/netip"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/7DedSins/Almagest/server/internal/account"
	"github.com/7DedSins/Almagest/server/internal/blobs"
	"github.com/7DedSins/Almagest/server/internal/events"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/store"
	"github.com/7DedSins/Almagest/server/internal/version"
)

// Access says who may use an address. The zero value is Refused, so a line in the table that forgets it is closed and not open.
type Access int

const (
	Refused Access = iota
	// Public is open to everybody without sign-in. Keep this list short.
	Public
	// SignedIn is for every person with an account, in a browser or an app.
	SignedIn
	// Owner is for the owner of the server.
	Owner
	// Scan is for the owner, and for programs with a scan token.
	Scan
	// AppPassword is for e-reader apps that use HTTP Basic.
	AppPassword
	// Look lets an API key browse the library.
	Look
	// Read lets an API key open books and save reading state.
	Read
)

func (a Access) open() bool {
	return a >= Public && a <= Read
}

// Route is one line in the table of addresses, for example POST /api/v1/auth/setup.
type Route struct {
	Method, Path string
	Access       Access
	Handler      http.HandlerFunc
}

// Options is what the server needs. TrustedProxies and Now may be left empty.
type Options struct {
	DB       *sql.DB
	Accounts *account.Service
	Catalog  *store.Catalog
	Copies   *blobs.Cache
	// Libraries adds, changes and scans them.
	Libraries *library.Service
	// Events is the same hub that Libraries has.
	Events *events.Hub
	// Stopping is closed when the program begins to stop. Open lines end then, and nobody has to wait for them. It can be nil.
	Stopping <-chan struct{}
	// DataDir is "/data". The covers are below it, in derived/covers.
	DataDir    string
	BackupKeep int
	// Pages is the web app. It gets addresses outside the table, /api and /opds.
	Pages          http.Handler
	TrustedProxies []netip.Prefix
	Logger         *slog.Logger
	// Now is nil, except in tests that need their own clock for the limits.
	Now func() time.Time
}

// Server holds what the handlers share.
type Server struct {
	options            Options
	limiter            *limiter
	appPasswordLimiter *limiter
	// Four slots limit the number of parts held in memory at once. The hardened Compose file gives the server 512 MB.
	partSlots chan struct{}

	// lastProxyWarn is the time of the last warning about a proxy. Requests run side by side, so the mutex guards it.
	proxyWarnMu   sync.Mutex
	lastProxyWarn time.Time

	// lines is how many apps listen to the events now. catalogMu guards the last look at the catalog, which all lines share.
	lines       atomic.Int32
	catalogMu   sync.Mutex
	fingerprint string
	comparedAt  time.Time
}

// New makes the server. It answers nothing until its Handler gets requests.
func New(options Options) *Server {
	if options.Now == nil {
		options.Now = time.Now
	}

	return &Server{options: options, limiter: newLimiter(), appPasswordLimiter: newLimiter(), partSlots: make(chan struct{}, 4)}
}

// Routes is the whole table. Everything that is not in it is closed, except the pages of the web app.
func (s *Server) Routes() []Route {
	// readyz(DB) runs now and returns the function that will see this database. The handlers run later, on a request.
	return []Route{
		{"GET", "/healthz", Public, healthz},
		{"GET", "/readyz", Public, readyz(s.options.DB)},
		{"POST", "/api/v1/auth/setup", Public, s.setup},
		{"POST", "/api/v1/auth/login", Public, s.login},
		{"POST", "/api/v1/auth/token", Public, s.newToken},
		{"POST", "/api/v1/auth/logout", SignedIn, s.logout},
		{"GET", "/api/v1/auth/me", Look, s.me},
		{"PATCH", "/api/v1/auth/me", SignedIn, s.changeEmail},
		{"POST", "/api/v1/auth/password", SignedIn, s.changePassword},
		{"GET", "/api/v1/credentials", SignedIn, s.listCredentials},
		{"POST", "/api/v1/credentials", SignedIn, s.createCredential},
		{"DELETE", "/api/v1/credentials/{id}", SignedIn, s.deleteCredential},
		{"POST", "/api/v1/credentials/{id}/renew", SignedIn, s.renewCredential},
		{"GET", "/api/v1/server", Owner, s.serverInfo},
		{"GET", "/api/v1/problems", Owner, s.problems},
		{"GET", "/api/v1/storage", Owner, s.storage},
		{"DELETE", "/api/v1/storage/copies", Owner, s.clearCopies},
		{"GET", "/api/v1/backups", Owner, s.backups},
		{"POST", "/api/v1/backups", Owner, s.makeBackup},
		{"GET", "/api/v1/users", Owner, s.listUsers},
		{"POST", "/api/v1/users", Owner, s.addReader},
		{"PATCH", "/api/v1/users/{id}", Owner, s.editReader},
		{"POST", "/api/v1/users/{id}/password", Owner, s.newReaderPassword},
		{"DELETE", "/api/v1/users/{id}", Owner, s.deleteReader},
		{"GET", "/api/v1/home", Read, s.home},
		{"GET", "/api/v1/libraries", Look, s.libraries},
		{"GET", "/api/v1/libraries/{id}", Look, s.library},
		{"POST", "/api/v1/folders", Owner, s.folders},
		{"POST", "/api/v1/libraries", Owner, s.addLibrary},
		{"PATCH", "/api/v1/libraries/{id}", Owner, s.renameLibrary},
		{"DELETE", "/api/v1/libraries/{id}", Owner, s.removeLibrary},
		{"POST", "/api/v1/scans", Scan, s.startScan},
		{"GET", "/api/v1/scans", Owner, s.scans},
		{"GET", "/api/v1/events", Look, s.eventLine},
		{"DELETE", "/api/v1/scans/running", Owner, s.stopScan},
		{"GET", "/api/v1/books", Look, s.books},
		{"GET", "/api/v1/shelf", Look, s.shelf},
		{"GET", "/api/v1/books/{id}", Look, s.book},
		{"PATCH", "/api/v1/books/{id}", Owner, s.editBook},
		{"GET", "/api/v1/books/{id}/state", Read, s.getBookState},
		{"PUT", "/api/v1/books/{id}/state", Read, s.saveBookState},
		{"GET", "/api/v1/editions/{id}/progress", Read, s.getProgress},
		{"PUT", "/api/v1/editions/{id}/progress", Read, s.saveProgress},
		{"GET", "/api/v1/files/{id}/copy", Read, s.getCopy},
		{"POST", "/api/v1/files/{id}/copy", Read, s.startCopy},
		{"GET", "/api/v1/files/{id}/download", Read, s.download},
		{"GET", "/api/v1/files/{id}/parts", Read, s.getParts},
		{"GET", "/api/v1/files/{id}/parts/{version}/{number}", Read, s.getParts},
		{"GET", "/api/v1/authors", Look, s.groups((*store.Catalog).Authors)},
		{"GET", "/api/v1/series", Look, s.groups((*store.Catalog).SeriesList)},
		{"POST", "/api/v1/search", Look, s.search},
		{"GET", "/api/v1/covers/{key}/{file}", Look, s.cover},
		{"GET", "/api/v1/openapi.yaml", Look, s.openapi},
		{"GET", opdsRoot + "catalog", AppPassword, s.opdsCatalog},
		{"GET", opdsRoot + "new", AppPassword, s.opdsBooks("new")},
		{"GET", opdsRoot + "letters", AppPassword, s.opdsLetters},
		{"GET", opdsRoot + "books", AppPassword, s.opdsBooks("books")},
		{"GET", opdsRoot + "authors", AppPassword, s.opdsGroups("authors")},
		{"GET", opdsRoot + "authors/{id}", AppPassword, s.opdsBooks("authors")},
		{"GET", opdsRoot + "series", AppPassword, s.opdsGroups("series")},
		{"GET", opdsRoot + "series/{id}", AppPassword, s.opdsBooks("series")},
		{"GET", opdsRoot + "libraries", AppPassword, s.opdsLibraries},
		{"GET", opdsRoot + "libraries/{id}", AppPassword, s.opdsBooks("libraries")},
		{"GET", opdsRoot + "download/{id}", AppPassword, s.download},
		{"GET", opdsRoot + "covers/{key}/{file}", AppPassword, s.cover},
	}
}

// serverInfo returns the build version and current security counts.
func (s *Server) serverInfo(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	signIns, apiKeys, apiKeysWithoutEnd, err := s.options.Accounts.SecurityCounts(r.Context())

	if err != nil {
		s.fail(w, r, "security counts failed", err)
		return
	}

	now := s.options.Now()
	writeJSON(w, http.StatusOK, "application/json", map[string]any{
		"version":           version.Version,
		"commit":            version.Commit,
		"https":             s.isHTTPS(r),
		"trustedProxies":    len(s.options.TrustedProxies),
		"signIns":           signIns,
		"apiKeys":           apiKeys,
		"apiKeysWithoutEnd": apiKeysWithoutEnd,
		"refusedSignIns":    s.limiter.wrongTries(now) + s.appPasswordLimiter.wrongTries(now),
	})
}

// Handler answers with the table above.
func (s *Server) Handler() http.Handler {
	return s.HandlerFor(s.Routes())
}

// HandlerFor answers with any table. Tests use their own small ones.
func (s *Server) HandlerFor(routes []Route) http.Handler {
	// The addresses go on our own mux so it serves only our routes.
	// Importing net/http/pprof adds /debug/pprof/ to the shared mux.
	mux := http.NewServeMux()
	// methods has the methods of each path, for example "/healthz": ["GET", "HEAD"].
	methods := make(map[string][]string)
	public := make(map[string]bool)
	appPassword := make(map[string]bool)

	for _, route := range routes {
		mux.HandleFunc(route.Method+" "+route.Path, s.guard(route))

		if route.Access == Public {
			public[route.Path] = true
		}

		if route.Access == AppPassword {
			appPassword[route.Path] = true
		}

		// A line that is closed for everybody must not show up in the Allow header.
		if !route.Access.open() {
			continue
		}

		methods[route.Path] = append(methods[route.Path], route.Method)

		// The mux sends HEAD to the handler for GET.
		if route.Method == "GET" {
			methods[route.Path] = append(methods[route.Path], "HEAD")
		}
	}

	for path, allowed := range methods {
		slices.Sort(allowed)
		allow := strings.Join(allowed, ", ")
		// A pattern without a method gets what is left. For GET /api/v1/auth/setup, the answer has "Allow: POST".
		wrongMethod := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Allow", allow)
			writeProblem(w, methodNotAllowed)
		}

		// A stranger must not find out that the address exists.
		if appPassword[path] {
			wrongMethod = s.withAppPassword(wrongMethod)
		} else if !public[path] {
			wrongMethod = s.signedIn(wrongMethod)
		}

		mux.HandleFunc(path, wrongMethod)
	}

	unknownOPDS := s.withAppPassword(unknownAddress)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// Everything else under /api comes here.
		if isAPI(r) {
			s.signedIn(unknownAddress)(w, r)
			return
		}

		if isOPDS(r) {
			unknownOPDS(w, r)
			return
		}

		s.options.Pages.ServeHTTP(w, r)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (isAPI(r) || isOPDS(r)) && !s.proxyAllowed(r) {
			writeProblem(w, proxyNotTrusted)
			return
		}

		// ServeMux redirects paths such as /opds//catalog before running any handler.
		escaped := strings.TrimSuffix(r.URL.EscapedPath(), "/")

		if isOPDS(r) && path.Clean(escaped) != escaped {
			unknownOPDS(w, r)
			return
		}

		mux.ServeHTTP(w, r)
	})
}

// isAPI is true for "/api" and "/api/v1/books", and false for "/apiary", which is a page.
// URL.Path is already decoded, so "/%61pi/v1/books" counts too.
func isAPI(r *http.Request) bool {
	return r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/")
}

// isOPDS is true for /opds and paths below it.
func isOPDS(r *http.Request) bool {
	return r.URL.Path == "/opds" || strings.HasPrefix(r.URL.Path, "/opds/")
}

// noSignIn refuses a request. The type of the problem tells an app whether to show its sign-in or how to make the first account.
func (s *Server) noSignIn(w http.ResponseWriter, r *http.Request) {
	s.signInChallenge(w, r, "Bearer")
}

// signInChallenge asks for a sign-in, or for setup if there is no account yet.
func (s *Server) signInChallenge(w http.ResponseWriter, r *http.Request, challenge string) {
	needed, err := s.options.Accounts.SetupNeeded(r.Context())

	if err != nil {
		s.fail(w, r, "sign-in check failed", err)
		return
	}

	w.Header().Set("WWW-Authenticate", challenge)

	if needed {
		writeProblem(w, setupNeeded)
		return
	}

	writeProblem(w, signInNeeded)
}

// fail is for errors that are not the fault of the caller. The reason goes to the log and not into the answer.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	// When the caller has gone away, the database gives an error too. That is not worth a line in the log.
	if r.Context().Err() == nil {
		s.options.Logger.Error(what, "error", err)
	}

	writeProblem(w, internalProblem)
}
