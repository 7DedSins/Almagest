package tests

import (
	"bytes"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/store"
)

func author(name string) store.Person { return store.Person{Name: name, Role: "author"} }

// peopleSetup gives a library with one book without anybody in it.
func peopleSetup(t *testing.T) (*sql.DB, *store.Catalog, store.Book) {
	t.Helper()
	db, c := storeTestDB(t, testDir(t))
	s := storeTestLibrary(t, c, format.Ebook)
	b, err := c.AddBook(t.Context(), store.Book{LibraryID: s.LibraryID, Title: "Dune"})
	storeOK(t, err)

	return db, c, b
}

// wantLists compares the three lists of a saved book.
func wantLists(t *testing.T, c *store.Catalog, id string, people []store.Person, series []store.Series, subjects []string) {
	t.Helper()
	b, err := c.Book(t.Context(), id)
	storeOK(t, err)
	storeWant(t, b.People, people)
	storeWant(t, b.Series, series)
	storeWant(t, b.Subjects, subjects)
}

func TestPeopleAreSaved(t *testing.T) {
	db, c, empty := peopleSetup(t)
	// Empty lists and not nil, so they become [] in JSON.
	storeWant(t, []any{empty.People, empty.Series, empty.Subjects}, []any{[]store.Person{}, []store.Series{}, []string{}})
	wantLists(t, c, empty.ID, []store.Person{}, []store.Series{}, []string{})

	b, err := c.AddBook(t.Context(), store.Book{LibraryID: empty.LibraryID, Title: "War and Peace",
		People: []store.Person{{Name: "Leo Tolstoy", SortName: "Tolstoy, Leo, graf", Role: "author"}, {Name: "Louise Maude", Role: "translator"}, {Name: "Ann"},
			{Name: "Ann", Role: "illustrator"}, {Name: "Leo Tolstoy", SortName: "Other", Role: "author"}, {Name: "", Role: "author"}, {Name: "caf\xe9 Bar", Role: "editor"}},
		Series:   []store.Series{{Name: "Zebra", Number: "1.5"}, {Name: "Alpha"}, {Name: "Two", Number: "2"}, {Name: "Zero", Number: "0"}, {Name: "Odd", Number: "x"}, {Name: "Zebra", Number: "9"}, {Name: ""}, {Name: "Not", Number: "NaN"}, {Name: "Inf", Number: "Inf"}},
		Subjects: []string{"War stories", "Russia", "WAR STORIES", ""},
	})
	storeOK(t, err)
	people := []store.Person{
		{Name: "Leo Tolstoy", SortName: "Tolstoy, Leo, graf", Role: "author"}, {Name: "Louise Maude", SortName: "Maude, Louise", Role: "translator"}, {Name: "Ann", SortName: "Ann", Role: "author"},
		{Name: "Ann", SortName: "Ann", Role: "illustrator"}, {Name: "caf\uFFFD Bar", SortName: "Bar, caf\uFFFD", Role: "editor"},
	}

	series := []store.Series{{Name: "Zebra", Number: "1.5"}, {Name: "Alpha"}, {Name: "Two", Number: "2"}, {Name: "Zero", Number: "0"}, {Name: "Odd"}, {Name: "Not"}, {Name: "Inf"}}
	storeWant(t, []any{b.People, b.Series, b.Subjects}, []any{people, series, []string{"War stories", "Russia"}})
	wantLists(t, c, b.ID, people, series, []string{"War stories", "Russia"})
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM people WHERE name = 'Ann'"), 1)
	snapshotValue(t, db.QueryRow("SELECT group_concat(COALESCE(position, 'none'), ' ') FROM (SELECT position FROM book_series ORDER BY rowid)"), "1.5 none 2.0 0.0 none none none")

	// The list of books stays small and quick.
	books, err := c.Books(t.Context(), b.LibraryID, store.BookCursor{}, 10)
	storeOK(t, err)

	if len(books) != 2 || books[1].People != nil || books[1].Series != nil || books[1].Subjects != nil {
		t.Errorf("Books = %+v, want two books without lists", books)
	}
}

