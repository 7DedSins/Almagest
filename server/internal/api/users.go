package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/7DedSins/Almagest/server/internal/account"
	"github.com/7DedSins/Almagest/server/internal/store"
)

type accountJSON struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"createdAt"`
	Blocked   bool      `json:"blocked"`
}

type newAccountJSON struct {
	User     accountJSON `json:"user"`
	Password string      `json:"password"`
}

func describeAccount(user store.Account) accountJSON {
	return accountJSON{ID: user.ID, Username: user.Username, Role: user.Role, CreatedAt: user.CreatedAt, Blocked: user.Blocked}
}

// listUsers is GET /api/v1/users.
func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.options.Accounts.Users(r.Context())

	if !s.usersOK(w, r, err) {
		return
	}

	// An empty slice made with make is [] in JSON.
	items := make([]accountJSON, 0, len(users))

	for _, user := range users {
		items = append(items, describeAccount(user))
	}

	writeJSON(w, http.StatusOK, "application/json", map[string]any{"items": items})
}

// addReader is POST /api/v1/users. The password stands in this one answer and nowhere else.
func (s *Server) addReader(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
	}

	if !readJSON(w, r, &body) {
		return
	}

	user, password, err := s.options.Accounts.AddReader(r.Context(), body.Username)

	if !s.usersOK(w, r, err) {
		return
	}

	s.options.Logger.Info("reader added")
	writeJSON(w, http.StatusCreated, "application/json", newAccountJSON{User: describeAccount(user), Password: password})
}

// editReader is PATCH /api/v1/users/{id}: it blocks a reader, or lets the reader in again.
func (s *Server) editReader(w http.ResponseWriter, r *http.Request) {
	var body struct {
		// A pointer tells "false" from a field that is not there.
		Blocked *bool `json:"blocked"`
	}

	if !readJSON(w, r, &body) {
		return
	}

	if body.Blocked == nil {
		writeProblem(w, badRequest)
		return
	}

	user, err := s.options.Accounts.SetBlocked(r.Context(), r.PathValue("id"), *body.Blocked)

	if !s.usersOK(w, r, err) {
		return
	}

	if user.Blocked {
		s.options.Logger.Info("reader blocked")
	} else {
		s.options.Logger.Info("reader unblocked")
	}

	writeJSON(w, http.StatusOK, "application/json", describeAccount(user))
}

// newReaderPassword is POST /api/v1/users/{id}/password. It needs no body, because the server makes the password.
func (s *Server) newReaderPassword(w http.ResponseWriter, r *http.Request) {
	user, password, err := s.options.Accounts.NewReaderPassword(r.Context(), r.PathValue("id"))

	if !s.usersOK(w, r, err) {
		return
	}

	s.options.Logger.Info("reader password reset")
	writeJSON(w, http.StatusOK, "application/json", newAccountJSON{User: describeAccount(user), Password: password})
}

// deleteReader is DELETE /api/v1/users/{id}. The places of the reader go too, so the reader must be blocked first.
func (s *Server) deleteReader(w http.ResponseWriter, r *http.Request) {
	err := s.options.Accounts.DeleteReader(r.Context(), r.PathValue("id"))

	if !s.usersOK(w, r, err) {
		return
	}

	s.options.Logger.Info("reader deleted")
	w.WriteHeader(http.StatusNoContent)
}

// usersOK gives true without an error. Otherwise it answers itself.
func (s *Server) usersOK(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, account.ErrUsername):
		writeProblem(w, badUsername)
	case errors.Is(err, store.ErrUsernameUsed):
		writeProblem(w, usernameUsed)
	case errors.Is(err, store.ErrNotFound):
		writeProblem(w, notFound)
	case errors.Is(err, store.ErrNotReader):
		writeProblem(w, notReader)
	case errors.Is(err, store.ErrNotBlocked):
		writeProblem(w, notBlocked)
	default:
		s.fail(w, r, "changing the accounts failed", err)
	}

	return false
}
