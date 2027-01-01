package tests

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/store"
)

func backupNames(t *testing.T, dataDir string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dataDir, "backups"))
	storeOK(t, err)
	var names []string

	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	return names
}

// backupDB is a database with one account that is signed in, a setup code and a book.
func backupDB(t *testing.T) (dir string, db *sql.DB) {
	t.Helper()
	dir = testDir(t)
	db, _ = storeTestDB(t, dir)
	catalogExec(t, db, `INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('u1', 'Anna', 'hash', 'owner', '`+catalogTime+`');
		INSERT INTO credentials (id, user_id, kind, secret_hash, label, created_at) VALUES
			('c1', 'u1', 'app_password', 's1', 'e-reader', '`+catalogTime+`'), ('c2', 'u1', 'session', 's2', 'browser', '`+catalogTime+`');
		INSERT INTO setup_code (id, code_hash, created_at, expires_at) VALUES (1, 'h', '`+catalogTime+`', '`+catalogTime+`');
		INSERT INTO libraries (id, name, kind, created_at) VALUES ('l', 'Before the backup', 'EBOOK', '`+catalogTime+`')`)

	return dir, db
}

func queryText(t *testing.T, db *sql.DB, query string) string {
	t.Helper()
	var text string
	storeOK(t, db.QueryRow(query).Scan(&text))

	return text
}

func openDB(t *testing.T, dir string) *sql.DB {
	t.Helper()
	db, _, err := store.Open(dir)
	storeOK(t, err)
	t.Cleanup(func() { db.Close() })

	return db
}

func TestBackupsKeepTheNewest(t *testing.T) {
	dir, db := backupDB(t)

	if newest, err := store.NewestBackup(dir); err != nil || !newest.IsZero() {
		t.Fatalf("without backups: %v %v", newest, err)
	}

	storeOK(t, os.Mkdir(filepath.Join(dir, "backups"), 0o700))
	// Files that Almagest did not write stay, also when their names look a little alike.
	others := []string{"almagest-copy-of-mine.db", "almagest-20200101T000000.000Z.db.keep", "notes.txt"}

	for _, name := range others {
		storeOK(t, os.WriteFile(filepath.Join(dir, "backups", name), []byte("x"), 0o600))
	}

	// A part that a killed program left behind.
	storeOK(t, os.WriteFile(filepath.Join(dir, "backups", "almagest-20260101T000000.000Z.db.part"), []byte("half"), 0o600))
	start := time.Date(2027, 1, 1, 2, 0, 0, 0, time.UTC)
	var paths []string

	for day := range 5 {
		path, err := store.Backup(t.Context(), db, dir, 3, start.AddDate(0, 0, day))
		storeOK(t, err)
		paths = append(paths, filepath.Base(path))
	}

	if paths[0] != "almagest-20270101T020000.000Z.db" {
		t.Errorf("name = %s", paths[0])
	}

	want := append([]string{paths[2], paths[3], paths[4]}, others...)
	got := backupNames(t, dir)
	slices.Sort(want)
	slices.Sort(got)

	if !slices.Equal(got, want) {
		t.Errorf("backups = %q, want %q", got, want)
	}

	if newest, err := store.NewestBackup(dir); err != nil || !newest.Equal(start.AddDate(0, 0, 4)) {
		t.Errorf("newest = %v %v", newest, err)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, "backups", paths[4]))
		storeOK(t, err)
		folder, err := os.Stat(filepath.Join(dir, "backups"))
		storeOK(t, err)

		if info.Mode().Perm() != 0o600 || folder.Mode().Perm() != 0o700 {
			t.Errorf("modes %v %v", info.Mode(), folder.Mode())
		}
	}
}

