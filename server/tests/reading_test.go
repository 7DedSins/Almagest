package tests

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/store"
)

var firstReaders = map[string]int{"EPUB": 1, "PDF": 1}

// contentSetup gives a library of ebooks with the source "main" and these files in it.
func contentSetup(t *testing.T, paths ...string) (*sql.DB, *store.Catalog, store.Source) {
	t.Helper()
	db, c := storeTestDB(t, testDir(t))
	s := storeTestLibrary(t, c, format.Ebook)
	saveFound(t, c, s.ID, "tag", paths...)

	return db, c, s
}

// saveFound saves files as a scan does it. The format comes from the name.
func saveFound(t *testing.T, c *store.Catalog, sourceID, tag string, paths ...string) {
	t.Helper()
	var found []store.FoundFile

	for _, name := range paths {
		f, known := format.ByName(name)

		if !known {
			t.Fatalf("%q is no book", name)
		}

		found = append(found, store.FoundFile{Path: name, Size: 10, Tag: tag, Format: f.Name})
	}

	_, err := c.SaveFiles(t.Context(), sourceID, found)
	storeOK(t, err)
}

// fileAt gives the saved file with this path.
func fileAt(t *testing.T, c *store.Catalog, sourceID, name string) store.File {
	t.Helper()

	for _, file := range storeFiles(t, c, sourceID) {
		if file.Path == name {
			return file
		}
	}

	t.Fatalf("no file %q", name)
	return store.File{}
}

// saveTitle saves that a file was opened and that this is its title.
func saveTitle(t *testing.T, c *store.Catalog, file store.File, title string) {
	t.Helper()
	storeOK(t, c.SaveContent(t.Context(), file.ID, file.Tag, store.FileContent{Version: 1, Book: store.Book{Title: title}}))
}

// booksWithFiles gives one line for each file of a book: title, format of the edition, position and path.
const booksWithFiles = `SELECT COALESCE(group_concat(line, '; '), '') FROM (
	SELECT b.title || ' ' || e.format || ' ' || ef.position || ' ' || f.path AS line
	FROM books b JOIN editions e ON e.book_id = b.id JOIN edition_files ef ON ef.edition_id = e.id JOIN files f ON f.id = ef.file_id
	ORDER BY f.path)`

func unreadPaths(t *testing.T, c *store.Catalog, sourceID string, versions map[string]int, after string, limit int) []string {
	t.Helper()
	files, err := c.Unread(t.Context(), sourceID, versions, after, limit)
	storeOK(t, err)
	paths := make([]string, 0, len(files))

	for _, file := range files {
		paths = append(paths, file.Path)
	}

	return paths
}

func wantUnread(t *testing.T, c *store.Catalog, sourceID string, versions map[string]int, want ...string) {
	t.Helper()

	if got := unreadPaths(t, c, sourceID, versions, "", 100); !slices.Equal(got, want) {
		t.Errorf("Unread = %q, want %q", got, want)
	}

	count, err := c.CountUnread(t.Context(), sourceID, versions)

	if err != nil || count != len(want) {
		t.Errorf("CountUnread = %d, %v, want %d", count, err, len(want))
	}
}

