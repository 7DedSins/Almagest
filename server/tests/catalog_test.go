package tests

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/store"
)

const catalogTime = "2026-12-28T00:00:00Z"

const catalogInsertFile = `INSERT INTO files
	(id, source_id, path, size, change_tag, format, sha256, duration_seconds, presence, first_seen_at, last_seen_at)
	VALUES (?, ?, ?, 10, 'tag', ?, ?, ?, 'PRESENT', '` + catalogTime + `', '` + catalogTime + `')`

const catalogInsertPart = "INSERT INTO edition_files (file_id, edition_id, position) VALUES (?, ?, ?)"

// catalogDB gives a new database with all tables, library "l", source "s" and user "ann".
func catalogDB(t *testing.T) *sql.DB {
	t.Helper()
	db, path := snapshotDB(t, testDir(t))
	logger, _ := snapshotLogger()
	applied, err := store.Migrate(db, path, logger)

	if err != nil || !slices.Equal(applied, []string{"0000_empty", "0001_init", "0002_catalog", "0003_reading", "0004_accounts", "0005_browse", "0006_library_origin", "0007_account_email", "0008_folders"}) {
		t.Fatalf("applied = %v, error = %v", applied, err)
	}

	snapshotExec(t, db, `INSERT INTO libraries (id, name, kind, created_at) VALUES ('l', 'Library', 'EBOOK', '`+catalogTime+`');
		INSERT INTO sources (id, library_id, driver, display_name, state) VALUES ('s', 'l', 'fs', 'Main', 'OK');
		INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('ann', 'ann', 'hash-ann', 'owner', '`+catalogTime+`')`)
	return db
}

func catalogExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()

	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("%s with %v: %v", query, args, err)
	}
}

// catalogRefuse checks that SQLite refuses the statement for the reason in want, for example "CHECK constraint failed".
func catalogRefuse(t *testing.T, db *sql.DB, want, query string, args ...any) {
	t.Helper()

	if _, err := db.Exec(query, args...); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("%s with %v: error = %v, want %q", query, args, err, want)
	}
}

func catalogBook(t *testing.T, db *sql.DB, id string) {
	t.Helper()
	catalogExec(t, db, "INSERT INTO books (id, library_id, title, sort_title, added_at) VALUES (?, 'l', ?, ?, ?)", id, id, id, catalogTime)
}

func catalogEdition(t *testing.T, db *sql.DB, id, book, format string) {
	t.Helper()
	catalogExec(t, db, "INSERT INTO editions (id, book_id, format, added_at) VALUES (?, ?, ?, ?)", id, book, format, catalogTime)
}

const catalogInsertProgress = `INSERT INTO progress
	(user_id, edition_id, form, locator, total_progression, version, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, '` + catalogTime + `')`

// TestCatalogTwoEditionsTwoPositions checks that the EPUB and the PDF of one book each keep their own place.
func TestCatalogTwoEditionsTwoPositions(t *testing.T) {
	db := catalogDB(t)
	catalogBook(t, db, "b")
	catalogEdition(t, db, "epub", "b", "EPUB")
	catalogEdition(t, db, "pdf", "b", "PDF")
	catalogExec(t, db, catalogInsertProgress, "ann", "epub", "ORIGINAL", `{"href":"one"}`, 0.25, 1)
	catalogExec(t, db, catalogInsertProgress, "ann", "pdf", "ORIGINAL", `{"href":"two"}`, 0.75, 1)

	const positions = `SELECT json_group_array(json_array(edition_id, form, json_extract(locator, '$.href'), total_progression, version))
		FROM (SELECT * FROM progress WHERE user_id = 'ann' ORDER BY edition_id, form)`
	snapshotValue(t, db.QueryRow(positions), `[["epub","ORIGINAL","one",0.25,1],["pdf","ORIGINAL","two",0.75,1]]`)
	snapshotExec(t, db, `UPDATE progress SET locator = '{"href":"three"}', total_progression = 0.5, version = 2
		WHERE user_id = 'ann' AND edition_id = 'epub' AND form = 'ORIGINAL'`)
	snapshotValue(t, db.QueryRow(positions), `[["epub","ORIGINAL","three",0.5,2],["pdf","ORIGINAL","two",0.75,1]]`)
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM progress"), 2)
	catalogRefuse(t, db, "UNIQUE constraint failed", catalogInsertProgress, "ann", "epub", "ORIGINAL", "{}", 0.125, 1)
	catalogExec(t, db, catalogInsertProgress, "ann", "epub", "CONVERTED", `{"href":"converted"}`, 0.125, 1)
	snapshotValue(t, db.QueryRow(positions), `[["epub","CONVERTED","converted",0.125,1],["epub","ORIGINAL","three",0.5,2],["pdf","ORIGINAL","two",0.75,1]]`)
}