func TestRestore(t *testing.T) {
	dir, db := backupDB(t)
	at := time.Date(2027, 1, 1, 2, 0, 0, 0, time.UTC)
	backup, err := store.Backup(t.Context(), db, dir, 7, at)
	storeOK(t, err)
	before, err := os.ReadFile(backup)
	storeOK(t, err)
	catalogExec(t, db, "UPDATE libraries SET name = 'After the backup'")

	// A running server refuses a restore.
	unlock, err := store.LockServer(t.Context(), dir)
	storeOK(t, err)

	if _, err := store.LockServer(t.Context(), dir); !errors.Is(err, store.ErrServerRunning) {
		t.Errorf("a second server: %v", err)
	}

	if _, err := store.Restore(t.Context(), dir, backup, at.Add(time.Hour)); !errors.Is(err, store.ErrServerRunning) {
		t.Fatalf("restore beside a running server: %v", err)
	}

	storeOK(t, unlock())

	// So does a running scan.
	unlockScans, err := store.LockScans(t.Context(), dir)
	storeOK(t, err)

	if _, err := store.Restore(t.Context(), dir, backup, at.Add(time.Hour)); !errors.Is(err, store.ErrScanRunning) {
		t.Fatalf("restore during a scan: %v", err)
	}

	storeOK(t, unlockScans())
	storeOK(t, db.Close())
	kept, err := store.Restore(t.Context(), dir, backup, at.Add(time.Hour))
	storeOK(t, err)
	restored := openDB(t, dir)

	if got := queryText(t, restored, "SELECT name FROM libraries"); got != "Before the backup" {
		t.Errorf("restored library = %q", got)
	}

	if got := queryText(t, restored, "SELECT (SELECT count(*) FROM credentials) || ' ' || (SELECT count(*) FROM setup_code) || ' ' || (SELECT count(*) FROM users)"); got != "0 0 1" {
		t.Errorf("credentials, setup codes and users = %s, want 0 0 1", got)
	}

	// The database of before is kept, with what was in it.
	old, err := sql.Open("sqlite", kept)
	storeOK(t, err)
	defer old.Close()

	if got := queryText(t, old, "SELECT name FROM libraries"); got != "After the backup" || !strings.HasSuffix(kept, ".before-restore") {
		t.Errorf("kept %s with %q", kept, got)
	}

	// The backup file itself is as it was.
	after, err := os.ReadFile(backup)
	storeOK(t, err)

	if string(before) != string(after) {
		t.Error("the restore changed the backup file")
	}
}

func TestRestoreRefusesAndKeepsTheDatabase(t *testing.T) {
	dir, db := backupDB(t)
	at := time.Date(2027, 1, 1, 2, 0, 0, 0, time.UTC)
	good, err := store.Backup(t.Context(), db, dir, 7, at)
	storeOK(t, err)
	storeOK(t, db.Close())
	other := testDir(t)
	write := func(name, content string) string {
		path := filepath.Join(other, name)
		storeOK(t, os.WriteFile(path, []byte(content), 0o600))

		return path
	}
	data, err := os.ReadFile(good)
	storeOK(t, err)
	// A backup of a newer Almagest knows a step that this one does not.
	newer := write("newer.db", string(data))
	newerDB, err := sql.Open("sqlite", newer)
	storeOK(t, err)
	catalogExec(t, newerDB, "INSERT INTO schema_migrations (version, applied_at) VALUES ('9999_from_the_future', '"+catalogTime+"')")
	storeOK(t, newerDB.Close())
	// Another program's database.
	foreign := filepath.Join(other, "foreign.db")
	foreignDB, err := sql.Open("sqlite", foreign)
	storeOK(t, err)
	catalogExec(t, foreignDB, "CREATE TABLE notes (text TEXT)")
	storeOK(t, foreignDB.Close())

	// An index that does not fit its table. Only a check of the whole database sees it.
	damaged := write("damaged.db", string(data))
	damagedDB, err := sql.Open("sqlite", damaged)
	storeOK(t, err)
	damagedDB.SetMaxOpenConns(1)
	// The index is made empty, and then the database is told that it has every row.
	catalogExec(t, damagedDB, `DROP INDEX editions_book;
		CREATE INDEX editions_book ON editions(book_id) WHERE 0;
		INSERT INTO books (id, library_id, title, sort_title, added_at) VALUES ('b', 'l', 'T', 'T', '`+catalogTime+`');
		INSERT INTO editions (id, book_id, format, added_at) VALUES ('e', 'b', 'EPUB', '`+catalogTime+`');
		PRAGMA writable_schema = ON;
		UPDATE sqlite_master SET sql = 'CREATE INDEX editions_book ON editions(book_id)' WHERE name = 'editions_book'`)
	storeOK(t, damagedDB.Close())

	for _, file := range []string{damaged, newer, foreign, write("text.db", "not a database"), write("empty.db", ""), write("half.db", string(data[:len(data)/2])), filepath.Join(other, "gone.db"), other} {
		if _, err := store.Restore(t.Context(), dir, file, at.Add(time.Hour)); err == nil {
			t.Errorf("restore %s worked", filepath.Base(file))
		}
	}

	current := openDB(t, dir)

	if got := queryText(t, current, "SELECT (SELECT count(*) FROM credentials) || ' ' || (SELECT name FROM libraries)"); got != "2 Before the backup" {
		t.Errorf("after refused restores = %q", got)
	}

	if _, err := store.Restore(context.Background(), filepath.Join(other, "no-data-folder"), good, at); err == nil {
		t.Error("restore into a missing data folder worked")
	}

	if _, err := os.Stat(filepath.Join(other, "no-data-folder")); err == nil {
		t.Error("the missing data folder was created")
	}
}