// TestPeopleSortNames: a name that a book gives for sorting replaces a calculated one, and never another one from a book.
func TestPeopleSortNames(t *testing.T) {
	db, c, b := peopleSetup(t)

	for _, step := range []struct{ name, given, want string }{
		{"Frank Herbert", "", "Herbert, Frank"}, {"Voltaire", "", "Voltaire"}, {"Herbert, Brian", "", "Herbert, Brian"}, {"Miguel de Cervantes Saavedra", "", "Saavedra, Miguel de Cervantes"},
		{"Miguel de Cervantes Saavedra", "Cervantes Saavedra, Miguel de", "Cervantes Saavedra, Miguel de"}, {"Miguel de Cervantes Saavedra", "Something Else", "Cervantes Saavedra, Miguel de"},
		{"Miguel de Cervantes Saavedra", "", "Cervantes Saavedra, Miguel de"}, {"Platon", "Plato", "Plato"}, {"Platon", "", "Plato"},
	} {
		b.People = []store.Person{{Name: step.name, SortName: step.given, Role: "author"}}
		storeOK(t, c.UpdateBook(t.Context(), b))
		snapshotValue(t, db.QueryRow("SELECT sort_name FROM people WHERE name = ?", step.name), step.want)
	}
}

// TestPeopleOneNameOnePerson: the same words in two books and two libraries are one person, also with other signs or capitals. A series keeps its exact name.
func TestPeopleOneNameOnePerson(t *testing.T) {
	db, c, b := peopleSetup(t)
	other, err := c.AddLibrary(t.Context(), "Other", format.Ebook)
	storeOK(t, err)

	for _, name := range []string{"J. R. R. Tolkien", "J.R.R. Tolkien", "j. r. r. tolkien", "J. R. R. Tolkien"} {
		_, err := c.AddBook(t.Context(), store.Book{LibraryID: other.ID, Title: "T", People: []store.Person{author(name)}, Series: []store.Series{{Name: name}}, Subjects: []string{name}})
		storeOK(t, err)
	}

	b.People, b.Series, b.Subjects = []store.Person{author("J. R. R. Tolkien")}, []store.Series{{Name: "J. R. R. Tolkien"}}, []string{"j. r. r. TOLKIEN"}
	storeOK(t, c.UpdateBook(t.Context(), b))
	snapshotValue(t, db.QueryRow("SELECT (SELECT COUNT(*) FROM people) || ' ' || (SELECT COUNT(*) FROM series) || ' ' || (SELECT COUNT(*) FROM subjects)"), "1 3 2")
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM book_people bp JOIN people p ON p.id = bp.person_id WHERE p.name = 'J. R. R. Tolkien'"), 5)
	// The spelling that came first stays.
	wantLists(t, c, b.ID, []store.Person{{Name: "J. R. R. Tolkien", SortName: "Tolkien, J. R. R.", Role: "author"}}, []store.Series{{Name: "J. R. R. Tolkien"}}, []string{"J. R. R. Tolkien"})
}

func TestPeopleReplacedAndLocked(t *testing.T) {
	db, c, b := peopleSetup(t)
	first := store.Book{ID: b.ID, Title: "Dune", People: []store.Person{author("Ann One"), author("Bob Two")}, Series: []store.Series{{Name: "S1", Number: "1"}}, Subjects: []string{"x", "y"}}
	second := store.Book{ID: b.ID, Title: "Dune", People: []store.Person{author("Bob Two")}, Series: []store.Series{{Name: "S2"}}, Subjects: []string{"z"}}
	ann, bob := store.Person{Name: "Ann One", SortName: "One, Ann", Role: "author"}, store.Person{Name: "Bob Two", SortName: "Two, Bob", Role: "author"}
	storeOK(t, c.UpdateBook(t.Context(), first))
	storeOK(t, c.UpdateBook(t.Context(), second))
	wantLists(t, c, b.ID, []store.Person{bob}, []store.Series{{Name: "S2"}}, []string{"z"})
	// Ann has no book any more, and her row stays.
	snapshotValue(t, db.QueryRow("SELECT group_concat(name, '; ') FROM (SELECT name FROM people ORDER BY name)"), "Ann One; Bob Two")

	for _, row := range []struct {
		locked   string
		people   []store.Person
		series   string
		subjects int
	}{
		{"people", []store.Person{ann, bob}, "S2", 1}, {"title series", []store.Person{bob}, "S1", 1}, {"subjects title", []store.Person{bob}, "S2", 2},
		{"people series subjects", []store.Person{ann, bob}, "S1", 2}, {"peoples xseries subject", []store.Person{bob}, "S2", 1},
	} {
		catalogExec(t, db, "UPDATE books SET locked_fields = ''")
		storeOK(t, c.UpdateBook(t.Context(), first))
		catalogExec(t, db, "UPDATE books SET locked_fields = ?", row.locked)
		storeOK(t, c.UpdateBook(t.Context(), second))
		got, err := c.Book(t.Context(), b.ID)
		storeOK(t, err)
		storeWant(t, got.People, row.people)
		storeWant(t, []any{len(got.Series), got.Series[0].Name, len(got.Subjects)}, []any{1, row.series, row.subjects})
	}
}