// TestCatalogAudiobook30Files checks the order, the chapters and a place in seconds of an audiobook made of 30 files.
func TestCatalogAudiobook30Files(t *testing.T) {
	db := catalogDB(t)
	catalogBook(t, db, "b")
	catalogEdition(t, db, "audio", "b", "MP3")
	want := make([]string, 30)

	for i := range want {
		want[i] = fmt.Sprintf("f%d.mp3", i+1)
	}

	// A step of 7 visits each of the 30 positions once before repeating.
	for i := range want {
		part := (i*7+11)%len(want) + 1
		id := fmt.Sprintf("f%d", part)
		catalogExec(t, db, catalogInsertFile, id, "s", want[part-1], "MP3", nil, 60.5)
		catalogExec(t, db, catalogInsertPart, id, "audio", part)
	}

	snapshotValue(t, db.QueryRow(`SELECT group_concat(path, '|') FROM (
		SELECT f.path FROM edition_files ef JOIN files f ON f.id = ef.file_id
		WHERE ef.edition_id = 'audio' ORDER BY ef.position)`), strings.Join(want, "|"))
	snapshotValue(t, db.QueryRow("SELECT SUM(duration_seconds) FROM files"), 1815.0)
	snapshotExec(t, db, `INSERT INTO chapters (file_id, position, title, start_seconds)
		VALUES ('f12', 2, 'Second', 33.25), ('f2', 1, 'Opening', 0), ('f12', 1, 'First', 10.5)`)
	snapshotValue(t, db.QueryRow(`SELECT json_group_array(json_array(file_id, position, title, start_seconds)) FROM (
		SELECT c.* FROM chapters c JOIN edition_files ef USING (file_id)
		WHERE ef.edition_id = 'audio' ORDER BY ef.position, c.position)`),
		`[["f2",1,"Opening",0.0],["f12",1,"First",10.5],["f12",2,"Second",33.25]]`)

	progression := (11*60.5 + 33.25) / (30 * 60.5)
	locator := fmt.Sprintf(`{"href":"f12","type":"audio/mpeg","locations":{"fragments":["t=33.25"],"totalProgression":%g}}`, progression)
	catalogExec(t, db, catalogInsertProgress, "ann", "audio", "ORIGINAL", locator, progression, 1)
	snapshotValue(t, db.QueryRow(`SELECT CAST(substr(json_extract(locator, '$.locations.fragments[0]'), 3) AS REAL)
		FROM progress WHERE user_id = 'ann' AND edition_id = 'audio' AND form = 'ORIGINAL'`), 33.25)
	snapshotValue(t, db.QueryRow("SELECT locator FROM progress"), locator)
	snapshotValue(t, db.QueryRow("SELECT total_progression FROM progress"), progression)
}

