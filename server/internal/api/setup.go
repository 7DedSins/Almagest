package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"unicode/utf8"

	"github.com/7DedSins/Almagest/server/internal/account"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// maxJSON is 16,384 bytes, far more than any request in the API needs.
const maxJSON = 16 * 1024

// setup is POST /api/v1/auth/setup. It makes the owner account with a code from the command "almagest setup".
func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	needed, err := s.options.Accounts.SetupNeeded(r.Context())

	if err != nil {
		s.fail(w, r, "setup failed", err)
		return
	}

	if !needed {
		writeProblem(w, setupDone)
		return
	}

	var body struct {
		Code     string `json:"code"`
		Username string `json:"username"`
		Password string `json:"password"`
	}

	if !readJSON(w, r, &body) {
		return
	}

	user, err := s.options.Accounts.CreateOwner(r.Context(), body.Code, body.Username, body.Password)

	switch {
	case err == nil:
		// The log does not say who. The name of an account is half of what a stranger needs.
		s.options.Logger.Info("owner account created")
		writeJSON(w, http.StatusCreated, "application/json", describeUser(user))
	case errors.Is(err, store.ErrOwnerExists):
		// Somebody else was faster in the last second.
		writeProblem(w, setupDone)
	case errors.Is(err, store.ErrNoSetupCode):
		writeProblem(w, wrongCode)
	case errors.Is(err, account.ErrUsername):
		writeProblem(w, badUsername)
	case errors.Is(err, account.ErrPassword):
		writeProblem(w, badPassword)
	default:
		s.fail(w, r, "setup failed", err)
	}
}

// readJSON reads the body into target, which is a pointer to a struct. When that is not possible, it answers itself and gives false.
func readJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	// "application/json; charset=utf-8" gives "application/json". A form on another website cannot send this type by itself.
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))

	if err != nil || mediaType != "application/json" {
		writeProblem(w, notJSON)
		return false
	}

	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSON))
	var tooMuch *http.MaxBytesError

	if errors.As(err, &tooMuch) {
		writeProblem(w, tooLarge)
		return false
	}

	// Go replaces bytes that are not UTF-8 by a question mark sign. Two different passwords would then be the same.
	// Decode reads one object and ignores what follows. Valid looks at everything.
	// The word null is good JSON for "nothing", and Decode would take it.
	if err != nil || !utf8.Valid(data) || !json.Valid(data) || string(bytes.TrimSpace(data)) == "null" {
		writeProblem(w, badRequest)
		return false
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	// A misspelled field is an error and not an empty value.
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(target); err != nil {
		writeProblem(w, badRequest)
		return false
	}

	return true
}
