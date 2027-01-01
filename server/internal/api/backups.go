package api

import (
	"errors"
	"net/http"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// backups is GET /api/v1/backups: when each one was made and how large it is. There is no download, because a backup has the password hashes of everybody.
func (s *Server) backups(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); ok {
		s.backupList(w, r, http.StatusOK)
	}
}

// makeBackup is POST /api/v1/backups. It does the same as the command "almagest backup".
func (s *Server) makeBackup(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	keep := s.options.BackupKeep

	// Zero turns off daily backups. The command and the page use the default for manual copies.
	if keep == 0 {
		keep = config.DefaultBackupKeep
	}

	_, err := store.Backup(r.Context(), s.options.DB, s.options.DataDir, keep, s.options.Now())

	switch {
	case errors.Is(err, store.ErrBackupRunning):
		writeProblem(w, backupRunning)
	case err != nil:
		s.fail(w, r, "database backup failed", err)
	default:
		s.options.Logger.Info("database backup made by hand")
		s.backupList(w, r, http.StatusCreated)
	}
}

func (s *Server) backupList(w http.ResponseWriter, r *http.Request, status int) {
	items, err := store.ListBackups(s.options.DataDir)

	if err != nil {
		s.fail(w, r, "list of backups failed", err)
		return
	}

	writeJSON(w, status, "application/json", map[string]any{
		"items": items, "keep": s.options.BackupKeep, "daily": s.options.BackupKeep > 0,
	})
}
