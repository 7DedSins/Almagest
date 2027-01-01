package tests

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/store"
	_ "modernc.org/sqlite"
)

func TestDataDirRelative(t *testing.T) {
	checkDataDirError(t, "relative-library", nil, "relative-library", "ALMAGEST_DATA_DIR", "data.dir", "full path")
}

func TestDataDirMissing(t *testing.T) {
	dir := filepath.Join(testDir(t), "missing")
	checkDataDirError(t, dir, fs.ErrNotExist, dir, "does not exist", "does not create", "disk", "volume")

	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stat after Open = %v, want a missing folder", err)
	}
}

func TestDataDirFile(t *testing.T) {
	path := filepath.Join(testDir(t), "library")

	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}

	checkDataDirError(t, path, nil, path, "not a folder")
}

func TestDataDirDBIsFile(t *testing.T) {
	dir := testDir(t)
	path := filepath.Join(dir, "db")

	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}

	checkDataDirError(t, dir, nil, path, "not a folder")
}

func TestDataDirOpen(t *testing.T) {
	dir := testDir(t)
	db, path, err := store.Open(dir)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	if want := filepath.Join(dir, "db", "almagest.db"); path != want {
		t.Fatalf("path = %q, want %q", path, want)
	}

	// The PRAGMA reads back "wal" before the caller runs migrations.
	var mode string

	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal mode = %q, error = %v", mode, err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	checkDataDirEntry(t, dir, "db", true)
	checkDataDirEntry(t, filepath.Dir(path), "almagest.db", false)
}

func TestDataDirSpecialCharacters(t *testing.T) {
	name := "library # % &"

	if runtime.GOOS != "windows" {
		name += "?"
	}

	dir := filepath.Join(testDir(t), name)

	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}

	db, path, err := store.Open(dir)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	if want := filepath.Join(dir, "db", "almagest.db"); path != want {
		t.Fatalf("path = %q, want %q", path, want)
	}

	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("database at %q = %v, error = %v", path, info, err)
	}
}

func TestDataDirMigrateAndReopen(t *testing.T) {
	dir := testDir(t)
	db, path, err := store.Open(dir)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })
	logger, _ := snapshotLogger()
	applied, err := store.Migrate(db, path, logger)

	if err != nil || !slices.Equal(applied, []string{"0000_empty", "0001_init", "0002_catalog", "0003_reading", "0004_accounts", "0005_browse", "0006_library_origin", "0007_account_email", "0008_folders"}) {
		t.Fatalf("first migration = %v, error = %v", applied, err)
	}

	if _, err := db.Exec("CREATE TABLE saved (name TEXT); INSERT INTO saved VALUES ('first book')"); err != nil {
		t.Fatal(err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, reopenedPath, err := store.Open(dir)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { reopened.Close() })

	if reopenedPath != path {
		t.Fatalf("reopened path = %q, want %q", reopenedPath, path)
	}

	applied, err = store.Migrate(reopened, reopenedPath, logger)

	if err != nil || len(applied) != 0 {
		t.Fatalf("second migration = %v, error = %v", applied, err)
	}

	var name string

	if err := reopened.QueryRow("SELECT name FROM saved").Scan(&name); err != nil || name != "first book" {
		t.Fatalf("saved name = %q, error = %v", name, err)
	}
}

func TestDataDirNotWritable(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("requires Unix folder permissions and a non-root user")
	}

	dir := testDir(t)
	makeDataDirReadOnly(t, dir, 0500, 0700)
	checkDataDirError(t, dir, fs.ErrPermission, dir, filepath.Join(dir, "db"), "user "+strconv.Itoa(os.Getuid()))
}

func TestDataDirReadOnlyDatabase(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("requires a non-root user")
	}

	// Each pass leaves one read-only file. The check must catch the database and both sidecars.
	for _, name := range []string{"almagest.db", "almagest.db-wal", "almagest.db-shm"} {
		t.Run(name, func(t *testing.T) {
			dir := testDir(t)
			folder := filepath.Join(dir, "db")

			if err := os.Mkdir(folder, 0700); err != nil {
				t.Fatal(err)
			}

			path := filepath.Join(folder, name)

			if err := os.WriteFile(path, []byte("keep this"), 0600); err != nil {
				t.Fatal(err)
			}

			makeDataDirReadOnly(t, path, 0400, 0600)

			if runtime.GOOS == "windows" {
				checkDataDirError(t, dir, fs.ErrPermission, path, "Choose a folder this user can write to")
			} else {
				checkDataDirError(t, dir, fs.ErrPermission, path, "user "+strconv.Itoa(os.Getuid()))
			}

			checkDataDirEntry(t, folder, name, false)
			contents, err := os.ReadFile(path)

			if err != nil || string(contents) != "keep this" {
				t.Fatalf("read-only file contents = %q, error = %v", contents, err)
			}
		})
	}
}

func checkDataDirError(t *testing.T, dir string, cause error, parts ...string) {
	t.Helper()
	db, _, err := store.Open(dir)

	if db != nil {
		db.Close()
		t.Fatal("Open returned a database for an invalid data folder")
	}

	if err == nil || (cause != nil && !errors.Is(err, cause)) {
		t.Fatalf("Open(%q) error = %v, want an error with cause %v", dir, err, cause)
	}

	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error %q does not contain %q", err, part)
		}
	}
}

func checkDataDirEntry(t *testing.T, dir, name string, isDir bool) {
	t.Helper()
	entries, err := os.ReadDir(dir)

	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 || entries[0].Name() != name || entries[0].IsDir() != isDir {
		t.Fatalf("entries in %q = %v, want only %q (folder = %t)", dir, entries, name, isDir)
	}
}

func makeDataDirReadOnly(t *testing.T, path string, mode, restore fs.FileMode) {
	t.Helper()

	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := os.Chmod(path, restore); err != nil {
			t.Error(err)
		}
	})
}
