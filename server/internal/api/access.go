package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/store"
)

const (
	sessionCookie = "almagest_session"
	// Another website can make a browser send a form with the cookie of its visitor. It cannot add a header of its own, so every change needs this one.
	// The value does not matter.
	csrfHeader = "X-Almagest-CSRF"
)

// caller is who sent a request, and with which sign-in.
type caller struct {
	user       store.User
	credential store.Credential
}

// callerKey is the name of the caller in a request's context. A type of our own cannot be mixed up with a key of another package.
type callerKey struct{}

// callerOf gives the caller to a handler. Only addresses that are not Public have one.
func callerOf(r *http.Request) caller {
	return r.Context().Value(callerKey{}).(caller)
}

// may says whether this caller may use a line of the table. A scan token lies in the settings of another program, so it can scan and nothing else.
func (c caller) may(access Access) bool {
	switch c.credential.Kind {
	case store.KindScanToken:
		return access == Scan
	case store.KindSession, store.KindAppToken:
		if c.credential.Kind == store.KindAppToken && c.credential.Scopes != "" {
			rights := strings.Fields(c.credential.Scopes)
			canRead := slices.Contains(rights, store.RightRead)

			switch access {
			case Look:
				return canRead || slices.Contains(rights, store.RightLook)
			case Read:
				return canRead
			case Scan:
				return c.user.Role == "owner" && slices.Contains(rights, store.RightScan)
			default:
				return false
			}
		}

		return access == Look || access == Read || access == SignedIn || (access == Owner || access == Scan) && c.user.Role == "owner"
	default:
		return false
	}
}

// guard puts the check for one line of the table in front of its handler.
func (s *Server) guard(route Route) http.HandlerFunc {
	switch route.Access {
	case Public:
		return route.Handler
	case AppPassword:
		return s.withAppPassword(route.Handler)
	case SignedIn, Owner, Scan, Look, Read:
		return s.signedIn(func(w http.ResponseWriter, r *http.Request) {
			if !callerOf(r).may(route.Access) {
				writeProblem(w, notAllowed)
				return
			}

			route.Handler(w, r)
		})
	default:
		return s.signedIn(unknownAddress)
	}
}

// signedIn lets everybody pass who has a sign-in that works, of any kind. The next handler finds out what they may do.
func (s *Server) signedIn(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, fromCookie, err := s.checkSignIn(r)

		if errors.Is(err, store.ErrNoCredential) {
			s.noSignIn(w, r)
			return
		}

		if err != nil {
			s.fail(w, r, "sign-in check failed", err)
			return
		}

		if fromCookie && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get(csrfHeader) == "" {
			writeProblem(w, csrfNeeded)
			return
		}

		ctx := context.WithValue(r.Context(), callerKey{}, c)
		next(w, r.WithContext(ctx))
	}
}

// checkSignIn finds who is signed in and where the sign-in came from.
func (s *Server) checkSignIn(r *http.Request) (caller, bool, error) {
	secret, fromCookie := requestSecret(r)
	user, credential, err := s.options.Accounts.Use(r.Context(), secret)

	// A cookie holds a session and the header holds a token. Mixing them could get around the CSRF check.
	if err == nil && (credential.Kind == store.KindAppPassword || fromCookie != (credential.Kind == store.KindSession)) {
		err = store.ErrNoCredential
	}

	return caller{user, credential}, fromCookie, err
}

// requestSecret gives the token from "Authorization: Bearer alm_app_...", or else the value of the cookie. Without both it gives "", which no sign-in has.
func requestSecret(r *http.Request) (secret string, fromCookie bool) {
	// With this header the cookie does not count, also when the header is wrong. An app must not become somebody else by accident.
	if _, found := r.Header["Authorization"]; found {
		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")

		if !strings.EqualFold(scheme, "Bearer") {
			return "", false
		}

		return token, false
	}

	cookie, err := r.Cookie(sessionCookie)

	if err != nil {
		return "", false
	}

	return cookie.Value, true
}

// unknownAddress answers for addresses that do not exist. Only people who are signed in hear it.
func unknownAddress(w http.ResponseWriter, _ *http.Request) {
	writeProblem(w, notFound)
}

// withAppPassword checks only HTTP Basic, so a browser session cannot open an OPDS feed.
func (s *Server) withAppPassword(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		const challenge = `Basic realm="Almagest", charset="UTF-8"`
		username, password, ok := r.BasicAuth()

		if !ok {
			s.signInChallenge(w, r, challenge)
			return
		}

		if s.appPasswordPaused(w, r, username) {
			return
		}

		user, credential, err := s.options.Accounts.UseAppPassword(r.Context(), username, password)

		if errors.Is(err, store.ErrNoCredential) {
			s.countWrongAppPassword(r, username)
			s.signInChallenge(w, r, challenge)
			return
		}

		if err != nil {
			s.fail(w, r, "app password check failed", err)
			return
		}

		ctx := context.WithValue(r.Context(), callerKey{}, caller{user, credential})
		next(w, r.WithContext(ctx))
	}
}
