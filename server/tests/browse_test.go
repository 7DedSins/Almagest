package tests

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// shelf is a catalog with one library "l" and books that a test names by their titles.
type shelf struct {
	db  *sql.DB
	c   *store.Catalog
	ids map[string]string // The id of each title.
	n   int
}

func newShelf(t *testing.T) *shelf {
	t.Helper()
	db := catalogDB(t)
	t.Cleanup(func() { db.Close() })
	return &shelf{db: db, c: store.NewCatalog(db), ids: map[string]string{}}
}

// add saves a book with one EPUB that is there. Each book is one minute newer than the one before.
func (s *shelf) add(t *testing.T, b store.Book) string {
	t.Helper()

	if b.LibraryID == "" {
		b.LibraryID = "l"
	}

	saved, err := s.c.AddBook(t.Context(), b)
	storeOK(t, err)
	s.n++
	s.ids[b.Title] = saved.ID
	at := time.Date(2026, 12, 1, 0, s.n, 0, 0, time.UTC).Format("2006-01-02T15:04:05.000Z")
	catalogExec(t, s.db, "UPDATE books SET added_at = ? WHERE id = ?", at, saved.ID)
	s.file(t, saved.ID, "EPUB")
	return saved.ID
}

// file gives a book one more form, and gives the id of its file.
func (s *shelf) file(t *testing.T, bookID, formatName string) string {
	t.Helper()
	// Two editions of the same millisecond would have no clear order.
	nextMillisecond()
	edition, err := s.c.AddEdition(t.Context(), bookID, formatName)
	storeOK(t, err)
	s.n++
	id := fmt.Sprint("file", s.n)
	catalogExec(t, s.db, catalogInsertFile, id, "s", id+".x", formatName, nil, nil)
	catalogExec(t, s.db, catalogInsertPart, id, edition.ID, 1)
	return id
}

func by(names ...string) []store.Person {
	var people []store.Person

	for _, name := range names {
		people = append(people, store.Person{Name: name, Role: "author"})
	}

	return people
}

func titles(books []store.Summary) string {
	var names []string

	for _, b := range books {
		names = append(names, b.Title)
	}

	return strings.Join(names, ", ")
}

// pages reads a whole list with small pages and gives the titles, with "|" between two pages.
func (s *shelf) pages(t *testing.T, q store.BookQuery) string {
	t.Helper()
	var pages []string

	for range 100 {
		books, next, err := s.c.Browse(t.Context(), q)
		storeOK(t, err)
		pages = append(pages, titles(books))

		if next == "" {
			return strings.Join(pages, " | ")
		}

		if len(books) != q.Limit {
			t.Fatalf("a page of %d books has a next one, want full pages of %d", len(books), q.Limit)
		}

		q.After = next
	}

	t.Fatal("the list has no end")
	return ""
}

