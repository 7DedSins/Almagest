package api

import (
	"errors"
	"net/http"

	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// problems is GET /api/v1/problems: the books and files that the owner should look at.
func (s *Server) problems(w http.ResponseWriter, r *http.Request) {
	values, limit, ok := readPage(w, r, "kind")

	if !ok {
		return
	}

	page, err := s.options.Catalog.Problems(r.Context(), scan.ReaderVersions(), values.Get("kind"), values.Get("after"), limit)

	switch {
	case errors.Is(err, store.ErrCursor):
		writeProblem(w, badCursor)
	case errors.Is(err, store.ErrOrder):
		writeProblem(w, badQuery)
	case err != nil:
		s.fail(w, r, "list of problems failed", err)
	default:
		writeJSON(w, http.StatusOK, "application/json", page)
	}
}
