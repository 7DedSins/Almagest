package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// placeJSON is the schema Place of the API reference.
type placeJSON struct {
	Locator          json.RawMessage `json:"locator"`
	TotalProgression float64         `json:"totalProgression"`
	Version          int             `json:"version"`
	Device           string          `json:"device"`
	UpdatedAt        *time.Time      `json:"updatedAt"`
}

// describePlace uses null for the locator and time when no place has been saved.
func describePlace(place store.Place) placeJSON {
	out := placeJSON{TotalProgression: place.TotalProgression, Version: place.Version, Device: place.Device, UpdatedAt: optionalTime(place.UpdatedAt)}

	// A nil RawMessage is written as null. An empty one is no JSON at all.
	if place.Locator != "" {
		out.Locator = json.RawMessage(place.Locator)
	}

	return out
}

// getProgress reads the signed-in user's place in this edition.
func (s *Server) getProgress(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	place, err := s.options.Catalog.Place(r.Context(), callerOf(r).user.ID, r.PathValue("id"))

	if s.catalogOK(w, r, err) {
		writeJSON(w, http.StatusOK, "application/json", describePlace(place))
	}
}

// saveProgress saves the caller's place or sends the current place when the version differs.
func (s *Server) saveProgress(w http.ResponseWriter, r *http.Request) {
	// A pointer stays nil when the field is not there. 0 and "not sent" must not be the same.
	var input struct {
		Locator          json.RawMessage `json:"locator"`
		TotalProgression *float64        `json:"totalProgression"`
		BaseVersion      *int            `json:"baseVersion"`
	}

	if !readJSON(w, r, &input) {
		return
	}

	if input.Locator == nil || input.TotalProgression == nil || input.BaseVersion == nil {
		writeProblem(w, badRequest)
		return
	}

	locator, ok := compactLocator(input.Locator)

	if !ok || *input.TotalProgression < 0 || *input.TotalProgression > 1 || *input.BaseVersion < 0 {
		writeProblem(w, badPlace)
		return
	}

	caller := callerOf(r)
	place, err := s.options.Catalog.SavePlace(r.Context(), caller.user.ID, r.PathValue("id"), *input.BaseVersion,
		store.Place{Locator: locator, TotalProgression: *input.TotalProgression, Device: caller.credential.Label})

	if errors.Is(err, store.ErrNewerPlace) {
		writeJSON(w, newerPlace.Status, "application/problem+json", struct {
			problem
			Current placeJSON `json:"current"`
		}{newerPlace, describePlace(place)})
		return
	}

	if s.catalogOK(w, r, err) {
		writeJSON(w, http.StatusOK, "application/json", describePlace(place))
	}
}

// compactLocator checks href and type, then removes spaces between JSON values without changing the values.
func compactLocator(raw json.RawMessage) (string, bool) {
	var compact bytes.Buffer

	if err := json.Compact(&compact, raw); err != nil || compact.Len() > 8192 {
		return "", false
	}

	var fields map[string]json.RawMessage

	if err := json.Unmarshal(compact.Bytes(), &fields); err != nil {
		return "", false
	}

	var href, kind string

	if json.Unmarshal(fields["href"], &href) != nil || json.Unmarshal(fields["type"], &kind) != nil || href == "" || kind == "" {
		return "", false
	}

	return compact.String(), true
}

// writeBookState sends the saved status and favourite, with null for any missing times.
func writeBookState(w http.ResponseWriter, state store.BookState) {
	writeJSON(w, http.StatusOK, "application/json", map[string]any{
		"status": state.Status, "favorite": state.Favorite,
		"startedAt": optionalTime(state.StartedAt), "finishedAt": optionalTime(state.FinishedAt),
	})
}

// getBookState reads what the caller saved for this book.
func (s *Server) getBookState(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	state, err := s.options.Catalog.BookState(r.Context(), callerOf(r).user.ID, r.PathValue("id"))

	if s.catalogOK(w, r, err) {
		writeBookState(w, state)
	}
}

// saveBookState changes the status, favourite flag, or both for the caller.
func (s *Server) saveBookState(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Status   *string `json:"status"`
		Favorite *bool   `json:"favorite"`
	}

	if !readJSON(w, r, &input) {
		return
	}

	if input.Status == nil && input.Favorite == nil {
		writeProblem(w, badRequest)
		return
	}

	if input.Status != nil {
		switch *input.Status {
		case "UNREAD", "READING", "FINISHED", "SET_ASIDE":
		default:
			writeProblem(w, badRequest)
			return
		}
	}

	state, err := s.options.Catalog.SetBookState(r.Context(), callerOf(r).user.ID, r.PathValue("id"), input.Status, input.Favorite)

	if s.catalogOK(w, r, err) {
		writeBookState(w, state)
	}
}
