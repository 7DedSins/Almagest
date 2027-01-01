package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/store"
)

type sourceJSON struct {
	ID             string     `json:"id"`
	LibraryID      string     `json:"libraryId"`
	State          string     `json:"state"`
	LastGoodScanAt *time.Time `json:"lastGoodScanAt"`
	Path           *string    `json:"path,omitempty"`
	Detail         *string    `json:"detail,omitempty"`
}

// describeSources says how each storage is. The path and the reason of a problem name folders, so only a sign-in with Owner access sees them. A nil pointer is left out of the JSON.
func describeSources(r *http.Request, sources []store.Source) []sourceJSON {
	items := make([]sourceJSON, 0, len(sources))
	owner := callerOf(r).may(Owner)

	for _, s := range sources {
		item := sourceJSON{ID: s.ID, LibraryID: s.LibraryID, State: s.State, LastGoodScanAt: optionalTime(s.LastGoodScanAt)}

		if owner {
			item.Path, item.Detail = &s.DisplayName, &s.StateDetail
		}

		items = append(items, item)
	}

	return items
}

type libraryJSON struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Kind          string       `json:"kind"`
	Books         int          `json:"books"`
	SortBy        string       `json:"sortBy"`
	ReadableFiles *int         `json:"readableFiles,omitempty"`
	Unread        int          `json:"unread"`
	Editable      bool         `json:"editable"`
	Sources       []sourceJSON `json:"sources"`
}

// libraryItems gives all libraries, or the one with this id, with the number of books and the state of the storage.
func (s *Server) libraryItems(r *http.Request, id string) ([]libraryJSON, error) {
	ctx := r.Context()
	catalog := s.options.Catalog
	libraries, err := catalog.Libraries(ctx)

	if err != nil {
		return nil, err
	}

	sources, err := catalog.AllSources(ctx, id)

	if err != nil {
		return nil, err
	}

	counts, err := catalog.CountBooks(ctx)

	if err != nil {
		return nil, err
	}

	progress, err := catalog.LibraryReadProgress(ctx, id, scan.ReaderVersions())

	if err != nil {
		return nil, err
	}

	byLibrary := make(map[string][]store.Source)

	for _, source := range sources {
		byLibrary[source.LibraryID] = append(byLibrary[source.LibraryID], source)
	}

	items := make([]libraryJSON, 0, len(libraries))

	for _, l := range libraries {
		if id == "" || id == l.ID {
			files := progress[l.ID]
			var total *int

			if callerOf(r).may(Owner) {
				total = &files.Total
			}

			items = append(items, libraryJSON{
				ID: l.ID, Name: l.Name, Kind: string(l.Kind), Books: counts[l.ID], SortBy: strings.ToLower(l.SortBy), Unread: files.Unread, ReadableFiles: total,
				Editable: callerOf(r).may(Owner) && s.options.Libraries.Editable(l.ID), Sources: describeSources(r, byLibrary[l.ID]),
			})
		}
	}

	return items, nil
}

// home is GET /api/v1/home: what a start screen needs, in one answer.
func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	newest, _, err := s.options.Catalog.Browse(r.Context(), store.BookQuery{Order: "added", Limit: 20})

	if !s.catalogOK(w, r, err) {
		return
	}

	libraries, err := s.libraryItems(r, "")

	if !s.catalogOK(w, r, err) {
		return
	}

	reading, err := s.options.Catalog.Reading(r.Context(), callerOf(r).user.ID, 20)

	if !s.catalogOK(w, r, err) {
		return
	}

	// The books the caller is reading. An empty list is [] in JSON, and editionId is null when no place was saved.
	items := make([]map[string]any, 0, len(reading))

	for _, item := range reading {
		items = append(items, map[string]any{
			"book": describeSummary(item.Book), "editionId": nextID(item.EditionID), "totalProgression": item.TotalProgression,
		})
	}

	writeJSON(w, http.StatusOK, "application/json", map[string]any{
		"continue": items, "newest": describeSummaries(newest), "libraries": libraries,
	})
}

// libraries is GET /api/v1/libraries.
func (s *Server) libraries(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	items, err := s.libraryItems(r, "")

	if !s.catalogOK(w, r, err) {
		return
	}

	writeJSON(w, http.StatusOK, "application/json", map[string]any{"items": items})
}

// library is GET /api/v1/libraries/{id}.
func (s *Server) library(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	s.writeLibrary(w, r, r.PathValue("id"), http.StatusOK)
}

// writeLibrary answers with one library.
func (s *Server) writeLibrary(w http.ResponseWriter, r *http.Request, id string, status int) {
	items, err := s.libraryItems(r, id)

	if !s.catalogOK(w, r, err) {
		return
	}

	if len(items) == 0 {
		writeProblem(w, notFound)
		return
	}

	writeJSON(w, status, "application/json", items[0])
}