// TestCatalogAudiobook1500Files checks one audiobook cut into 1,500 files in the folders CD1 to CD20,
// with a second copy of every file in another source.
func TestCatalogAudiobook1500Files(t *testing.T) {
	db := catalogDB(t)
	catalogBook(t, db, "b")
	catalogEdition(t, db, "audio", "b", "MP3")
	snapshotExec(t, db, `INSERT INTO sources (id, library_id, driver, display_name, state)
		VALUES ('copy', 'l', 'fs', 'Copy', 'OK')`)
	tx, err := db.Begin()

	if err != nil {
		t.Fatal(err)
	}

	defer tx.Rollback()
	addFile, err := tx.Prepare(catalogInsertFile)

	if err != nil {
		t.Fatal(err)
	}

	defer addFile.Close()
	addPart, err := tx.Prepare(catalogInsertPart)

	if err != nil {
		t.Fatal(err)
	}

	defer addPart.Close()
	var total, at700 float64
	paths := make([]string, 1500)

	for i := range paths {
		part := i + 1
		paths[i] = fmt.Sprintf("CD%d/f%d.mp3", i/75+1, part)
		duration := 30.5 + float64(part%7)

		if part == 700 {
			at700 = total + 12
		}

		total += duration

		for _, source := range []string{"s", "copy"} {
			id := fmt.Sprintf("%s-%d", source, part)

			if _, err := addFile.Exec(id, source, paths[i], "MP3", nil, duration); err != nil {
				t.Fatalf("insert file %s: %v", id, err)
			}

			if _, err := addPart.Exec(id, "audio", part); err != nil {
				t.Fatalf("insert part %s: %v", id, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	snapshotValue(t, db.QueryRow("SELECT COUNT(DISTINCT position) FROM edition_files WHERE edition_id = 'audio'"), 1500)
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM files"), 3000)
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM edition_files WHERE edition_id = 'audio'"), 3000)
	snapshotValue(t, db.QueryRow(`SELECT COUNT(*) FROM (
		SELECT ef.position FROM edition_files ef JOIN files f ON f.id = ef.file_id
		WHERE ef.edition_id = 'audio' GROUP BY ef.position
		HAVING COUNT(*) != 2 OR COUNT(DISTINCT f.source_id) != 2
			OR COUNT(DISTINCT f.path) != 1 OR COUNT(DISTINCT f.duration_seconds) != 1)`), 0)

	// Two copies at position 700 describe one part, so group by position before adding the lengths.
	// Missing files count too: the book does not get shorter while a disk is off.
	const parts = `WITH parts AS (
		SELECT ef.position, MIN(f.path) AS path, MIN(f.duration_seconds) AS duration
		FROM edition_files ef JOIN files f ON f.id = ef.file_id
		WHERE ef.edition_id = 'audio' GROUP BY ef.position) `
	checkParts := func() {
		t.Helper()
		snapshotValue(t, db.QueryRow(parts+"SELECT SUM(duration) FROM parts"), total)
		numbered := make([]string, len(paths))

		for i, path := range paths {
			numbered[i] = fmt.Sprintf("%d:%s", i+1, path)
		}

		snapshotValue(t, db.QueryRow(parts+`SELECT group_concat(position || ':' || path, '|')
			FROM (SELECT position, path FROM parts ORDER BY position)`), strings.Join(numbered, "|"))
	}

	checkParts()
	snapshotValue(t, db.QueryRow(parts+"SELECT SUM(duration) + 12 FROM parts WHERE position < 700"), at700)

	// File 120 has no chapter start of its own. The last start before it, in file 100, is the right one.
	snapshotExec(t, db, `INSERT INTO chapters (file_id, position, title, start_seconds)
		VALUES ('s-140', 1, 'Next', 5), ('s-100', 1, 'Current', 8)`)
	snapshotValue(t, db.QueryRow(`SELECT json_array(ef.position, c.title, c.start_seconds)
		FROM chapters c JOIN edition_files ef USING (file_id)
		WHERE ef.edition_id = 'audio' AND (ef.position < ? OR (ef.position = ? AND c.start_seconds <= ?))
		ORDER BY ef.position DESC, c.start_seconds DESC LIMIT 1`, 120, 120, 12), `[100,"Current",8.0]`)

	snapshotExec(t, db, "UPDATE files SET presence = 'MISSING' WHERE id = 's-700'")
	snapshotValue(t, db.QueryRow("SELECT presence FROM files WHERE id = 's-700'"), "MISSING")
	snapshotValue(t, db.QueryRow("SELECT presence FROM files WHERE id = 'copy-700'"), "PRESENT")
	checkParts()

	// Now both copies of file 700 are gone. Every other file keeps its number and its time.
	snapshotExec(t, db, "UPDATE files SET presence = 'MISSING' WHERE id = 'copy-700'")
	checkParts()
}

// TestCatalogSameFileInTwoSources checks that two copies of a file are one book, and that the second is found when the first is gone.
func TestCatalogSameFileInTwoSources(t *testing.T) {
	db := catalogDB(t)
	catalogBook(t, db, "b")
	catalogEdition(t, db, "e", "b", "EPUB")
	snapshotExec(t, db, `INSERT INTO sources (id, library_id, driver, display_name, state)
		VALUES ('copy', 'l', 'fs', 'Copy', 'OK')`)
	catalogExec(t, db, catalogInsertFile, "first", "s", "book.epub", "EPUB", "same-hash", nil)
	catalogExec(t, db, catalogInsertFile, "second", "copy", "book.epub", "EPUB", "same-hash", nil)
	catalogExec(t, db, catalogInsertPart, "first", "e", 1)
	catalogExec(t, db, catalogInsertPart, "second", "e", 1)
	catalogRefuse(t, db, "UNIQUE constraint failed", catalogInsertFile, "third", "s", "book.epub", "EPUB", "same-hash", nil)
	snapshotExec(t, db, "UPDATE files SET presence = 'MISSING' WHERE id = 'first'")
	snapshotValue(t, db.QueryRow(`SELECT json_group_array(json_array(id, presence)) FROM (
		SELECT f.id, f.presence FROM files f JOIN edition_files ef ON f.id = ef.file_id
		JOIN editions e ON e.id = ef.edition_id JOIN books b ON b.id = e.book_id
		JOIN sources s ON s.id = f.source_id
		WHERE b.id = 'b' AND e.id = 'e' AND ef.position = 1 AND b.library_id = s.library_id
			AND f.path = 'book.epub' AND f.sha256 = 'same-hash' ORDER BY f.id)`),
		`[["first","MISSING"],["second","PRESENT"]]`)
}

// TestCatalogEveryFormat checks that no format is refused. The old table accepted only EPUB and PDF.
func TestCatalogEveryFormat(t *testing.T) {
	db := catalogDB(t)
	catalogBook(t, db, "b")

	// Each name from the Go format list must be accepted in both tables.
	for _, f := range format.All() {
		catalogEdition(t, db, f.Name, "b", f.Name)
		catalogExec(t, db, catalogInsertFile, f.Name, "s", f.Name, f.Name, nil, nil)
		catalogExec(t, db, catalogInsertPart, f.Name, f.Name, 1)
		snapshotValue(t, db.QueryRow(`SELECT e.format || '/' || f.format FROM editions e
			JOIN edition_files ef ON ef.edition_id = e.id JOIN files f ON f.id = ef.file_id WHERE e.id = ?`, f.Name),
			f.Name+"/"+f.Name)
	}

	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM files"), len(format.All()))
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM editions"), len(format.All()))
}

const catalogInsertUser = "INSERT INTO users (id, username, password_hash, role, created_at, disabled_at) VALUES (?, ?, ?, ?, ?, ?)"
const catalogInsertSession = `INSERT INTO credentials
	(id, user_id, kind, secret_hash, label, scopes, created_at, last_used_at, expires_at, revoked_at)
	VALUES (?, ?, 'session', ?, 'Browser', 'read', ?, ?, ?, NULL)`

// TestCatalogDeleteUser checks that deleting Ann removes her rows and leaves every value of Bob's rows as it was.
func TestCatalogDeleteUser(t *testing.T) {
	db := catalogDB(t)
	catalogBook(t, db, "b")
	catalogEdition(t, db, "e", "b", "EPUB")
	catalogExec(t, db, catalogInsertFile, "f", "s", "title.epub", "EPUB", nil, nil)
	catalogExec(t, db, catalogInsertPart, "f", "e", 1)
	catalogExec(t, db, catalogInsertUser, "bob", "Bob", "hash-bob", "reader", catalogTime, nil)

	for _, user := range []string{"ann", "bob"} {
		catalogExec(t, db, catalogInsertSession, "session-"+user, user, "secret-"+user, catalogTime, nil, nil)
		catalogExec(t, db, catalogInsertProgress, user, "e", "ORIGINAL", `{"href":"chapter"}`, 0.5, 2)
		catalogExec(t, db, `INSERT INTO book_state (user_id, book_id, status, favorited_at, started_at, updated_at)
			VALUES (?, 'b', 'READING', ?, ?, ?)`, user, catalogTime, catalogTime, catalogTime)
	}

	snapshotExec(t, db, "DELETE FROM users WHERE id = 'ann'")
	snapshotValue(t, db.QueryRow(`SELECT json_group_array(json_array(id, username, password_hash, role, created_at, disabled_at))
		FROM users`), `[["bob","Bob","hash-bob","reader","`+catalogTime+`",null]]`)
	snapshotValue(t, db.QueryRow(`SELECT json_group_array(json_array(id, user_id, kind, secret_hash, label, scopes,
		created_at, last_used_at, expires_at, revoked_at)) FROM credentials`),
		`[["session-bob","bob","session","secret-bob","Browser","read","`+catalogTime+`",null,null,null]]`)
	snapshotValue(t, db.QueryRow(`SELECT json_group_array(json_array(user_id, edition_id, form, locator,
		total_progression, version, content_stamp, device_label, updated_at)) FROM progress`),
		`[["bob","e","ORIGINAL","{\"href\":\"chapter\"}",0.5,2,null,null,"`+catalogTime+`"]]`)
	snapshotValue(t, db.QueryRow(`SELECT json_group_array(json_array(user_id, book_id, status, favorited_at,
		started_at, finished_at, updated_at)) FROM book_state`),
		`[["bob","b","READING","`+catalogTime+`","`+catalogTime+`",null,"`+catalogTime+`"]]`)
	snapshotValue(t, db.QueryRow(`SELECT json_group_array(json_array(b.id, e.id, f.id, f.path, ef.position))
		FROM books b JOIN editions e ON e.book_id = b.id JOIN edition_files ef ON ef.edition_id = e.id
		JOIN files f ON f.id = ef.file_id`), `[["b","e","f","title.epub",1]]`)
}

// TestCatalogReadingStateProtectsBook checks that SQLite refuses to delete a book while a reader has a place or a status in it.
func TestCatalogReadingStateProtectsBook(t *testing.T) {
	db := catalogDB(t)

	for _, id := range []string{"with-progress", "with-state", "free"} {
		catalogBook(t, db, id)
		catalogEdition(t, db, id, id, "EPUB")
	}

	catalogExec(t, db, catalogInsertProgress, "ann", "with-progress", "ORIGINAL", "{}", 0.25, 1)
	catalogExec(t, db, "INSERT INTO book_state (user_id, book_id, updated_at) VALUES ('ann', 'with-state', ?)", catalogTime)
	catalogExec(t, db, catalogInsertFile, "f", "s", "free.epub", "EPUB", nil, nil)
	catalogExec(t, db, catalogInsertPart, "f", "free", 1)
	catalogRefuse(t, db, "FOREIGN KEY constraint failed", "DELETE FROM books WHERE id = 'with-progress'")
	catalogRefuse(t, db, "FOREIGN KEY constraint failed", "DELETE FROM books WHERE id = 'with-state'")
	catalogRefuse(t, db, "FOREIGN KEY constraint failed", "DELETE FROM editions WHERE id = 'with-progress'")
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM books"), 3)
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM editions"), 3)
	snapshotValue(t, db.QueryRow(`SELECT p.total_progression FROM progress p JOIN editions e ON e.id = p.edition_id
		JOIN books b ON b.id = e.book_id WHERE p.user_id = 'ann' AND e.id = 'with-progress' AND b.id = 'with-progress'`), 0.25)
	snapshotValue(t, db.QueryRow(`SELECT bs.status FROM book_state bs JOIN books b ON b.id = bs.book_id
		WHERE bs.user_id = 'ann' AND b.id = 'with-state'`), "UNREAD")
	snapshotExec(t, db, "DELETE FROM books WHERE id = 'free'")
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM books WHERE id = 'free'"), 0)
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM editions WHERE book_id = 'free'"), 0)
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM edition_files"), 0)
	snapshotValue(t, db.QueryRow("SELECT path FROM files WHERE id = 'f'"), "free.epub")
}

// TestCatalogUpgradeKeepsAccounts upgrades a database made by the version before 0002_catalog.
func TestCatalogUpgradeKeepsAccounts(t *testing.T) {
	db, path := snapshotDB(t, testDir(t))
	files := fstest.MapFS{}

	for _, name := range []string{"0000_empty.sql", "0001_init.sql"} {
		body, err := os.ReadFile(filepath.Join("..", "internal", "store", "migrations", name))

		if err != nil {
			t.Fatal(err)
		}

		files[name] = &fstest.MapFile{Data: body}
	}

	upgradeFrom(t, db, path, files, "0000_empty", "0001_init")
	catalogExec(t, db, catalogInsertUser, "ann", "Ann", "hash-ann", "owner", catalogTime, nil)
	catalogExec(t, db, catalogInsertUser, "bob", "Bob", "hash-bob", "reader", catalogTime, "2026-12-28T01:00:00Z")
	catalogExec(t, db, catalogInsertSession, "session-ann", "ann", "session-hash", catalogTime,
		"2026-12-28T00:30:00Z", "2026-12-29T00:00:00Z")
	logger, _ := snapshotLogger()
	applied, err := store.Migrate(db, path, logger)

	if err != nil || !slices.Equal(applied, []string{"0002_catalog", "0003_reading", "0004_accounts", "0005_browse", "0006_library_origin", "0007_account_email", "0008_folders"}) {
		t.Fatalf("applied = %v, error = %v", applied, err)
	}

	snapshotValue(t, db.QueryRow(`SELECT json_group_array(json_array(id, username, password_hash, role, created_at, disabled_at))
		FROM (SELECT * FROM users ORDER BY id)`),
		`[["ann","Ann","hash-ann","owner","`+catalogTime+`",null],["bob","Bob","hash-bob","reader","`+catalogTime+`","2026-12-28T01:00:00Z"]]`)
	snapshotValue(t, db.QueryRow(`SELECT json_group_array(json_array(id, user_id, kind, secret_hash, label, scopes, created_at,
		last_used_at, expires_at, revoked_at)) FROM credentials`),
		`[["session-ann","ann","session","session-hash","Browser","read","`+catalogTime+`","2026-12-28T00:30:00Z","2026-12-29T00:00:00Z",null]]`)
	snap := expectSnapshot(t, path, "0002_catalog")
	old, err := sql.Open("sqlite", snap)

	if err != nil {
		t.Fatal(err)
	}

	defer old.Close()
	snapshotValue(t, old.QueryRow("SELECT COUNT(*) FROM pragma_table_info('files') WHERE name = 'book_id'"), 1)
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM pragma_foreign_key_check"), 0)

	fresh := catalogDB(t)
	const schema = `SELECT json_group_array(json_array(type, name, sql))
		FROM (SELECT type, name, sql FROM sqlite_master ORDER BY type, name)`
	var want string

	if err := fresh.QueryRow(schema).Scan(&want); err != nil {
		t.Fatal(err)
	}

	snapshotValue(t, db.QueryRow(schema), want)
}

// TestCatalogOldTablesLinkToNewOnes checks the tables that 0002_catalog did not touch. They were made for the first
// books and sources tables, and must work with the new ones: a good link is saved and a wrong one is refused.
func TestCatalogOldTablesLinkToNewOnes(t *testing.T) {
	db := catalogDB(t)
	catalogBook(t, db, "b")
	snapshotExec(t, db, `INSERT INTO people (id, name, sort_name) VALUES ('p', 'Frank Herbert', 'Herbert, Frank');
		INSERT INTO series (id, name) VALUES ('d', 'Dune');
		INSERT INTO subjects (id, name) VALUES ('sf', 'Science fiction');
		INSERT INTO shelves (id, source_id, path, name) VALUES ('shelf', 's', 'Herbert', 'Herbert')`)

	for _, tc := range []struct {
		query string
		good  string
	}{
		{"INSERT INTO book_people (book_id, person_id) VALUES (?, 'p')", "b"},
		{"INSERT INTO book_series (book_id, series_id) VALUES (?, 'd')", "b"},
		{"INSERT INTO book_subjects (book_id, subject_id) VALUES (?, 'sf')", "b"},
		{"INSERT INTO shelf_books (shelf_id, book_id) VALUES ('shelf', ?)", "b"},
		{"INSERT INTO shelves (id, source_id, path, name) VALUES ('second', ?, 'Asimov', 'Asimov')", "s"},
		{"INSERT INTO scan_runs (id, source_id, started_at) VALUES ('run', ?, '" + catalogTime + "')", "s"},
	} {
		catalogRefuse(t, db, "FOREIGN KEY constraint failed", tc.query, "missing")
		catalogExec(t, db, tc.query, tc.good)
	}
}

// TestCatalogRefusesBadValues checks the rules inside the tables.
func TestCatalogRefusesBadValues(t *testing.T) {
	db := catalogDB(t)
	catalogBook(t, db, "b")
	catalogEdition(t, db, "e", "b", "EPUB")
	catalogExec(t, db, catalogInsertFile, "f", "s", "title.epub", "EPUB", nil, nil)
	catalogExec(t, db, catalogInsertProgress, "ann", "e", "ORIGINAL", "{}", 0.25, 1)
	catalogExec(t, db, "INSERT INTO book_state (user_id, book_id, updated_at) VALUES ('ann', 'b', ?)", catalogTime)

	for _, tc := range []struct {
		name  string
		query string
		want  string
	}{
		{"settings", "UPDATE sources SET settings = '{' WHERE id = 's'", "CHECK constraint failed"},
		{"locator", "UPDATE progress SET locator = '{'", "CHECK constraint failed"},
		{"progression", "UPDATE progress SET total_progression = 1.5", "CHECK constraint failed"},
		{"version", "UPDATE progress SET version = 0", "CHECK constraint failed"},
		{"position", "INSERT INTO edition_files (file_id, edition_id, position) VALUES ('f', 'e', 0)", "CHECK constraint failed"},
		{"start_seconds", "INSERT INTO chapters (file_id, position, title, start_seconds) VALUES ('f', 1, 'Start', -1)", "CHECK constraint failed"},
		{"form", "UPDATE progress SET form = 'UNKNOWN'", "CHECK constraint failed"},
		{"status", "UPDATE book_state SET status = 'UNKNOWN'", "CHECK constraint failed"},
		{"library", "UPDATE books SET library_id = 'missing' WHERE id = 'b'", "FOREIGN KEY constraint failed"},
		// STRICT refuses these. An ordinary SQLite table accepts all three.
		{"text as number", "UPDATE progress SET version = 'abc'", "cannot store TEXT value in INTEGER column"},
		{"bytes as path", "UPDATE files SET path = x'616263'", "cannot store BLOB value in TEXT column"},
		{"empty id", "INSERT INTO libraries (name, kind, created_at) VALUES ('No id', 'EBOOK', '')", "NOT NULL constraint failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			catalogRefuse(t, db, tc.want, tc.query)
		})
	}
}
