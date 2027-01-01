package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/store"
)

type folderJSON struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// folders is POST /api/v1/folders: what is inside a folder, so that the owner can choose one. It changes nothing. It is a POST because the path does not belong in an address.
func (s *Server) folders(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}

	if !readJSON(w, r, &body) {
		return
	}

	list, err := s.options.Libraries.Folders(r.Context(), body.Path)

	if !s.manageOK(w, r, err) {
		return
	}

	folders := make([]folderJSON, 0, len(list.Folders))

	for _, folder := range list.Folders {
		folders = append(folders, folderJSON{Name: folder.Name, Path: folder.Path})
	}

	writeJSON(w, http.StatusOK, "application/json", map[string]any{"path": list.Path, "parent": list.Parent, "folders": folders, "more": list.More})
}

// addLibrary is POST /api/v1/libraries.
func (s *Server) addLibrary(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name      string      `json:"name"`
		Kind      format.Kind `json:"kind"`
		Path      string      `json:"path"`
		TextFiles bool        `json:"textFiles"`
	}

	if !readJSON(w, r, &body) {
		return
	}

	if body.Kind != format.Ebook && body.Kind != format.Audiobook {
		writeProblem(w, badKind)
		return
	}

	id, err := s.options.Libraries.Add(r.Context(), body.Name, body.Kind, body.Path, body.TextFiles)

	if !s.manageOK(w, r, err) {
		return
	}

	s.options.Logger.Info("library added", "library", id)
	s.writeLibrary(w, r, id, http.StatusCreated)
}

// renameLibrary is PATCH /api/v1/libraries/{id}.
func (s *Server) renameLibrary(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name   json.RawMessage `json:"name"`
		SortBy json.RawMessage `json:"sortBy"`
	}

	if !readJSON(w, r, &body) {
		return
	}

	var name, sortBy *string

	if body.Name == nil && body.SortBy == nil ||
		body.Name != nil && (json.Unmarshal(body.Name, &name) != nil || name == nil) ||
		body.SortBy != nil && (json.Unmarshal(body.SortBy, &sortBy) != nil || sortBy == nil) {
		writeProblem(w, badRequest)
		return
	}

	if sortBy != nil && *sortBy != "folders" && *sortBy != "books" {
		mistake := badRequest
		mistake.Detail = "Set sortBy to folders or books."
		writeProblem(w, mistake)
		return
	}

	id := r.PathValue("id")
	err := s.options.Libraries.Edit(r.Context(), id, name, sortBy)

	if !s.manageOK(w, r, err) {
		return
	}

	s.options.Logger.Info("library changed", "library", id)
	s.writeLibrary(w, r, id, http.StatusOK)
}

// removeLibrary is DELETE /api/v1/libraries/{id}. Nothing is deleted from the disk, and the same folder brings the library back.
func (s *Server) removeLibrary(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.options.Libraries.Remove(r.Context(), id)

	if !s.manageOK(w, r, err) {
		return
	}

	s.options.Logger.Info("library removed", "library", id)
	w.WriteHeader(http.StatusNoContent)
}

// manageOK gives true without an error. Otherwise it answers itself.
func (s *Server) manageOK(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, store.ErrNotFound):
		writeProblem(w, notFound)
	case errors.Is(err, library.ErrFolderPlace):
		writeProblem(w, folderPlace)
	case errors.Is(err, library.ErrFolderMissing):
		writeProblem(w, folderMissing)
	case errors.Is(err, library.ErrFolderUsed):
		writeProblem(w, folderUsed)
	case errors.Is(err, library.ErrFromFile):
		writeProblem(w, fromFile)
	case errors.Is(err, library.ErrName):
		writeProblem(w, badName)
	case errors.Is(err, mountio.ErrStalled), errors.Is(err, mountio.ErrUnreachable):
		writeProblem(w, storageOff)
	default:
		s.fail(w, r, "changing the libraries failed", err)
	}

	return false
}
