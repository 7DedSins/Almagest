package tests

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// newerStep is a step of the database that no Almagest has yet.
const newerStep = "9999_from_the_future"

// fromTheFuture writes the step into a database, as a newer Almagest would.
const fromTheFuture = "INSERT INTO schema_migrations (version, applied_at) VALUES ('" + newerStep + "', '" + catalogTime + "')"

// folderFiles gives the content of every file in a folder, for example {"almagest.db": "SQLite format 3..."}.
func folderFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	storeOK(t, err)
	files := make(map[string]string, len(entries))

	for _, entry := range entries {
		content, err := os.ReadFile(filepath.Join(dir, entry.Name()))

		// SQLite removes its helper files when the last program closes the database, and on Windows they can still be in the list then.
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}

		storeOK(t, err)
		files[entry.Name()] = string(content)
	}

	return files
}

// newerAdvice is what a person must learn from the message: what happened, and both ways out.
func newerAdvice(t *testing.T, text string) {
	t.Helper()

	for _, part := range []string{"newer Almagest", newerStep, "Nothing was changed", "almagest restore", ".snap"} {
		if !strings.Contains(text, part) {
			t.Errorf("message = %q, want %q in it", text, part)
		}
	}
}

// TestNewerDatabaseIsRefused is the older program after a newer one. Without this check it starts and writes into tables it does not understand.
func TestNewerDatabaseIsRefused(t *testing.T) {
	later := fstest.MapFS{
		"0001_first.sql": {Data: []byte("CREATE TABLE notes (text TEXT)")},
		"0002_third.sql": {Data: []byte("CREATE TABLE more (text TEXT)")},
	}

	for name, files := range map[string]fstest.MapFS{
		"nothing to do":      {"0001_first.sql": later["0001_first.sql"]},
		"an upgrade to do":   later,
		"same number":        {"0001_first.sql": later["0001_first.sql"], "9999_other.sql": {Data: []byte("CREATE TABLE other (text TEXT)")}},
		"all names but ours": {"0005_x.sql": {Data: []byte("CREATE TABLE x (text TEXT)")}},
	} {
		t.Run(name, func(t *testing.T) {
			db, path := snapshotDB(t, testDir(t))
			upgradeFrom(t, db, path, fstest.MapFS{"0001_first.sql": later["0001_first.sql"]}, "0001_first")
			snapshotExec(t, db, fromTheFuture)
			logger, log := snapshotLogger()
			applied, err := store.MigrateFrom(db, path, files, logger)

			if !errors.Is(err, store.ErrNewerDatabase) || applied != nil {
				t.Fatalf("applied = %v, error = %v, want ErrNewerDatabase", applied, err)
			}

			newerAdvice(t, err.Error())
			noSnapshots(t, path)
			snapshotValue(t, db.QueryRow("SELECT count(*) FROM schema_migrations"), 2)
			snapshotValue(t, db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name IN ('more', 'other', 'x')"), 0)

			if log.Len() != 0 {
				t.Errorf("log = %q, want nothing", log)
			}
		})
	}
}

// TestNewerDatabaseWhileWaiting: a newer Almagest upgrades in the moment between the first look and the upgrade of this one.
func TestNewerDatabaseWhileWaiting(t *testing.T) {
	dir := testDir(t)
	db, path := snapshotDB(t, dir)
	first := &fstest.MapFile{Data: []byte("CREATE TABLE notes (text TEXT)")}
	upgradeFrom(t, db, path, fstest.MapFS{"0001_first.sql": first}, "0001_first")
	newer := openDB(t, dir)
	tx, err := newer.Begin()
	storeOK(t, err)
	defer tx.Rollback()
	// Nobody sees this step before the Commit below, but it already keeps everybody else from writing.
	_, err = tx.Exec(fromTheFuture)
	storeOK(t, err)
	result := make(chan error, 1)
	go func() {
		logger, _ := snapshotLogger()
		_, err := store.MigrateFrom(db, path, fstest.MapFS{"0001_first.sql": first, "0002_second.sql": {Data: []byte("CREATE TABLE more (text TEXT)")}}, logger)
		result <- err
	}()

	// The copy from before the upgrade comes after the first look. Then the older program waits for the lock.
	for deadline := time.Now().Add(4 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if found, _ := filepath.Glob(path + ".*.snap"); len(found) == 1 {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("the upgrade made no copy")
		}
	}

	storeOK(t, tx.Commit())
	err = <-result

	if !errors.Is(err, store.ErrNewerDatabase) {
		t.Fatalf("error = %v, want ErrNewerDatabase", err)
	}

	newerAdvice(t, err.Error())
	noSnapshots(t, path)
	snapshotValue(t, db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name = 'more'"), 0)
}

// TestNewerDatabaseNamesTheNewestStep has two unknown steps. The newest one says best which version is needed.
func TestNewerDatabaseNamesTheNewestStep(t *testing.T) {
	db, path := snapshotDB(t, testDir(t))
	logger, _ := snapshotLogger()
	_, err := store.Migrate(db, path, logger)
	storeOK(t, err)
	storeOK(t, store.Ready(db))
	snapshotExec(t, db, fromTheFuture)
	snapshotExec(t, db, "INSERT INTO schema_migrations (version, applied_at) VALUES ('0999_less_far', '"+catalogTime+"')")
	err = store.Ready(db)

	if !errors.Is(err, store.ErrNewerDatabase) {
		t.Fatalf("Ready = %v, want ErrNewerDatabase", err)
	}

	newerAdvice(t, err.Error())
}

// TestNewerDatabaseCommands runs the real program. Every command refuses, says why, and leaves each byte of the folder as it was.
func TestNewerDatabaseCommands(t *testing.T) {
	c := newCommandTest(t, commandSettings)
	c.book(t, "Dune.epub")
	db, _ := storeTestDB(t, c.dataDir)
	snapshotExec(t, db, fromTheFuture)
	storeOK(t, db.Close())
	folder := filepath.Join(c.dataDir, "db")
	before := folderFiles(t, folder)["almagest.db"]

	for _, command := range []string{"serve", "scan", "backup", "reset-password"} {
		out, errOut := c.run(t, 1, command)
		newerAdvice(t, strings.ReplaceAll(errOut, `\"`, `"`))

		if out != "" || strings.Contains(errOut, "Start the server once") {
			t.Errorf("%s printed %q and %q", command, out, errOut)
		}

		files := folderFiles(t, folder)

		if files["almagest.db"] != before {
			t.Errorf("%s changed the database", command)
		}

		for name, content := range files {
			if strings.Contains(name, "snap") || strings.HasSuffix(name, "-wal") && content != "" {
				t.Errorf("%s left %s behind", command, name)
			}
		}
	}

	if _, err := os.Stat(filepath.Join(c.dataDir, "backups")); err == nil {
		t.Error("a refused command made a backup")
	}
}

// TestGoBackWithTheSnapshot is the advice of the message, done for real: an upgrade, a step back with "almagest restore", and the older program works again.
func TestGoBackWithTheSnapshot(t *testing.T) {
	dir, db := backupDB(t)
	path := filepath.Join(dir, "db", "almagest.db")
	entries, err := os.ReadDir(filepath.Join("..", "internal", "store", "migrations"))
	storeOK(t, err)
	files := fstest.MapFS{newerStep + ".sql": {Data: []byte("ALTER TABLE libraries RENAME COLUMN name TO title")}}

	for _, entry := range entries {
		text, err := os.ReadFile(filepath.Join("..", "internal", "store", "migrations", entry.Name()))
		storeOK(t, err)
		files[entry.Name()] = &fstest.MapFile{Data: text}
	}

	upgradeFrom(t, db, path, files, newerStep)
	snap := expectSnapshot(t, path, newerStep)
	saved, err := os.ReadFile(snap)
	storeOK(t, err)
	logger, _ := snapshotLogger()

	if _, err := store.Migrate(db, path, logger); !errors.Is(err, store.ErrNewerDatabase) {
		t.Fatalf("the older program started: %v", err)
	}

	storeOK(t, db.Close())
	_, err = store.Restore(t.Context(), dir, snap, time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC))
	storeOK(t, err)
	restored := openDB(t, dir)
	_, err = store.Migrate(restored, path, logger)
	storeOK(t, err)
	storeOK(t, store.Ready(restored))

	if got := queryText(t, restored, "SELECT name FROM libraries"); got != "Before the backup" {
		t.Errorf("library = %q", got)
	}

	after, err := os.ReadFile(snap)
	storeOK(t, err)

	if !bytes.Equal(saved, after) {
		t.Error("the restore changed the snapshot")
	}
}