func TestUnreadFiles(t *testing.T) {
	db, c, s := contentSetup(t, "a.epub", "b.pdf", "c.mobi", "gone.epub", "once.epub", "z.epub")
	other := storeTestSource(t, c, s.LibraryID, "other")
	saveFound(t, c, other.ID, "tag", "elsewhere.epub")
	catalogExec(t, db, "UPDATE files SET presence = 'MISSING' WHERE path = 'gone.epub'")
	catalogExec(t, db, "UPDATE files SET presence = 'ABSENT_ONCE' WHERE path = 'once.epub'")

	// There is no reader for MOBI in the list, and files that are not there cannot be opened.
	wantUnread(t, c, s.ID, firstReaders, "a.epub", "b.pdf", "z.epub")
	wantUnread(t, c, s.ID, nil)
	wantUnread(t, c, s.ID, map[string]int{})
	saveTitle(t, c, fileAt(t, c, s.ID, "a.epub"), "A")
	saveTitle(t, c, fileAt(t, c, s.ID, "b.pdf"), "B")
	wantUnread(t, c, s.ID, firstReaders, "z.epub")
	// A newer reader for EPUB wants to see the EPUB again, but not the PDF.
	wantUnread(t, c, s.ID, map[string]int{"EPUB": 2, "PDF": 1}, "a.epub", "z.epub")
	// Reader 2 has seen it now, so it is done.
	storeOK(t, c.SaveContent(t.Context(), fileAt(t, c, s.ID, "a.epub").ID, "tag", store.FileContent{Version: 2, Book: store.Book{Title: "A"}}))
	wantUnread(t, c, s.ID, map[string]int{"EPUB": 2, "PDF": 1}, "z.epub")
	// An older Almagest leaves a file alone that a newer one has read.
	wantUnread(t, c, s.ID, map[string]int{"EPUB": 0, "PDF": 1})

	// The same file again changes nothing. A changed one is opened again.
	saveFound(t, c, s.ID, "tag", "a.epub", "b.pdf")
	wantUnread(t, c, s.ID, firstReaders, "z.epub")
	saveFound(t, c, s.ID, "new tag", "b.pdf")
	wantUnread(t, c, s.ID, firstReaders, "b.pdf", "z.epub")

	_, err := c.Unread(t.Context(), "nothing", firstReaders, "", 10)
	_, countErr := c.CountUnread(t.Context(), "nothing", firstReaders)

	if !errors.Is(err, store.ErrNotFound) || !errors.Is(countErr, store.ErrNotFound) {
		t.Errorf("an unknown source gave %v and %v, want ErrNotFound", err, countErr)
	}

	if _, err := c.Unread(t.Context(), s.ID, firstReaders, "", 0); err == nil {
		t.Error("a limit of 0 gave no error")
	}
}

// TestUnreadPages goes through all files with two at a time. Odd names must neither stop it nor come twice.
func TestUnreadPages(t *testing.T) {
	// `b\z.epub` is the last name of the second page. It is saved as `b\\z.epub`, and the next one, "b\xff.epub", as `b\xFF.epub`. Compared with the
	// real name instead of the saved one, the next one would be left out.
	names := []string{"a.epub", `b\z.epub`, "b\xff.epub", "b/d.epub", "É.epub", "z z.epub", "Z.epub"}
	_, c, s := contentSetup(t, names...)
	var got []string
	after := ""

	for range 10 {
		page := unreadPaths(t, c, s.ID, firstReaders, after, 2)

		if len(page) == 0 {
			break
		}

		if len(page) > 2 {
			t.Fatalf("a page has %d files, want at most 2", len(page))
		}

		got = append(got, page...)
		after = page[len(page)-1]
	}

	slices.Sort(got)
	slices.Sort(names)

	if !slices.Equal(got, names) {
		t.Errorf("all pages together = %q, want %q", got, names)
	}
}

func TestSaveContentMakesBooks(t *testing.T) {
	db, c, s := contentSetup(t, "Herbert/Dune.epub", "Herbert/Dune.pdf", "bad.epub")
	epub, pdf, bad := fileAt(t, c, s.ID, "Herbert/Dune.epub"), fileAt(t, c, s.ID, "Herbert/Dune.pdf"), fileAt(t, c, s.ID, "bad.epub")
	saveTitle(t, c, epub, "Dune")
	saveTitle(t, c, pdf, "Dune")
	storeOK(t, c.SaveContent(t.Context(), bad.ID, "tag", store.FileContent{Version: 1, Problem: "no \xff end", Book: store.Book{Title: "bad"}}))
	// Two files with one title are two books. A bad file has a book too, so people see it.
	const want = "Dune EPUB 1 Herbert/Dune.epub; Dune PDF 1 Herbert/Dune.pdf; bad EPUB 1 bad.epub"
	snapshotValue(t, db.QueryRow(booksWithFiles), want)
	snapshotValue(t, db.QueryRow("SELECT COUNT(DISTINCT id) FROM books WHERE library_id = ?", s.LibraryID), 3)
	snapshotValue(t, db.QueryRow("SELECT group_concat(COALESCE(meta_error, '-') || read_version, ' ') FROM (SELECT * FROM files ORDER BY path)"), "-1 -1 no \uFFFD end1")

	// Once more changes nothing. That happens when the program was killed right after the saving.
	saveTitle(t, c, epub, "Dune")
	snapshotValue(t, db.QueryRow(booksWithFiles), want)
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM books"), 3)
}