func TestRestoreOverABrokenDatabase(t *testing.T) {
	dir, db := backupDB(t)
	at := time.Date(2027, 1, 1, 2, 0, 0, 0, time.UTC)
	backup, err := store.Backup(t.Context(), db, dir, 7, at)
	storeOK(t, err)
	storeOK(t, db.Close())
	storeOK(t, os.WriteFile(filepath.Join(dir, "db", "almagest.db"), []byte("broken beyond repair"), 0o600))
	kept, err := store.Restore(t.Context(), dir, backup, at.Add(time.Hour))
	storeOK(t, err)
	content, err := os.ReadFile(kept)
	storeOK(t, err)

	if string(content) != "broken beyond repair" {
		t.Errorf("the broken database was not kept: %q", content)
	}

	if got := queryText(t, openDB(t, dir), "SELECT name FROM libraries"); got != "Before the backup" {
		t.Errorf("restored = %q", got)
	}
}

func TestBackupSettings(t *testing.T) {
	for body, want := range map[string]int{"": 7, "backup:\n  keep: 0\n": 0, "backup:\n  keep: 30\n": 30} {
		cleanAlmagestEnv(t)

		if body != "" {
			t.Setenv("ALMAGEST_CONFIG", writeConfig(t, body))
		}

		got, err := config.Load()

		if err != nil || got.BackupKeep != want {
			t.Errorf("%q: keep = %d %v, want %d", body, got.BackupKeep, err, want)
		}
	}

	for _, body := range []string{"backup:\n  keep: -1\n", "backup:\n  keep: 1001\n", "backup:\n  keep: many\n", "backup:\n  keep: 1.5\n", "backup:\n  every: 1h\n"} {
		cleanAlmagestEnv(t)
		t.Setenv("ALMAGEST_CONFIG", writeConfig(t, body))

		if _, err := config.Load(); err == nil {
			t.Errorf("%q was accepted", body)
		}
	}
}

func TestBackupAndRestoreCommands(t *testing.T) {
	c := newCommandTest(t, "backup:\n  keep: 2\n")
	// Without a database there is nothing to copy, and none is made.
	c.run(t, 1, "backup")
	db, _ := storeTestDB(t, c.dataDir)
	catalogExec(t, db, "INSERT INTO libraries (id, name, kind, created_at) VALUES ('l', 'First', 'EBOOK', '"+catalogTime+"')")
	out, _ := c.run(t, 0, "backup")
	path := ""

	for _, field := range strings.Fields(out) {
		if strings.HasSuffix(field, ".db") {
			path = field
		}
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("backup printed %q: %v", out, err)
	}

	catalogExec(t, db, "UPDATE libraries SET name = 'Second'")
	storeOK(t, db.Close())
	out, _ = c.run(t, 0, "restore", path)

	for _, words := range []string{"before-restore", "sign-ins and app passwords have ended", "blocked"} {
		if !strings.Contains(out, words) {
			t.Errorf("restore says %q, without %q", out, words)
		}
	}

	if got := queryText(t, openDB(t, c.dataDir), "SELECT name FROM libraries"); got != "First" {
		t.Errorf("after restore = %q", got)
	}

	c.run(t, 2, "restore")
	c.run(t, 2, "restore", "one", "two")
	c.run(t, 2, "backup", "extra")
	_, errOut := c.run(t, 1, "restore", filepath.Join(c.dataDir, "nothing.db"))

	if errOut == "" {
		t.Error("a failed restore says nothing")
	}
}