func TestBrowseOrder(t *testing.T) {
	s := newShelf(t)

	for _, title := range []string{"emma", "Dune", "dune", "Sagas", "apple"} {
		s.add(t, store.Book{Title: title})
	}

	s.add(t, store.Book{Title: "The Hobbit", SortTitle: "Hobbit, The"})
	storeWant(t, s.pages(t, store.BookQuery{Limit: 6}), strings.ReplaceAll(s.pages(t, store.BookQuery{Limit: 2}), " | ", ", "))
	got := s.pages(t, store.BookQuery{Limit: 2, Order: "title"})

	if got != "apple, Dune | dune, emma | The Hobbit, Sagas" && got != "apple, dune | Dune, emma | The Hobbit, Sagas" {
		t.Errorf("by title = %s", got)
	}

	storeWant(t, s.pages(t, store.BookQuery{Limit: 4, Order: "added"}), "The Hobbit, apple, Sagas, dune | Dune, emma")
	storeWant(t, s.pages(t, store.BookQuery{Limit: 1, Order: "added"}), "The Hobbit | apple | Sagas | dune | Dune | emma")

	for _, order := range []string{"series", "TITLE", "sort_title; DROP TABLE books"} {
		if _, _, err := s.c.Browse(t.Context(), store.BookQuery{Limit: 1, Order: order}); !errors.Is(err, store.ErrOrder) {
			t.Errorf("order %q = %v, want ErrOrder", order, err)
		}
	}

	// A book that comes in front between two pages does not move the rest, and a hidden one still marks its place.
	first, next, err := s.c.Browse(t.Context(), store.BookQuery{Limit: 2})
	storeOK(t, err)
	s.add(t, store.Book{Title: "Aaa"})
	catalogExec(t, s.db, "UPDATE books SET hidden_at = ? WHERE id = ?", catalogTime, first[1].ID)
	rest, _, err := s.c.Browse(t.Context(), store.BookQuery{Limit: 9, After: next})
	storeOK(t, err)
	storeWant(t, len(rest), 4)
	storeWant(t, titles(rest[1:]), "emma, The Hobbit, Sagas")

	for _, after := range []string{"unknown", first[0].ID + "x"} {
		if _, _, err := s.c.Browse(t.Context(), store.BookQuery{Limit: 2, After: after}); !errors.Is(err, store.ErrCursor) {
			t.Errorf("after %q = %v, want ErrCursor", after, err)
		}
	}
}

func TestBrowseFilters(t *testing.T) {
	s := newShelf(t)
	other, err := s.c.AddLibrary(t.Context(), "Other", format.Ebook)
	storeOK(t, err)
	dune := func(title, number string) store.Book {
		return store.Book{Title: title, People: by("Frank Herbert"), Series: []store.Series{{Name: "Dune", Number: number}}}
	}
	s.add(t, dune("Dune Tenth", "10"))
	s.add(t, dune("Dune Second", "2"))
	s.add(t, dune("Dune Half", "1.5"))
	s.add(t, dune("Dune Unknown", ""))
	s.add(t, dune("Dune First", "1"))
	b := dune("Elsewhere", "3")
	b.LibraryID = other.ID
	s.add(t, b)
	// One book with two authors. One of them is also its translator. Somebody who only translated is no author.
	s.add(t, store.Book{Title: "Omens", People: append(by("Terry Pratchett", "Neil Gaiman"), store.Person{Name: "Neil Gaiman", Role: "translator"}, store.Person{Name: "Frank Herbert", Role: "translator"})})
	hidden := s.add(t, store.Book{Title: "Hidden", People: by("Nobody", "Frank Herbert"), Series: []store.Series{{Name: "Dune"}, {Name: "Secret"}}})
	catalogExec(t, s.db, "UPDATE books SET hidden_at = ? WHERE id = ?", catalogTime, hidden)
	authors, next, err := s.c.Authors(t.Context(), store.GroupQuery{Limit: 100})
	storeOK(t, err)
	storeWant(t, next, "")
	groups := func(list []store.Group) (string, map[string]string) {
		var text []string
		ids := map[string]string{}

		for _, g := range list {
			text = append(text, fmt.Sprint(g.Name, " ", g.Books))
			ids[g.Name] = g.ID
		}

		return strings.Join(text, ", "), ids
	}
	text, ids := groups(authors)
	storeWant(t, text, "Neil Gaiman 1, Frank Herbert 6, Terry Pratchett 1")
	series, _, err := s.c.SeriesList(t.Context(), store.GroupQuery{Limit: 100})
	storeOK(t, err)
	text, seriesIDs := groups(series)
	storeWant(t, text, "Dune 6")
	inLibrary, _, err := s.c.Authors(t.Context(), store.GroupQuery{Limit: 100, LibraryID: other.ID})
	storeOK(t, err)
	text, _ = groups(inLibrary)
	storeWant(t, text, "Frank Herbert 1")

	storeWant(t, s.pages(t, store.BookQuery{Limit: 2, SeriesID: seriesIDs["Dune"]}), "Dune First, Dune Half | Dune Second, Elsewhere | Dune Tenth, Dune Unknown")
	storeWant(t, s.pages(t, store.BookQuery{Limit: 9, SeriesID: seriesIDs["Dune"], Order: "added", LibraryID: "l"}), "Dune First, Dune Unknown, Dune Half, Dune Second, Dune Tenth")
	storeWant(t, s.pages(t, store.BookQuery{Limit: 9, AuthorID: ids["Neil Gaiman"]}), "Omens")
	storeWant(t, s.pages(t, store.BookQuery{Limit: 1, AuthorID: ids["Frank Herbert"], LibraryID: other.ID}), "Elsewhere")
	// He also translated Omens, but that does not make him its author.
	storeWant(t, s.pages(t, store.BookQuery{Limit: 9, AuthorID: ids["Frank Herbert"], LibraryID: "l"}), "Dune First, Dune Half, Dune Second, Dune Tenth, Dune Unknown")
	storeWant(t, s.pages(t, store.BookQuery{Limit: 9, LibraryID: "l"}), "Dune First, Dune Half, Dune Second, Dune Tenth, Dune Unknown, Omens")

	for _, q := range []store.BookQuery{{LibraryID: "x"}, {AuthorID: "x"}, {SeriesID: "x"}, {SeriesID: ids["Neil Gaiman"]}} {
		q.Limit = 1

		if _, _, err := s.c.Browse(t.Context(), q); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%+v = %v, want ErrNotFound", q, err)
		}
	}

	// Groups in pages of one.
	var names []string

	for after := ""; ; {
		page, next, err := s.c.Authors(t.Context(), store.GroupQuery{Limit: 1, After: after})
		storeOK(t, err)
		storeWant(t, len(page), 1)
		names = append(names, page[0].Name)
		after = next

		if next == "" {
			break
		}
	}

	storeWant(t, names, []string{"Neil Gaiman", "Frank Herbert", "Terry Pratchett"})

	if _, _, err := s.c.Authors(t.Context(), store.GroupQuery{Limit: 1, After: "x"}); !errors.Is(err, store.ErrCursor) {
		t.Errorf("authors after x = %v, want ErrCursor", err)
	}

	if _, _, err := s.c.SeriesList(t.Context(), store.GroupQuery{Limit: 1, LibraryID: "x"}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("series of library x = %v, want ErrNotFound", err)
	}

	counts, err := s.c.CountBooks(t.Context())
	storeOK(t, err)
	storeWant(t, counts, map[string]int{"l": 6, other.ID: 1})
}

