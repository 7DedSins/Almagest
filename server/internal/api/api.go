// Package api answers everything that programs ask: the API under /api and the health checks.
package api

import (
	"database/sql"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/7DedSins/Almagest/server/internal/account"
)

// Access says who may use an address. The zero value is Refused, so a line in the table that forgets it is closed and not open.
type Access int

const (
	Refused Access = iota
	// Public is open to everybody without sign-in. Keep this list short.
	Public
)

// Route is one line in the table of addresses, for example POST /api/v1/auth/setup.
type Route struct {
	Method, Path string
	Access       Access
	Handler      http.HandlerFunc
}

// Options is what the server needs. All fields but TrustedProxies must be set.
type Options struct {
	DB       *sql.DB
	Accounts *account.Service
	// Pages is the web app. It gets every address that is not in the table and not under /api.
	Pages          http.Handler
	TrustedProxies []netip.Prefix
	Logger         *slog.Logger
}

// Server holds what the handlers share.
type Server struct {
	options Options
	// lastProxyWarn is the time of the last warning about a proxy. Requests run side by side, so the mutex guards it.
	proxyWarnMu   sync.Mutex
	lastProxyWarn time.Time
}

func New(options Options) *Server {
	return &Server{options: options}
}

// Routes is the whole table. Everything that is not in it is closed, except the pages of the web app.
func (s *Server) Routes() []Route {
	// readyz(DB) runs now and returns the function that will see this database. The handlers run later, on a request.
	return []Route{
		{"GET", "/healthz", Public, healthz},
		{"GET", "/readyz", Public, readyz(s.options.DB)},
		{"POST", "/api/v1/auth/setup", Public, s.setup},
	}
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
	// methods has the methods of each path, for example "/healthz": ["GET", "HEAD"]. It is only for paths with a public line.
	methods := make(map[string][]string)

	for _, route := range routes {
		handler := s.noSignIn

		if route.Access == Public {
			handler = route.Handler
			methods[route.Path] = append(methods[route.Path], route.Method)

			// The mux sends HEAD to the handler for GET.
			if route.Method == "GET" {
				methods[route.Path] = append(methods[route.Path], "HEAD")
			}
		}

		mux.HandleFunc(route.Method+" "+route.Path, handler)
	}

	for path, allowed := range methods {
		slices.Sort(allowed)
		allow := strings.Join(allowed, ", ")
		// A pattern without a method gets what is left. For GET /api/v1/auth/setup, the answer has "Allow: POST".
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Allow", allow)
			writeProblem(w, methodNotAllowed)
		})
	}

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// Everything else under /api comes here. A stranger cannot find out which addresses exist, because all give the same answer.
		if isAPI(r) {
			s.noSignIn(w, r)
			return
		}

		s.options.Pages.ServeHTTP(w, r)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isAPI(r) && !s.proxyAllowed(r) {
			writeProblem(w, proxyNotTrusted)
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

// noSignIn refuses a request. The type of the problem tells an app whether to show its sign-in or how to make the first account.
func (s *Server) noSignIn(w http.ResponseWriter, r *http.Request) {
	needed, err := s.options.Accounts.SetupNeeded(r.Context())

	if err != nil {
		s.fail(w, r, "sign-in check failed", err)
		return
	}

	w.Header().Set("WWW-Authenticate", "Bearer")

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
