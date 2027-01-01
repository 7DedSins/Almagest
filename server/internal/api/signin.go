package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/7DedSins/Almagest/server/internal/account"
	"github.com/7DedSins/Almagest/server/internal/store"
)

type userJSON struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Role     string `json:"role"`
}

func describeUser(user store.User) userJSON {
	return userJSON{ID: user.ID, Username: user.Username, Email: user.Email, Role: user.Role}
}

const kindAPIKey = "api_key"

type credentialJSON struct {
	Rights     []string   `json:"rights"`
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	Label      string     `json:"label"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	ExpiresAt  *time.Time `json:"expiresAt"`
}

func describeCredential(c store.Credential) credentialJSON {
	kind := c.Kind
	// Fields splits "look read" into two rights. Start with an empty slice so a credential with no rights gets [] in JSON.
	rights := []string{}

	if c.Scopes != "" {
		kind = kindAPIKey
		rights = strings.Fields(c.Scopes)
	}

	return credentialJSON{ID: c.ID, Kind: kind, Rights: rights, Label: c.Label, CreatedAt: c.CreatedAt, LastUsedAt: optionalTime(c.LastUsedAt), ExpiresAt: optionalTime(c.ExpiresAt)}
}

// optionalTime gives nil for the zero time. In JSON that is null and not the year 1.
func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}

	return &t
}

type signInJSON struct {
	User       userJSON       `json:"user"`
	Credential credentialJSON `json:"credential"`
}

// login is POST /api/v1/auth/login, for browsers. The secret goes into a cookie that scripts cannot read, and not into the answer.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	secret, answer, ok := s.signIn(w, r, store.KindSession)

	if !ok {
		return
	}

	// The browser forgets the cookie of its last session now, so that session would stay in the list of devices for 30 days.
	s.endOldSession(r)
	s.setCookie(w, r, secret, int(store.SessionMax/time.Second))
	writeJSON(w, http.StatusOK, "application/json", answer)
}

// newToken is POST /api/v1/auth/token, for apps. The token is shown this one time.
func (s *Server) newToken(w http.ResponseWriter, r *http.Request) {
	secret, answer, ok := s.signIn(w, r, store.KindAppToken)

	if !ok {
		return
	}

	// A struct inside without a name gives its fields to the outer one, so the JSON is flat.
	writeJSON(w, http.StatusCreated, "application/json", struct {
		Token string `json:"token"`
		signInJSON
	}{secret, answer})
}

// signIn is the common part of both. When it is not possible, it answers itself and ok is false.
func (s *Server) signIn(w http.ResponseWriter, r *http.Request, kind string) (secret string, answer signInJSON, ok bool) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Label    string `json:"label"`
	}

	if !readJSON(w, r, &body) {
		return "", signInJSON{}, false
	}

	done := s.beginTry(w, r, body.Username)

	if done == nil {
		return "", signInJSON{}, false
	}

	secret, user, credential, err := s.options.Accounts.SignIn(r.Context(), body.Username, body.Password, kind, body.Label)
	// A bad label is found before the password is looked at, so it is not a wrong try.
	done(err == nil || errors.Is(err, account.ErrLabel))

	switch {
	case err == nil:
		s.options.Logger.Info("signed in", "kind", kind)
		return secret, signInJSON{User: describeUser(user), Credential: describeCredential(credential)}, true
	case errors.Is(err, account.ErrWrongPassword):
		writeProblem(w, wrongPassword)
	case errors.Is(err, account.ErrLabel):
		writeProblem(w, badLabel)
	default:
		s.fail(w, r, "sign-in failed", err)
	}

	return "", signInJSON{}, false
}

// endOldSession ends the session of the cookie that came with a new sign-in, if there is one.
func (s *Server) endOldSession(r *http.Request) {
	cookie, err := r.Cookie(sessionCookie)

	if err != nil {
		return
	}

	user, credential, err := s.options.Accounts.Use(r.Context(), cookie.Value)

	if err == nil && credential.Kind == store.KindSession {
		err = s.options.Accounts.End(r.Context(), user.ID, credential.ID)
	}

	// The new sign-in is good in any case. An old session that stays can still be ended in the list of devices.
	if err != nil && !errors.Is(err, store.ErrNoCredential) && !errors.Is(err, store.ErrNotFound) {
		s.options.Logger.Error("the old session of a browser was not ended", "error", err)
	}
}

// setCookie gives the browser its session. A maxAge of -1 removes the cookie.
func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, secret string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:   sessionCookie,
		Value:  secret,
		Path:   "/",
		MaxAge: maxAge,
		// No script can read it, and the browser does not send it when another website asks.
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		// With Secure, the browser never sends it over plain HTTP. At home without HTTPS, it would then never send it at all.
		Secure: s.isHTTPS(r),
	})
}

// logout is POST /api/v1/auth/logout. It ends the sign-in that the request came with.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	err := s.options.Accounts.End(r.Context(), c.user.ID, c.credential.ID)

	// Not found means that another request was faster. It is ended, and that was the wish.
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.fail(w, r, "sign-out failed", err)
		return
	}

	if c.credential.Kind == store.KindSession {
		s.setCookie(w, r, "", -1)
	}

	s.options.Logger.Info("sign-in ended")
	w.WriteHeader(http.StatusNoContent)
}

// me is GET /api/v1/auth/me. An app can ask it whether its token still works.
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	writeJSON(w, http.StatusOK, "application/json", signInJSON{User: describeUser(c.user), Credential: describeCredential(c.credential)})
}

// changeEmail is PATCH /api/v1/auth/me. An empty string clears the address.
func (s *Server) changeEmail(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email *string `json:"email"`
	}

	if !readJSON(w, r, &body) {
		return
	}

	if body.Email == nil {
		writeProblem(w, badEmail)
		return
	}

	c := callerOf(r)
	user, err := s.options.Accounts.SetEmail(r.Context(), c.user.ID, *body.Email)

	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, "application/json", signInJSON{User: describeUser(user), Credential: describeCredential(c.credential)})
	case errors.Is(err, account.ErrEmail):
		writeProblem(w, badEmail)
	case errors.Is(err, store.ErrNotFound):
		writeProblem(w, notFound)
	default:
		s.fail(w, r, "email change failed", err)
	}
}

// changePassword is POST /api/v1/auth/password.
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}

	if !readJSON(w, r, &body) {
		return
	}

	c := callerOf(r)
	// Whoever finds an open browser could guess the old password here, so the same limits count.
	done := s.beginTry(w, r, c.user.Username)

	if done == nil {
		return
	}

	err := s.options.Accounts.ChangePassword(r.Context(), c.user, c.credential.ID, body.OldPassword, body.NewPassword)
	// The new password is looked at only when the old one was right.
	done(err == nil || errors.Is(err, account.ErrPassword))

	switch {
	case err == nil:
		s.options.Logger.Info("password changed")
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, account.ErrWrongPassword):
		writeProblem(w, wrongPassword)
	case errors.Is(err, account.ErrPassword):
		writeProblem(w, badPassword)
	default:
		s.fail(w, r, "password change failed", err)
	}
}

// listCredentials is GET /api/v1/credentials: working sign-ins and expired API keys.
func (s *Server) listCredentials(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	credentials, err := s.options.Accounts.Credentials(r.Context(), c.user.ID)

	if err != nil {
		s.fail(w, r, "list of sign-ins failed", err)
		return
	}

	type item struct {
		credentialJSON
		Current bool `json:"current"`
	}

	// make gives an empty list, which is [] in JSON. A nil list would be null.
	items := make([]item, 0, len(credentials))

	for _, credential := range credentials {
		items = append(items, item{describeCredential(credential), credential.ID == c.credential.ID})
	}

	writeJSON(w, http.StatusOK, "application/json", map[string]any{"items": items})
}

// createCredential makes a scan token, app password or API key.
func (s *Server) createCredential(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind  string `json:"kind"`
		Label string `json:"label"`
		// RawMessage is nil for an absent field and contains "null" for an explicit null.
		Rights        json.RawMessage `json:"rights"`
		ExpiresInDays json.RawMessage `json:"expiresInDays"`
	}

	if !readJSON(w, r, &body) {
		return
	}

	c := callerOf(r)

	if body.Kind != kindAPIKey {
		if body.Rights != nil {
			writeProblem(w, badRights)
			return
		}

		if body.ExpiresInDays != nil {
			writeProblem(w, badExpiry)
			return
		}
	}

	var secret, name string
	var credential store.Credential
	var err error

	switch body.Kind {
	case kindAPIKey:
		scopes, days, ok := keyOptions(w, body.Rights, body.ExpiresInDays)

		if !ok {
			return
		}

		if slices.Contains(strings.Fields(scopes), store.RightScan) && !c.may(Owner) {
			writeProblem(w, notAllowed)
			return
		}

		name = "API key"
		secret, credential, err = s.options.Accounts.NewAPIKey(r.Context(), c.user, body.Label, scopes, days)
	case store.KindScanToken:
		if !c.may(Owner) {
			writeProblem(w, notAllowed)
			return
		}

		name = "scan token"
		secret, credential, err = s.options.Accounts.NewScanToken(r.Context(), c.user, body.Label)
	case store.KindAppPassword:
		name = "app password"
		secret, credential, err = s.options.Accounts.NewAppPassword(r.Context(), c.user, body.Label)
	default:
		writeProblem(w, badKind)
		return
	}

	switch {
	case err == nil:
		s.options.Logger.Info(name + " created")
		writeCreatedCredential(w, secret, credential)
	case errors.Is(err, account.ErrLabel):
		writeProblem(w, badLabel)
	default:
		s.fail(w, r, "making a "+name+" failed", err)
	}
}

// deleteCredential is DELETE /api/v1/credentials/{id}. It signs a device out, for example a lost phone.
func (s *Server) deleteCredential(w http.ResponseWriter, r *http.Request) {
	err := s.options.Accounts.End(r.Context(), callerOf(r).user.ID, r.PathValue("id"))

	switch {
	case err == nil:
		s.options.Logger.Info("sign-in ended")
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, store.ErrNotFound):
		writeProblem(w, notFound)
	default:
		s.fail(w, r, "ending a sign-in failed", err)
	}
}

// keyOptions reads the rights and expiry fields used only for API keys.
func keyOptions(w http.ResponseWriter, rawRights, rawExpiry json.RawMessage) (string, int, bool) {
	var rights []string

	if err := json.Unmarshal(rawRights, &rights); err != nil || len(rights) == 0 {
		writeProblem(w, badRights)
		return "", 0, false
	}

	for _, right := range rights {
		if right != store.RightLook && right != store.RightRead && right != store.RightScan {
			writeProblem(w, badRights)
			return "", 0, false
		}
	}

	// ["scan", "look", "scan"] becomes "look scan", in this order with each right once.
	ordered := make([]string, 0, 3)

	for _, right := range []string{store.RightLook, store.RightRead, store.RightScan} {
		if slices.Contains(rights, right) {
			ordered = append(ordered, right)
		}
	}

	var expiry *int

	if rawExpiry != nil {
		if err := json.Unmarshal(rawExpiry, &expiry); err != nil {
			writeProblem(w, badExpiry)
			return "", 0, false
		}
	}

	days := 0

	if expiry != nil {
		days = *expiry

		if days != 30 && days != 90 && days != 365 {
			writeProblem(w, badExpiry)
			return "", 0, false
		}
	}

	return strings.Join(ordered, " "), days, true
}

// renewCredential is POST /api/v1/credentials/{id}/renew.
func (s *Server) renewCredential(w http.ResponseWriter, r *http.Request) {
	secret, credential, err := s.options.Accounts.RenewAPIKey(r.Context(), callerOf(r).user.ID, r.PathValue("id"))

	switch {
	case err == nil:
		writeCreatedCredential(w, secret, credential)
	case errors.Is(err, store.ErrNotFound):
		writeProblem(w, notFound)
	default:
		s.fail(w, r, "renewing an API key failed", err)
	}
}

func writeCreatedCredential(w http.ResponseWriter, secret string, credential store.Credential) {
	writeJSON(w, http.StatusCreated, "application/json", struct {
		Token      string         `json:"token"`
		Credential credentialJSON `json:"credential"`
	}{secret, describeCredential(credential)})
}