func TestSummaryAndDetails(t *testing.T) {
	s := newShelf(t)
	id := s.add(t, store.Book{Title: "Omens", Subtitle: "A Novel", Description: "Funny.", Language: "en", Publisher: "Gollancz", Published: "1990", Identifiers: map[string]string{"isbn": "1"},
		People: append(by("Terry Pratchett", "Neil Gaiman"), store.Person{Name: "Rufus Beck", Role: "narrator"}), Series: []store.Series{{Name: "Good", Number: "1"}, {Name: "Bad"}},
		Subjects: []string{"Humour"}, Cover: store.Cover{Key: strings.Repeat("a", 32), Ratio: 0.5}})
	pdf := s.file(t, id, "PDF")
	// Two PDF files of one book are still one form.
	second := s.file(t, id, "PDF")
	catalogExec(t, s.db, "UPDATE files SET presence = 'MISSING' WHERE id = ?", second)
	s.add(t, store.Book{Title: "Plain"})
	books, _, err := s.c.Browse(t.Context(), store.BookQuery{Limit: 9})
	storeOK(t, err)
	b := books[0]

	for i := range b.Authors {
		if b.Authors[i].ID == "" {
			t.Error("an author has no id")
		}

		b.Authors[i].ID = ""
	}

	for i := range b.Series {
		b.Series[i].ID = ""
	}

	storeWant(t, b, store.Summary{ID: id, LibraryID: "l", Title: "Omens", Subtitle: "A Novel", Authors: []store.Named{{Name: "Terry Pratchett"}, {Name: "Neil Gaiman"}},
		Series: []store.SeriesPlace{{Name: "Good", Number: "1"}, {Name: "Bad"}}, Cover: store.Cover{Key: strings.Repeat("a", 32), Ratio: 0.5}, Formats: []string{"EPUB", "PDF"}, AddedAt: b.AddedAt})
	storeWant(t, b.AddedAt, time.Date(2026, 12, 1, 0, 1, 0, 0, time.UTC))

	d, err := s.c.Details(t.Context(), id)
	storeOK(t, err)
	storeWant(t, []string{d.Title, d.Description, d.Language, d.Publisher, d.Published, d.Identifiers["isbn"], d.Subjects[0], d.People[2].Name, d.People[2].Role},
		[]string{"Omens", "Funny.", "en", "Gollancz", "1990", "1", "Humour", "Rufus Beck", "narrator"})
	storeWant(t, len(d.Editions), 3)
	storeWant(t, d.Editions[1].Files[0].ID, pdf)

	// One copy that is there is enough. Only when all are gone, the book is missing, and it stays in the list.
	missing := func(want bool) {
		t.Helper()
		books, _, err := s.c.Browse(t.Context(), store.BookQuery{Limit: 9})
		storeOK(t, err)
		d, err := s.c.Details(t.Context(), id)
		storeOK(t, err)
		storeWant(t, []bool{books[0].Missing, d.Missing, books[1].Missing}, []bool{want, want, false})
	}
	missing(false)
	catalogExec(t, s.db, "UPDATE files SET presence = 'MISSING' WHERE id = ?", pdf)
	missing(false)
	catalogExec(t, s.db, "UPDATE files SET presence = 'MISSING' WHERE id IN (SELECT file_id FROM edition_files ef JOIN editions e ON e.id = ef.edition_id WHERE e.book_id = ?)", id)
	missing(true)
	catalogExec(t, s.db, "UPDATE files SET presence = 'ABSENT_ONCE' WHERE id = ?", pdf)
	missing(false)
	catalogExec(t, s.db, "UPDATE books SET hidden_at = ? WHERE id = ?", catalogTime, id)

	for _, gone := range []string{id, "x"} {
		if _, err := s.c.Details(t.Context(), gone); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("Details(%q) = %v, want ErrNotFound", gone, err)
		}
	}
}