// TestSaveContentKeepsReader changes a file whose book has a reading place, a status and a title that the owner edited.
func TestSaveContentKeepsReader(t *testing.T) {
	db, c, s := contentSetup(t, "a.epub")
	content := store.FileContent{Version: 1, Book: store.Book{Title: "Old", Publisher: "Old House"}}
	file := fileAt(t, c, s.ID, "a.epub")
	storeOK(t, c.SaveContent(t.Context(), file.ID, file.Tag, content))
	catalogExec(t, db, "UPDATE books SET title = 'My title', locked_fields = 'title'")
	catalogExec(t, db, "INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('ann', 'ann', 'hash', 'owner', ?)", catalogTime)
	catalogExec(t, db, "INSERT INTO progress (user_id, edition_id, form, locator, total_progression, version, updated_at) SELECT 'ann', id, 'ORIGINAL', '{}', 0.5, 1, ? FROM editions", catalogTime)
	catalogExec(t, db, "INSERT INTO book_state (user_id, book_id, updated_at) SELECT 'ann', id, ? FROM books", catalogTime)
	const ids = "SELECT b.id || ' ' || e.id || ' ' || p.total_progression || ' ' || s.status FROM books b JOIN editions e ON e.book_id = b.id JOIN progress p ON p.edition_id = e.id JOIN book_state s ON s.book_id = b.id"
	var before string
	storeOK(t, db.QueryRow(ids).Scan(&before))
	const book = "SELECT title || '|' || publisher || '|' || COALESCE(f.meta_error, '') FROM books, files f"
	snapshotValue(t, db.QueryRow(book), "My title|Old House|")

	// The new file is broken. Nobody knows anything new about the book, so it stays as it is.
	saveFound(t, c, s.ID, "second", "a.epub")
	broken := store.FileContent{Version: 1, Problem: "cut in half", Book: store.Book{Title: "a"}}
	storeOK(t, c.SaveContent(t.Context(), file.ID, "second", broken))
	snapshotValue(t, db.QueryRow(book), "My title|Old House|cut in half")

	// A protected file has a problem, but its title can be read. The next version of a book may be such a file.
	broken.BookRead, broken.Book = true, store.Book{Title: "Locked", Publisher: "Shop"}
	storeOK(t, c.SaveContent(t.Context(), file.ID, "second", broken))
	snapshotValue(t, db.QueryRow(book), "My title|Shop|cut in half")

	// The third file is good again. The locked title stays, and the rest is new.
	saveFound(t, c, s.ID, "third", "a.epub")
	content.Book = store.Book{Title: "New", Publisher: "New House"}
	storeOK(t, c.SaveContent(t.Context(), file.ID, "third", content))
	snapshotValue(t, db.QueryRow(book), "My title|New House|")
	snapshotValue(t, db.QueryRow(ids), before)
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM books"), 1)
}

func TestSaveContentRefusals(t *testing.T) {
	db, c, s := contentSetup(t, "a.epub")
	file := fileAt(t, c, s.ID, "a.epub")
	good := store.FileContent{Version: 1, Book: store.Book{Title: "A"}}

	for name, row := range map[string]struct {
		id, tag string
		content store.FileContent
		want    error
	}{
		"another tag":  {file.ID, "old tag", good, store.ErrChanged},
		"unknown file": {"nothing", "tag", good, store.ErrNotFound},
		"no version":   {file.ID, "tag", store.FileContent{Book: good.Book}, nil},
		"no title":     {file.ID, "tag", store.FileContent{Version: 1}, nil},
	} {
		err := c.SaveContent(t.Context(), row.id, row.tag, row.content)

		if err == nil || row.want != nil && !errors.Is(err, row.want) {
			t.Errorf("%s: %v, want the error %v", name, err, row.want)
		}
	}

	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM books"), 0)
	wantUnread(t, c, s.ID, firstReaders, "a.epub")

	// The database refuses the last of the three new rows. Then the first two must not stay.
	catalogExec(t, db, "CREATE TRIGGER stop BEFORE UPDATE OF read_version ON files BEGIN SELECT RAISE(ABORT, 'disk full'); END")

	if err := c.SaveContent(t.Context(), file.ID, "tag", good); err == nil {
		t.Error("SaveContent hid the error of the database")
	}

	snapshotValue(t, db.QueryRow("SELECT (SELECT COUNT(*) FROM books) + (SELECT COUNT(*) FROM editions) + (SELECT COUNT(*) FROM edition_files)"), 0)
}

