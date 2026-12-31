package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Keep 3 snapshots. One undoes the latest upgrade and two help when a problem is noticed late.
// Each snapshot is a full copy of the database.
const keepSnapshots = 3

// makeSnapshot copies the database to almagest.db.snap.part, syncs it, and renames it to a timestamped .snap file.
func makeSnapshot(ctx context.Context, conn *sql.Conn, path, version string) (_ string, err error) {
	part := path + ".snap.part"
	info, err := os.Lstat(part)

	switch {
	case err == nil && !info.Mode().IsRegular():
		return "", fmt.Errorf("%s is not a regular file; move it away and start again", part)
	case err == nil:
		if err := os.Remove(part); err != nil {
			return "", err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return "", err
	}

	// almagest.db.snap.part is temporary. Only a synced copy gets a .snap name.
	defer func() {
		if err != nil {
			if removeErr := os.Remove(part); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				err = errors.Join(err, removeErr)
			}
		}
	}()

	if err := vacuumInto(ctx, conn, part); err != nil {
		return "", err
	}

	if err := syncDatabaseCopy(part); err != nil {
		return "", err
	}

	// 20261227T101530.123Z is UTC with three digits for milliseconds.
	stamp := time.Now().UTC().Format("20060102T150405.000Z")
	snap := path + "." + stamp + ".before-" + version + ".snap"

	if err := os.Rename(part, snap); err != nil {
		return "", err
	}

	return snap, nil
}

// vacuumInto copies the database to a file such as almagest.db.snap.part.
func vacuumInto(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, path string) error {
	// A folder named "reader's books" becomes "reader''s books" inside the SQL quotes.
	quoted := strings.ReplaceAll(filepath.ToSlash(path), "'", "''")
	_, err := db.ExecContext(ctx, "VACUUM INTO '"+quoted+"'")

	return err
}

// syncDatabaseCopy flushes a copy such as almagest.db.snap.part to disk.
func syncDatabaseCopy(path string) error {
	// Windows needs a writable handle for Sync.
	file, err := os.OpenFile(path, os.O_RDWR, 0)

	if err != nil {
		return err
	}

	return errors.Join(file.Sync(), file.Close())
}

// tidySnapshots keeps up to three regular files named for this database with a timestamp and migration version.
// keep is the full path of the new snapshot, or "" before one exists.
// Cleanup problems are only logged so a snapshot never stops a start.
func tidySnapshots(path, keep string, logger *slog.Logger) {
	dir := filepath.Dir(path)
	entries, err := os.ReadDir(dir)

	if err != nil {
		logger.Warn("cannot list snapshots", "path", dir, "error", err)
		return
	}

	// almagest.db.20261227T101530.123Z.before-0001_init.snap matches the whole pattern.
	pattern := regexp.MustCompile(`^` + regexp.QuoteMeta(filepath.Base(path)) +
		`\.[0-9]{8}T[0-9]{6}\.[0-9]{3}Z\.before-[0-9]{4}_[A-Za-z0-9_]+\.snap$`)
	slots := keepSnapshots

	if keep != "" {
		slots--
	}

	// ReadDir sorts by name. Read from the end to keep the newest names first.
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		snap := filepath.Join(dir, entry.Name())

		if !entry.Type().IsRegular() || !pattern.MatchString(entry.Name()) || entry.Name() == filepath.Base(keep) {
			continue
		}

		if slots > 0 {
			slots--
			continue
		}

		removeSnapshot(snap, logger)
	}
}

func removeSnapshot(path string, logger *slog.Logger) {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		logger.Warn("cannot remove snapshot", "path", path, "error", err)
	}
}