func (s *shelf) search(t *testing.T, text string) string {
	t.Helper()
	found, err := s.c.Search(t.Context(), text, "", 100)

	if err != nil {
		t.Errorf("Search(%q) = %v", text, err)
	}

	names := []string{titles(found.Books)}

	for _, list := range [][]store.Group{found.Authors, found.Series} {
		var text []string

		for _, g := range list {
			text = append(text, fmt.Sprint(g.Name, " ", g.Books))
		}

		names = append(names, strings.Join(text, ", "))
	}

	return strings.TrimRight(strings.Join(names, " / "), " /")
}

func TestSearch(t *testing.T) {
	s := newShelf(t)
	s.add(t, store.Book{Title: "Dune", People: by("Frank Herbert"), Series: []store.Series{{Name: "Dune Chronicles", Number: "1"}}})
	s.add(t, store.Book{Title: "Emma", Subtitle: "A Novel about dunes", People: by("Jane Austen")})
	s.add(t, store.Book{Title: "Les Mis\u00e9rables", People: by("Victor Hugo")})
	s.add(t, store.Book{Title: "\u5bbf\u5c4b\u3081\u3050\u308a", People: by("\u5ddd\u7aef\u5eb7\u6210")})
	s.add(t, store.Book{Title: "C++ \"in\" 21 Days: AND/OR", People: by("O'Brien")})
	hidden := s.add(t, store.Book{Title: "Dune Secret", People: by("Frank Nobody")})
	catalogExec(t, s.db, "UPDATE books SET hidden_at = ? WHERE id = ?", catalogTime, hidden)

	for text, want := range map[string]string{
		// The title counts more than the subtitle.
		"dune": "Dune, Emma /  / Dune Chronicles 1", "DUN": "Dune, Emma /  / Dune Chronicles 1", "her dun": "Dune", "herbert": "Dune / Frank Herbert 1", "frank": "Dune / Frank Herbert 1",
		"chron": "Dune /  / Dune Chronicles 1", "miserables": "Les Mis\u00e9rables", "MIS\u00c9R": "Les Mis\u00e9rables", "mise\u0301rables hugo": "Les Mis\u00e9rables",
		// Japanese has no spaces, so a part in the middle must do.
		"\u3081\u3050": "\u5bbf\u5c4b\u3081\u3050\u308a", "\u5eb7\u6210": "\u5bbf\u5c4b\u3081\u3050\u308a / \u5ddd\u7aef\u5eb7\u6210 1", "\u5bbf \u5ddd\u7aef": "\u5bbf\u5c4b\u3081\u3050\u308a", "\u5bbf dune": "",
		// Not a middle part for other languages, and all words must match.
		"une": "", "dune hugo": "",
		// Nothing of this is a command for the search.
		"c++": "C++ \"in\" 21 Days: AND/OR, Dune /  / Dune Chronicles 1", "\"in\" 21": "C++ \"in\" 21 Days: AND/OR", "and/or": "C++ \"in\" 21 Days: AND/OR", "o'brien": "C++ \"in\" 21 Days: AND/OR / O'Brien 1",
		"title:dune": "", "dune*": "Dune, Emma /  / Dune Chronicles 1", "NOT dune": "", "dune OR emma": "", "NEAR(dune emma)": "", "\"": "", "*": "", "-": "", "": "", "  \t\n": "", "(": "", "dune (": "Dune, Emma /  / Dune Chronicles 1",
		"du\"ne": "", "\"dune": "Dune, Emma /  / Dune Chronicles 1", "dune\x00herbert": "Dune", "^dune": "Dune, Emma /  / Dune Chronicles 1", "%": "", "_": "", "dune' --": "Dune, Emma /  / Dune Chronicles 1",
	} {
		if got := s.search(t, text); got != want {
			t.Errorf("Search(%q) = %q, want %q", text, got, want)
		}
	}

	// Twenty words are looked at. The twenty-first may be anything.
	storeWant(t, s.search(t, strings.Repeat("dune ", 20)+"nothing"), "Dune, Emma /  / Dune Chronicles 1")
	storeWant(t, s.search(t, strings.Repeat("dune ", 19)+"nothing"), "")
	found, err := s.c.Search(t.Context(), "dune", "", 1)
	storeOK(t, err)
	storeWant(t, titles(found.Books), "Dune")

	if _, err := s.c.Search(t.Context(), "dune", "x", 1); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("search in library x = %v, want ErrNotFound", err)
	}

	other, err := s.c.AddLibrary(t.Context(), "Other", format.Ebook)
	storeOK(t, err)
	found, err = s.c.Search(t.Context(), "dune", other.ID, 9)
	storeOK(t, err)
	storeWant(t, len(found.Books)+len(found.Series)+len(found.Authors), 0)
}