// TestSaveContentTwoLibraries checks that a book is made in the library of its file.
func TestSaveContentTwoLibraries(t *testing.T) {
	db, c, s := contentSetup(t, "a.epub")
	library, err := c.AddLibrary(t.Context(), "Second", format.Ebook)
	storeOK(t, err)
	second := storeTestSource(t, c, library.ID, "second")
	saveFound(t, c, second.ID, "tag", "a.epub")
	saveTitle(t, c, fileAt(t, c, s.ID, "a.epub"), "First")
	saveTitle(t, c, fileAt(t, c, second.ID, "a.epub"), "Second")
	snapshotValue(t, db.QueryRow("SELECT title FROM books WHERE library_id = ?", s.LibraryID), "First")
	snapshotValue(t, db.QueryRow("SELECT title FROM books WHERE library_id = ?", library.ID), "Second")
}

func TestFormatTitle(t *testing.T) {
	for name, want := range map[string]string{
		"Herbert/Dune.kepub.epub": "Dune", "a/Dune Part 1.EPUB": "Dune Part 1", "story.fb2.zip": "story", "Dune.epub": "Dune", "a.b/Dune.v2.pdf": "Dune.v2",
		"Dune .epub": "Dune", "shelf/ .epub": " .epub", "notes": "notes", "a/cover.jpg": "cover.jpg", ".epub": ".epub",
		// "İ" becomes one byte longer in lower case, and \xff has no lower case at all. The ending must still be cut at the right place.
		"İstanbul.epub": "İstanbul", "caf\xff.Kepub.Epub": "caf\xff",
	} {
		if got := format.Title(name); got != want {
			t.Errorf("Title(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestReadingUpgrade upgrades a database from before this step. Its files wait to be opened, and nothing else changes.
func TestReadingUpgrade(t *testing.T) {
	db, c, s := contentSetup(t, "a.epub", "b.pdf")
	b, err := c.AddBook(t.Context(), store.Book{LibraryID: s.LibraryID, Title: "By hand"})
	storeOK(t, err)
	// This takes the later migrations back, so the database is as the version before made it.
	catalogExec(t, db, "DROP INDEX files_quick_hash")
	before := storeFiles(t, c, s.ID)
	catalogExec(t, db, "ALTER TABLE files DROP COLUMN quick_hash")
	catalogExec(t, db, "ALTER TABLE files DROP COLUMN read_version")
	catalogExec(t, db, "ALTER TABLE books DROP COLUMN cover_ratio")
	catalogExec(t, db, "ALTER TABLE books DROP COLUMN cover_from")
	catalogExec(t, db, "DROP TABLE folder_covers")
	catalogExec(t, db, "DROP TABLE setup_code")
	dropBrowse(t, db)
	dropOrigin(t, db)
	catalogExec(t, db, "DELETE FROM schema_migrations WHERE version IN ('0003_reading', '0004_accounts', '0005_browse', '0006_library_origin')")
	var path string
	storeOK(t, db.QueryRow("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&path))
	logger, _ := snapshotLogger()
	applied, err := store.Migrate(db, path, logger)
	storeOK(t, err)
	storeWant(t, applied, []string{"0003_reading", "0004_accounts", "0005_browse", "0006_library_origin"})
	expectSnapshot(t, path, "0003_reading")
	storeWant(t, storeFiles(t, c, s.ID), before)
	wantUnread(t, c, s.ID, firstReaders, "a.epub", "b.pdf")
	got, err := c.Book(t.Context(), b.ID)

	if err != nil || got.Title != "By hand" {
		t.Errorf("the book after the upgrade = %+v, %v", got, err)
	}

	storeWant(t, fmt.Sprint(len(before)), "2")
}