// TestPeopleAllOrNothing lets the database refuse one table after the other. Nothing of the book may be there afterwards.
func TestPeopleAllOrNothing(t *testing.T) {
	for _, table := range []string{"books", "people", "book_people", "series", "book_series", "subjects", "book_subjects", "editions", "edition_files"} {
		db, c, s := contentSetup(t, "a.epub")
		catalogExec(t, db, "CREATE TRIGGER stop BEFORE INSERT ON "+table+" BEGIN SELECT RAISE(ABORT, 'disk full'); END")
		file := fileAt(t, c, s.ID, "a.epub")
		content := store.FileContent{Version: 3, Book: store.Book{Title: "A", People: []store.Person{author("Ann")}, Series: []store.Series{{Name: "S"}}, Subjects: []string{"x"}}}

		if err := c.SaveContent(t.Context(), file.ID, file.Tag, content); err == nil || !strings.Contains(err.Error(), "disk full") {
			t.Errorf("%s: %v, want the error of the database", table, err)
		}

		snapshotValue(t, db.QueryRow(`SELECT (SELECT COUNT(*) FROM books) + (SELECT COUNT(*) FROM people) + (SELECT COUNT(*) FROM book_people) + (SELECT COUNT(*) FROM series)
			+ (SELECT COUNT(*) FROM book_series) + (SELECT COUNT(*) FROM subjects) + (SELECT COUNT(*) FROM editions) + (SELECT COUNT(*) FROM files WHERE read_version > 0)`), 0)
	}
}

// TestReadPeople goes the whole way: two authors, then one, then a damaged file, and then a renamed one.
func TestReadPeople(t *testing.T) {
	const omens = `<dc:title>Good Omens</dc:title><dc:creator id="a">Terry Pratchett</dc:creator><meta refines="#a" property="file-as">Pratchett, Terry</meta><dc:creator>Neil Gaiman</dc:creator>
		<dc:contributor id="t">Trans Lator</dc:contributor><meta refines="#t" property="role">trl</meta><dc:subject>Angels</dc:subject>
		<meta name="calibre:series" content="Omens"/><meta name="calibre:series_index" content="1.5"/>`
	r := newRenameTest(t, testDir(t), slowDoor())
	change := func(name, content string) {
		t.Helper()
		nextMillisecond()
		r.fake.write(name, content, sourceStamp)
		r.list(t)
		r.read(t)
	}

	terry, neil := store.Person{Name: "Terry Pratchett", SortName: "Pratchett, Terry", Role: "author"}, store.Person{Name: "Neil Gaiman", SortName: "Gaiman, Neil", Role: "author"}
	lator := store.Person{Name: "Trans Lator", SortName: "Lator, Trans", Role: "translator"}
	change("omens.epub", smallBook(omens, ""))
	r.startReading(t)
	var id string
	storeOK(t, r.db.QueryRow("SELECT id FROM books").Scan(&id))
	wantLists(t, r.c, id, []store.Person{terry, neil, lator}, []store.Series{{Name: "Omens", Number: "1.5"}}, []string{"Angels"})
	storeWant(t, fileAt(t, r.c, "memory", "omens.epub").ReadVersion, 4)

	change("omens.epub", smallBook("<dc:title>Good Omens</dc:title><dc:creator>Neil Gaiman</dc:creator>", ""))
	wantLists(t, r.c, id, []store.Person{neil}, []store.Series{}, []string{})
	change("omens.epub", goodStart+" damaged")
	wantLists(t, r.c, id, []store.Person{neil}, []store.Series{}, []string{})
	change("omens.epub", smallBook(omens, ""))
	r.rename("omens.epub", "new/omens.epub")
	wantScan(t, r.scan(t), 0, 0, 0, 1, 0, 0)
	r.read(t)
	wantLists(t, r.c, id, []store.Person{terry, neil, lator}, []store.Series{{Name: "Omens", Number: "1.5"}}, []string{"Angels"})
	r.wantKept(t, func(string) string { return "new/omens.epub" })

	titles, err := r.c.Titles(t.Context(), "memory")
	storeOK(t, err)
	storeWant(t, titles, []store.TitledFile{{Title: "Good Omens", Path: "new/omens.epub", Authors: []string{"Terry Pratchett", "Neil Gaiman"}, Series: store.Series{Name: "Omens", Number: "1.5"}}})
}