// TestSearchFollows: the search knows every change of a book at once.
func TestSearchFollows(t *testing.T) {
	s := newShelf(t)
	id := s.add(t, store.Book{Title: "Old", People: by("Anna Alt"), Series: []store.Series{{Name: "First"}}})
	storeWant(t, s.search(t, "old"), "Old")
	storeOK(t, s.c.UpdateBook(t.Context(), store.Book{ID: id, Title: "New", Subtitle: "Sub", People: by("Bea Neu"), Series: []store.Series{{Name: "Second"}}}))

	for text, want := range map[string]string{"old": "", "alt": "", "first": "", "new": "New", "sub": "New", "neu": "New / Bea Neu 1", "second": "New /  / Second 1"} {
		storeWant(t, s.search(t, text), want)
	}

	// One changed field is enough.
	b := store.Book{ID: id, Title: "New", Subtitle: "Sub", People: by("Cleo Neu"), Series: []store.Series{{Name: "Second"}}}

	for _, text := range []string{"cleo", "newer", "subber", "third"} {
		switch text {
		case "newer":
			b.Title = "New Newer"
		case "subber":
			b.Subtitle = "Subber"
		case "third":
			b.Series[0].Name = "Third"
		}

		storeOK(t, s.c.UpdateBook(t.Context(), b))
		found, err := s.c.Search(t.Context(), text, "", 9)
		storeOK(t, err)
		storeWant(t, len(found.Books), 1)
	}

	storeOK(t, s.c.UpdateBook(t.Context(), store.Book{ID: id, Title: "New", People: by("Bea Neu")}))
	// A title that the owner locked stays, also in the search.
	catalogExec(t, s.db, "UPDATE books SET locked_fields = 'title people' WHERE id = ?", id)
	storeOK(t, s.c.UpdateBook(t.Context(), store.Book{ID: id, Title: "Scan", People: by("Scan Person")}))
	storeWant(t, s.search(t, "new neu"), "New")
	storeWant(t, s.search(t, "scan"), "")
	catalogExec(t, s.db, "DELETE FROM books WHERE id = ?", id)
	storeWant(t, s.search(t, "new"), "")
	snapshotValue(t, s.db.QueryRow("SELECT COUNT(*) FROM search_docs WHERE kind = 'BOOK'"), 0)
	// This command of FTS5 gives an error when the index and its table differ.
	catalogExec(t, s.db, "INSERT INTO book_search(book_search, rank) VALUES ('integrity-check', 1)")
}

