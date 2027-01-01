package api

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
)

// storage is GET /api/v1/storage: how much room the copies, covers and the database take. It looks only into the data folder and never at a library.
func (s *Server) storage(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); ok {
		s.storageInfo(w, r)
	}
}

// clearCopies is DELETE /api/v1/storage/copies. A copy that somebody reads at this moment stays.
func (s *Server) clearCopies(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	if err := s.options.Copies.Clear(r.Context()); err != nil {
		s.fail(w, r, "deleting the copies of books failed", err)
		return
	}

	s.options.Logger.Info("copies of books deleted")
	s.storageInfo(w, r)
}

func (s *Server) storageInfo(w http.ResponseWriter, r *http.Request) {
	bytes, count, maxBytes, free, minFree, err := s.options.Copies.Usage()

	if err != nil {
		s.fail(w, r, "measuring the copies of books failed", err)
		return
	}

	covers, coverErr := folderBytes(s.options.DataDir, "derived", "covers")
	database, dbErr := folderBytes(s.options.DataDir, "db")

	// Join gives nil when both are nil.
	if err := errors.Join(coverErr, dbErr); err != nil {
		s.fail(w, r, "measuring the data folder failed", err)
		return
	}

	writeJSON(w, http.StatusOK, "application/json", map[string]any{
		"copies":   map[string]any{"bytes": bytes, "count": count, "maxBytes": maxBytes},
		"covers":   map[string]int64{"bytes": covers},
		"database": map[string]int64{"bytes": database},
		"free":     free,
		"minFree":  minFree,
	})
}

// folderBytes adds the sizes of all files in a folder, for example folderBytes("/data", "derived", "covers"). A folder that is not there has 0 bytes.
func folderBytes(dir string, folders ...string) (int64, error) {
	// WalkDir skips links it finds. Lstat also checks each parent of the starting folder.
	for _, folder := range folders {
		dir = filepath.Join(dir, folder)
		info, err := os.Lstat(dir)

		if os.IsNotExist(err) {
			return 0, nil
		}

		if err != nil {
			return 0, err
		}

		if !info.IsDir() {
			return 0, nil
		}
	}

	var bytes int64
	// WalkDir does not follow symlinks inside the data folder.
	err := filepath.WalkDir(dir, func(_ string, item fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}

		if err != nil {
			return err
		}

		if !item.Type().IsRegular() {
			return nil
		}

		info, err := item.Info()

		if os.IsNotExist(err) {
			return nil
		}

		if err != nil {
			return err
		}

		bytes += info.Size()
		return nil
	})

	return bytes, err
}
