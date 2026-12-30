package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/store"
)

type runJSON struct {
	ID         string     `json:"id"`
	FolderID   string     `json:"folderId"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	Outcome    *string    `json:"outcome"`
	Seen       int        `json:"seen"`
	New        int        `json:"new"`
	Changed    int        `json:"changed"`
	Lost       int        `json:"lost"`
	Detail     string     `json:"detail"`
}

// startScan is POST /api/v1/scans. The answer comes at once, and the scan goes on in the background.
func (s *Server) startScan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID     string `json:"id"`
		Accept int    `json:"accept"`
	}

	if !readJSON(w, r, &body) {
		return
	}

	// Saying that files are really gone is a decision of a person. A program with a scan token would say it every time.
	if body.Accept != 0 && !callerOf(r).may(Owner) {
		writeProblem(w, notAllowed)
		return
	}

	err := s.options.Libraries.Start(library.Request{ID: body.ID, Accept: body.Accept})

	switch {
	case err == nil:
		s.options.Logger.Info("scan started")
		writeJSON(w, http.StatusAccepted, "application/json", map[string]any{"running": s.running()})
	case errors.Is(err, store.ErrScanRunning):
		writeProblem(w, scanRunning)
	case errors.Is(err, library.ErrNoFolder):
		writeProblem(w, notFound)
	case errors.Is(err, library.ErrAccept):
		writeProblem(w, badAccept)
	default:
		s.fail(w, r, "starting a scan failed", err)
	}
}

// scans is GET /api/v1/scans: the scan of now and the last ones.
func (s *Server) scans(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	runs, err := s.options.Libraries.Runs(r.Context())

	if err != nil {
		s.fail(w, r, "reading scan runs failed", err)
		return
	}

	items := make([]runJSON, 0, len(runs))

	for _, run := range runs {
		item := runJSON{
			ID: run.ID, FolderID: run.SourceID, StartedAt: run.StartedAt, FinishedAt: optionalTime(run.FinishedAt),
			Seen: run.Seen, New: run.New, Changed: run.Changed, Lost: run.Lost, Detail: run.Detail,
		}

		if run.Outcome != "" {
			item.Outcome = &run.Outcome
		}

		items = append(items, item)
	}

	writeJSON(w, http.StatusOK, "application/json", map[string]any{"running": s.running(), "items": items})
}

// running gives the scan of now, or nil, which is null in JSON.
func (s *Server) running() *library.Active {
	active, found := s.options.Libraries.Active()

	if !found {
		return nil
	}

	return &active
}

// stopScan is DELETE /api/v1/scans/running. The scan needs a moment to end, so this is 202 and not 204.
func (s *Server) stopScan(w http.ResponseWriter, r *http.Request) {
	err := s.options.Libraries.Stop()

	// There is only one possible error: no scan is running.
	if err != nil {
		writeProblem(w, scanNotRunning)
		return
	}

	s.options.Logger.Info("scan stop asked for")
	w.WriteHeader(http.StatusAccepted)
}
