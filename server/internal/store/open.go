package store

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Open returns the database and its path, for example "/data/db/almagest.db".
func Open(dataDir string) (*sql.DB, string, error) {
	if err := checkDataDir(dataDir); err != nil {
		return nil, "", err
	}

	// Mkdir can create /data/db only. It fails if /data disappears.
	dir := filepath.Join(dataDir, "db")
	err := os.Mkdir(dir, 0700)

	switch {
	case errors.Is(err, fs.ErrExist):
		info, statErr := os.Stat(dir)

		if statErr != nil {
			return nil, "", dataDirError(dataDir, dir, statErr)
		}

		if !info.IsDir() {
			return nil, "", fmt.Errorf("database folder %s is not a folder: %w", dir, err)
		}
	case err != nil:
		return nil, "", dataDirError(dataDir, dir, err)
	}

	probe, err := os.CreateTemp(dir, ".write-test-*")

	if err != nil {
		return nil, "", dataDirError(dataDir, dir, err)
	}

	// Write one byte, "x", to catch errors that creating an empty file can miss.
	// Close and remove the file even when the write fails.
	_, writeErr := probe.WriteString("x")
	closeErr := probe.Close()
	removeErr := os.Remove(probe.Name())

	if err := errors.Join(writeErr, closeErr, removeErr); err != nil {
		return nil, "", dataDirError(dataDir, probe.Name(), err)
	}

	// Check almagest.db, almagest.db-wal and almagest.db-shm before SQLite can touch them.
	path := filepath.Join(dir, "almagest.db")

	for _, existing := range []string{path, path + "-wal", path + "-shm"} {
		// Lstat sees even a broken link. Opening it below will report the missing target.
		_, err := os.Lstat(existing)

		if errors.Is(err, fs.ErrNotExist) {
			continue
		}

		if err != nil {
			return nil, "", dataDirError(dataDir, existing, err)
		}

		// O_RDWR checks access to an existing file and leaves its contents intact.
		file, err := os.OpenFile(existing, os.O_RDWR, 0)

		if err != nil {
			return nil, "", dataDirError(dataDir, existing, err)
		}

		if err := file.Close(); err != nil {
			return nil, "", dataDirError(dataDir, existing, err)
		}
	}

	address := sqliteURL(path)
	query := url.Values{}
	// 5000 is milliseconds, so a second writer waits up to 5 seconds instead of failing at once.
	query.Add("_pragma", "busy_timeout(5000)")
	// foreign_keys(1) makes SQLite refuse a row that points to a missing row. This check is off by default.
	query.Add("_pragma", "foreign_keys(1)")
	// "immediate" takes a transaction's turn at the start, so a transaction that reads and then writes can wait here.
	// Otherwise it could fail while changing its old read into a write, before the 5 seconds can help.
	query.Set("_txlock", "immediate")
	// The driver applies these settings to every connection it opens, not only the first.
	// The encoded address for D:\data\db\almagest.db is file:///D:/data/db/almagest.db?_pragma=busy_timeout%285000%29&_pragma=foreign_keys%281%29&_txlock=immediate.
	address.RawQuery = query.Encode()

	// sql.Open does not create the file. db is a pool handle until the first SQL call, the PRAGMA below.
	db, err := sql.Open("sqlite", address.String())

	if err != nil {
		return nil, "", fmt.Errorf("cannot open database %s: %w", path, err)
	}

	// WAL is stored in the database file. Later opens keep it.
	// Scan gets "wal" when SQLite switches modes or the database already uses WAL.
	var mode string

	if err := db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		db.Close()
		return nil, "", fmt.Errorf("cannot enable WAL for database %s: %w", path, err)
	}

	if mode != "wal" {
		db.Close()
		return nil, "", fmt.Errorf("database %s is in %q journal mode. The data folder %s must be on a disk that supports WAL. Use a local disk and avoid network shares", path, mode, dataDir)
	}

	return db, path, nil
}

// checkDataDir checks that a full data folder path such as /data already exists.
func checkDataDir(dataDir string) error {
	// "data" depends on the start folder, so a restart elsewhere can open an empty library.
	if !filepath.IsAbs(dataDir) {
		return fmt.Errorf("data folder %q must be a full path on this system. Set ALMAGEST_DATA_DIR or data.dir in the settings file to a full path", dataDir)
	}

	info, err := os.Stat(dataDir)

	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("data folder %s does not exist. Almagest does not create it because a disk or Docker volume may be missing. Create the folder or check the disk or Docker volume: %w", dataDir, err)
	}

	if err != nil {
		return dataDirError(dataDir, dataDir, err)
	}

	if !info.IsDir() {
		return fmt.Errorf("data folder %s is not a folder", dataDir)
	}

	return nil
}

// sqliteURL turns a full path into a file URL so that a question mark in a folder name stays part of the path.
func sqliteURL(path string) url.URL {
	// D:\data\db\almagest.db becomes /D:/data/db/almagest.db.
	urlPath := filepath.ToSlash(path)

	if !strings.HasPrefix(urlPath, "/") {
		urlPath = "/" + urlPath
	}

	return url.URL{Scheme: "file", Path: urlPath}
}

// dataDirError turns a failed file operation into a message that says how to fix it.
// EROFS, "read-only file system", and ENOSPC, "no space left", are the numbers Linux reports.
// Windows uses other numbers for both, so there they reach the default case with their own text.
func dataDirError(dataDir, path string, err error) error {
	switch {
	case errors.Is(err, syscall.EROFS):
		return fmt.Errorf("cannot write to %s on a read-only file system. Mount the data folder %s without \":ro\" or read_only. If no folder is mounted there, mount one: %w", path, dataDir, err)
	case errors.Is(err, syscall.ENOSPC):
		return fmt.Errorf("cannot write to %s: the disk is full: %w", path, err)
	case errors.Is(err, fs.ErrPermission):
		uid, gid := os.Getuid(), os.Getgid()

		// Windows returns -1 for both IDs. A numeric Docker owner does not apply there.
		if uid == -1 || gid == -1 {
			return fmt.Errorf("cannot write to the data folder %s. Choose a folder this user can write to\n    %s: %w", dataDir, path, err)
		}

		return fmt.Errorf("cannot write to the data folder %s (running as user %d, group %d)\n    Fix: on the computer that runs Docker, give that user the folder you mounted at %s:\n      sudo chown -R %d:%d <that folder>\n    %s: %w", dataDir, uid, gid, dataDir, uid, gid, path, err)
	default:
		return fmt.Errorf("cannot access %s: %w", path, err)
	}
}