// dropBrowse takes migration 0005 back, so the database is as the version before made it.
func dropBrowse(t *testing.T, db *sql.DB) {
	t.Helper()
	old := []string{"credentials_user", "sources_library", "books_library", "editions_book", "files_sha", "edition_files_part", "progress_edition", "book_state_book", "files_quick_hash"}
	var drops string
	storeOK(t, db.QueryRow(`SELECT group_concat('DROP ' || type || ' ' || name, '; ') FROM sqlite_master
		WHERE type IN ('index', 'trigger') AND sql IS NOT NULL AND name NOT IN ('`+strings.Join(old, "', '")+`')`).Scan(&drops))
	catalogExec(t, db, drops+"; DROP TABLE book_search; DROP TABLE search_docs")
}

// TestBrowseUpgrade: books that are there before the upgrade can be found after it.
func TestBrowseUpgrade(t *testing.T) {
	s := newShelf(t)
	s.add(t, store.Book{Title: "Dune", Subtitle: "Desert", People: by("Frank Herbert", "Anna Second"), Series: []store.Series{{Name: "Chronicles"}}})
	s.add(t, store.Book{Title: "Alone"})
	const all = "SELECT group_concat(kind || ':' || title || ':' || subtitle || ':' || people || ':' || series, '; ') FROM (SELECT * FROM search_docs ORDER BY kind, title)"
	var before, after string
	storeOK(t, s.db.QueryRow(all).Scan(&before))
	storeWant(t, before, "BOOK:Alone:::; BOOK:Dune:Desert:Frank Herbert Anna Second:Chronicles; PERSON:Anna Second:::; PERSON:Frank Herbert:::; SERIES:Chronicles:::")
	dropBrowse(t, s.db)
	dropOrigin(t, s.db)
	catalogExec(t, s.db, "DELETE FROM schema_migrations WHERE version IN ('0005_browse', '0006_library_origin')")
	var path string
	storeOK(t, s.db.QueryRow("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&path))
	logger, _ := snapshotLogger()
	applied, err := store.Migrate(s.db, path, logger)
	storeOK(t, err)
	storeWant(t, applied, []string{"0005_browse", "0006_library_origin"})
	storeOK(t, s.db.QueryRow(all).Scan(&after))
	storeWant(t, after, before)
	storeWant(t, s.search(t, "sec"), "Dune / Anna Second 1")
}

// TestBrowseManyBooks keeps every list fast with 20,000 books. A laptop needs 3 ms for a list and 100 ms for a search that finds half of all books. The limits are much
// higher, because the race detector on GitHub makes the search 40 times slower.
func TestBrowseManyBooks(t *testing.T) {
	// The slowest tests run beside each other, after all others.
	t.Parallel()
	s := newShelf(t)
	// SQLite makes the numbers itself, which is much faster than 20,000 calls.
	catalogExec(t, s.db, `CREATE TEMP TABLE n AS WITH RECURSIVE c(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM c WHERE i < 20000) SELECT i FROM c;
		INSERT INTO people (id, name, sort_name) SELECT 'p' || i, 'First' || i || ' Last' || (i * 7919 % 4000), 'Last' || (i * 7919 % 4000) FROM n WHERE i <= 4000;
		INSERT INTO series (id, name) SELECT 's' || i, 'Saga ' || (i * 7919 % 2000) || ' ' || i FROM n WHERE i <= 2000;
		INSERT INTO books (id, library_id, title, sort_title, added_at) SELECT 'b' || i, 'l', 'Title ' || (i * 7919 % 20000), 'Title ' || (i * 7919 % 20000), '2026-12-01T00:00:00.' || printf('%03d', i % 1000) || 'Z' FROM n;
		INSERT INTO book_people (book_id, person_id, role, position) SELECT 'b' || i, 'p' || (i % 4000 + 1), 'author', 0 FROM n;
		INSERT INTO book_series (book_id, series_id, position) SELECT 'b' || i, 's' || (i % 2000 + 1), i FROM n;
		INSERT INTO editions (id, book_id, format, added_at) SELECT 'e' || i, 'b' || i, 'EPUB', '2026-12-01T00:00:00.000Z' FROM n;
		INSERT INTO search_docs (kind, item_id, title, people, series) SELECT 'BOOK', b.id, b.title, p.name, s.name FROM books b
			JOIN book_people bp ON bp.book_id = b.id JOIN people p ON p.id = bp.person_id JOIN book_series bs ON bs.book_id = b.id JOIN series s ON s.id = bs.series_id`)
	for name, work := range map[string]func() (int, error){
		"first page": func() (int, error) {
			b, _, err := s.c.Browse(t.Context(), store.BookQuery{Limit: 50})
			return len(b), err
		},
		"a page in the middle": func() (int, error) {
			b, _, err := s.c.Browse(t.Context(), store.BookQuery{Limit: 50, LibraryID: "l", After: "b9999"})
			return len(b), err
		},
		"newest": func() (int, error) {
			b, _, err := s.c.Browse(t.Context(), store.BookQuery{Limit: 50, Order: "added", After: "b500"})
			return len(b), err
		},
		"authors": func() (int, error) {
			g, _, err := s.c.Authors(t.Context(), store.GroupQuery{Limit: 50, LibraryID: "l", After: "p2000"})
			return len(g), err
		},
		"series": func() (int, error) {
			g, _, err := s.c.SeriesList(t.Context(), store.GroupQuery{Limit: 50, After: "s1000"})
			return len(g), err
		},
		"search":           func() (int, error) { f, err := s.c.Search(t.Context(), "title 1", "l", 50); return len(f.Books), err },
		"search for names": func() (int, error) { f, err := s.c.Search(t.Context(), "first", "", 50); return len(f.Authors), err },
	} {
		begin := time.Now()
		count, err := work()
		took := time.Since(begin)
		limit := 1500 * time.Millisecond

		if strings.HasPrefix(name, "search") {
			limit = 15 * time.Second
		}

		t.Logf("%s: %s", name, took)

		if err != nil || count != 50 || took > limit {
			t.Errorf("%s: %d in %s, %v, want 50 within %s", name, count, took, err, limit)
		}
	}
}