// TestReadManyPeople has a book with 100 authors, the most that the reader gives. Their order stays.
func TestReadManyPeople(t *testing.T) {
	var metadata strings.Builder
	var want []string

	for i := range 100 {
		want = append(want, fmt.Sprintf("Author %d", 99-i))
		fmt.Fprintf(&metadata, "<dc:creator>%s</dc:creator>", want[i])
	}

	// Of two series, the first one is printed.
	metadata.WriteString(`<meta property="belongs-to-collection">Zebra</meta><meta property="belongs-to-collection">Alpha</meta>`)
	r := newReadTest(t, testDir(t), format.Ebook, slowDoor())
	r.fake.write("a.epub", smallBook(metadata.String(), ""), sourceStamp)
	r.list(t)
	_, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	titles, err := r.c.Titles(t.Context(), "memory")
	storeOK(t, err)
	storeWant(t, titles, []store.TitledFile{{Title: "a", Path: "a.epub", Authors: want, Series: store.Series{Name: "Zebra"}}})
}

func TestLibraryPrintTitles(t *testing.T) {
	var out bytes.Buffer
	library.WriteTitles(&out, []store.TitledFile{
		{Title: "Emma", Path: "e.epub"}, {Title: "Emma", Path: "e.epub", Authors: []string{"Jane Austen"}}, {Title: "Omens", Path: "o.epub", Authors: []string{"A", "B"}},
		{Title: "Three", Path: "3.epub", Authors: []string{"A", "B", "C"}}, {Title: "Five", Path: "5.epub", Authors: []string{"A", "B", "C", "D", "E"}, Series: store.Series{Name: "S"}},
		{Title: "Maths", Path: "m.pdf", Pages: 292}, {Title: "Leaf", Path: "l.pdf", Authors: []string{"A"}, Series: store.Series{Name: "S"}, Pages: 1},
		{Title: "Four", Path: "4.epub", Authors: []string{"A", "B", "C", "D"}}, {Title: "Dune", Path: "d.epub", Series: store.Series{Name: "Dune", Number: "1.5"}},
		{Title: "x\x1b", Path: "y\x1b", Authors: []string{"A\x1b", "B"}, Series: store.Series{Name: "S\x1b", Number: "2"}},
	})
	storeWant(t, out.String(), `    Emma (e.epub)
    Emma, Jane Austen (e.epub)
    Omens, A and B (o.epub)
    Three, A, B and C (3.epub)
    Five, A, B, C and 2 more, S (5.epub)
    Maths, 292 pages (m.pdf)
    Leaf, A, S, 1 page (l.pdf)
    Four, A, B, C and 1 more (4.epub)
    Dune, Dune 1.5 (d.epub)
    "x\x1b", "A\x1b" and B, "S\x1b" 2 ("y\x1b")
`)
}
