package tests

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// folderTest is a library whose files were listed, and some of them read.
type folderTest struct {
	*shelf
	source store.Source
}

func newFolderTest(t *testing.T, paths ...string) *folderTest {
	t.Helper()
	db, c, s := contentSetup(t, paths...)
	t.Cleanup(func() { db.Close() })
	return &folderTest{&shelf{db: db, c: c, ids: map[string]string{}}, s}
}

// read saves what a book says about itself, as the scan does after opening it.
func (f *folderTest) read(t *testing.T, path string, b store.Book) {
	t.Helper()
	file := fileAt(t, f.c, f.source.ID, path)
	storeOK(t, f.c.SaveContent(t.Context(), file.ID, file.Tag, store.FileContent{Version: 1, Book: b}))
}

// seriesAt gives "Star 3, title" for the book at a path.
func (f *folderTest) at(t *testing.T, path string) string {
	t.Helper()
	var title, series string
	storeOK(t, f.db.QueryRow(`SELECT b.title, COALESCE((SELECT group_concat(s.name || ' ' || CASE WHEN bs.position IS NULL THEN '-' ELSE printf('%g', bs.position) END, ' + ')
		FROM book_series bs JOIN series s ON s.id = bs.series_id WHERE bs.book_id = b.id), 'none')
		FROM files x JOIN edition_files ef ON ef.file_id = x.id JOIN editions e ON e.id = ef.edition_id JOIN books b ON b.id = e.book_id WHERE x.path = ?`, path).Scan(&title, &series))
	return series + ", " + title
}

// open gives the cards inside the folder with this name, "" for the first level.
func (f *folderTest) open(t *testing.T, name, order string) string {
	t.Helper()
	id := ""

	if name != "" {
		storeOK(t, f.db.QueryRow("SELECT id FROM library_folders WHERE name = ?", name).Scan(&id))
	}

	all := f.cards(t, store.ShelfQuery{View: "folders", FolderID: id, Order: order, Limit: 100})
	// Pages of two cards must give the same list.
	storeWant(t, strings.ReplaceAll(f.cards(t, store.ShelfQuery{View: "folders", FolderID: id, Order: order, Limit: 2}), " | ", ", "), all)

	return all
}

func TestFolderIsTheSeries(t *testing.T) {
	f := newFolderTest(t, "Asia/Star [LN]/Star v02.epub", "Asia/Star [LN]/Star v10.epub", "Asia/Star [LN]/Star v01.epub", "Asia/Star [LN]/Extra/Short.epub", "Asia/Star [LN]/Extra/Side.epub",
		"Asia/Moon/Moon 1.epub", "Asia/Moon/Moon 2.epub", "Alone/One.epub", "Both/Fern Hollow.epub", "Both/Fern Hollow.pdf", "Ann One/A.epub", "Ann One/B.epub", "root.epub")
	f.read(t, "Asia/Star [LN]/Star v02.epub", store.Book{Title: "Star v02", Series: in("Something else 7")})
	// The series is there although only one of its books was read.
	storeWant(t, f.at(t, "Asia/Star [LN]/Star v02.epub"), "Star 2, Star v02")
	f.read(t, "Asia/Star [LN]/Star v10.epub", store.Book{Title: "Star v10"})
	f.read(t, "Asia/Star [LN]/Star v01.epub", store.Book{})
	storeWant(t, f.at(t, "Asia/Star [LN]/Star v01.epub"), "Star 1, Star v01")
	// A folder inside a folder that has books is a series of its own, and its name says where it belongs.
	f.read(t, "Asia/Star [LN]/Extra/Short.epub", store.Book{Title: "Short"})
	f.read(t, "Asia/Star [LN]/Extra/Side.epub", store.Book{Title: "Side"})
	storeWant(t, f.at(t, "Asia/Star [LN]/Extra/Side.epub"), "Star: Extra -, Side")

	// A book that names this very series knows its number better than its file name.
	f.read(t, "Asia/Moon/Moon 1.epub", store.Book{Title: "First", Series: in("moon 5")})
	storeWant(t, f.at(t, "Asia/Moon/Moon 1.epub"), "Moon 5, First")
	f.read(t, "Asia/Moon/Moon 2.epub", store.Book{Title: "Second", Series: in("Moon 5")})
	// Now two books say 5, so nobody is believed, and the file names count for both.
	storeWant(t, f.at(t, "Asia/Moon/Moon 1.epub"), "Moon 1, First")
	storeWant(t, f.at(t, "Asia/Moon/Moon 2.epub"), "Moon 2, Second")

	// These folders are no series: one book, one book in two formats, and the name of the author.
	f.read(t, "Alone/One.epub", store.Book{Title: "One", Series: in("Own 3")})
	storeWant(t, f.at(t, "Alone/One.epub"), "Own 3, One")
	f.read(t, "Both/Fern Hollow.epub", store.Book{Title: "Fern Hollow"})
	storeWant(t, f.at(t, "Both/Fern Hollow.epub"), "none, Fern Hollow")
	f.read(t, "Ann One/A.epub", store.Book{Title: "A", People: by("One, Ann"), Series: in("Saga 1")})
	f.read(t, "Ann One/B.epub", store.Book{Title: "B", People: by("ANN ONE"), Series: in("Saga 2")})
	storeWant(t, f.at(t, "Ann One/A.epub"), "Saga 1, A")
	// A book without an author in the folder of a known author changes nothing.
	saveFound(t, f.c, f.source.ID, "tag", "One, Ann/C.pdf", "One, Ann/D.pdf")
	f.read(t, "One, Ann/C.pdf", store.Book{Title: "C"})
	storeWant(t, f.at(t, "One, Ann/C.pdf"), "none, C")
	catalogExec(t, f.db, "UPDATE books SET hidden_at = '"+catalogTime+"' WHERE title = 'C'")
	// An author who is known only later: the end of the scan sets the folder right.
	saveFound(t, f.c, f.source.ID, "tag", "Zed Late/E.pdf", "Zed Late/F.pdf", "z.epub")
	f.read(t, "Zed Late/E.pdf", store.Book{Title: "E"})
	storeWant(t, f.at(t, "Zed Late/E.pdf"), "Zed Late -, E")
	f.read(t, "z.epub", store.Book{Title: "Z", People: by("Zed Late")})
	storeOK(t, f.c.TidyFolders(t.Context(), f.source.ID))
	storeWant(t, f.at(t, "Zed Late/E.pdf"), "none, E")
	catalogExec(t, f.db, "UPDATE books SET hidden_at = '"+catalogTime+"' WHERE title IN ('E', 'Z')")
	f.read(t, "root.epub", store.Book{Title: "Root", Series: in("Own 4")})
	storeWant(t, f.at(t, "root.epub"), "Own 4, Root")

	// The three views. A folder with one book is shown as the book.
	storeWant(t, f.open(t, "", ""), "[Asia 2]*7(First), [Ann One 0]*2(A), Fern Hollow, One, Root")
	storeWant(t, f.open(t, "Asia", ""), "[Star 1]*5(Star v01), [Moon 0]*2(First)")
	storeWant(t, f.open(t, "Star", ""), "[Extra 0]*2(Short), Star v01, Star v02, Star v10")
	storeWant(t, f.cards(t, store.ShelfQuery{View: "series", Limit: 100}), "Moon*2(First), Own*2(One), Saga*2(A), Star*3(Star v01), Star: Extra*2(Short)")
	storeWant(t, f.pages(t, store.BookQuery{Limit: 100}), "A, B, Fern Hollow, First, One, Root, Second, Short, Side, Star v01, Star v02, Star v10")
	// The search finds the series of the folder.
	storeWant(t, strings.Contains(f.search(t, "moon"), "Moon 2"), true)
}

// TestFolderNumbers: where the number of a volume comes from when the file name has none.
func TestFolderNumbers(t *testing.T) {
	f := newFolderTest(t, "Oath/One.epub", "Oath/Two.epub", "Oath/Three.epub", "Oath/Four.epub", "Oath/Five 5 - Ann.epub")
	f.read(t, "Oath/One.epub", store.Book{Title: "Mantle (Oath Book 1)"})
	f.read(t, "Oath/Two.epub", store.Book{Title: "Drums", Series: in("The Oath of Ard 2")})
	f.read(t, "Oath/Three.epub", store.Book{Title: "Fall (Oath Book 8)", Series: in("Other 1", "Oath 3")})
	f.read(t, "Oath/Four.epub", store.Book{Title: "Bonds"})
	f.read(t, "Oath/Five 5 - Ann.epub", store.Book{Title: "Magic 9"})
	storeWant(t, f.open(t, "Oath", ""), "Mantle (Oath Book 1), Drums, Fall (Oath Book 8), Magic 9, Bonds")
	storeWant(t, f.at(t, "Oath/Three.epub"), "Oath 3, Fall (Oath Book 8)")
	storeWant(t, f.at(t, "Oath/Four.epub"), "Oath -, Bonds")
}

// TestFolderOfManyAuthors: a folder with books of many people is a shelf. The first books of a slow scan cannot tell yet, and the others set it right.
func TestFolderOfManyAuthors(t *testing.T) {
	f := newFolderTest(t, "Novels/a.epub", "Novels/b.epub", "Novels/c.epub", "Novels/d.epub", "Novels/e.epub")

	for i, author := range []string{"Ann One", "Bob Two", "Cy Three"} {
		f.read(t, "Novels/"+string(rune('a'+i))+".epub", store.Book{Title: "T" + author, People: by(author), Series: in("Own " + fmt.Sprint(i))})
	}

	storeWant(t, f.at(t, "Novels/a.epub"), "Novels 0, TAnn One")
	f.read(t, "Novels/d.epub", store.Book{Title: "TDan", People: by("Dan Four")})
	storeWant(t, f.at(t, "Novels/a.epub"), "Own 0, TAnn One")
	storeWant(t, f.at(t, "Novels/d.epub"), "none, TDan")
	storeWant(t, f.cards(t, store.ShelfQuery{View: "series", Limit: 9}), "Own*3(TAnn One)")
	storeWant(t, f.open(t, "", ""), "[Novels 0]*4(TAnn One)")

	// The other way: one person wrote most of them, and the others helped.
	g := newFolderTest(t, "Star/a.epub", "Star/b.epub", "Star/c.epub")

	for i, name := range []string{"a", "b", "c"} {
		g.read(t, "Star/"+name+".epub", store.Book{Title: name, People: append(by("Ann One"), by([]string{"Bob Two", "Cy Three", "Dan Four"}[i])...)})
	}

	storeWant(t, g.at(t, "Star/c.epub"), "Star -, c")
}

// TestFolderPlace: a folder opens by its id, knows its way back, and no path is ever in an answer.
func TestFolderPlace(t *testing.T) {
	f := newFolderTest(t, "Asia/Star/v1.epub", "Asia/Star/v2.epub", "Asia/Star/v3.epub")

	for i := 1; i <= 3; i++ {
		f.read(t, fmt.Sprintf("Asia/Star/v%d.epub", i), store.Book{Title: fmt.Sprint("Book ", i)})
	}

	cards, _, place, err := f.c.ShelfWithPlace(t.Context(), store.ShelfQuery{View: "folders", Limit: 9})
	storeOK(t, err)
	storeWant(t, []any{len(cards), place == nil, cards[0].ID, cards[0].Folder.Series == nil}, []any{1, true, "f:" + cards[0].Folder.ID, true})
	asia := cards[0].Folder.ID
	cards, _, place, err = f.c.ShelfWithPlace(t.Context(), store.ShelfQuery{View: "folders", FolderID: asia, Limit: 9})
	storeOK(t, err)
	storeWant(t, []any{place.ID, place.Name, place.Parent == nil, place.LibraryID}, []any{asia, "Asia", true, f.source.LibraryID})
	star := cards[0].Folder
	var series string
	storeOK(t, f.db.QueryRow("SELECT id FROM series WHERE name = 'Star'").Scan(&series))
	storeWant(t, *star.Series, series)
	_, _, place, err = f.c.ShelfWithPlace(t.Context(), store.ShelfQuery{View: "folders", FolderID: star.ID, Limit: 9})
	storeOK(t, err)
	storeWant(t, []string{place.Name, place.Parent.ID, place.Parent.Name}, []string{"Star", asia, "Asia"})

	// A folder of a removed library, and one that never was.
	catalogExec(t, f.db, "UPDATE libraries SET removed_at = ?", catalogTime)

	for _, id := range []string{star.ID, "no"} {
		if _, _, _, err := f.c.ShelfWithPlace(t.Context(), store.ShelfQuery{View: "folders", FolderID: id, Limit: 9}); err == nil || !strings.Contains(err.Error(), "folder") {
			t.Errorf("folder %q = %v, want an error about the folder", id, err)
		}
	}

	storeWant(t, f.open(t, "", ""), "")
}

// TestFolderKeepsTheOwnersChoice: what a person has set is never changed by folders, numbers or names.
func TestFolderKeepsTheOwnersChoice(t *testing.T) {
	f := newFolderTest(t, "Star/v1.epub", "Star/v2.epub")
	f.read(t, "Star/v1.epub", store.Book{Title: "one_two", People: by("---", "Ann One")})
	f.read(t, "Star/v2.epub", store.Book{Title: "Second"})
	storeWant(t, f.at(t, "Star/v1.epub"), "Star 1, one two")
	var id string
	storeOK(t, f.db.QueryRow("SELECT id FROM books WHERE title = 'one two'").Scan(&id))
	storeOK(t, f.c.SetSeries(t.Context(), id, &store.Series{Name: "Mine", Number: "9"}))
	catalogExec(t, f.db, "UPDATE books SET locked_fields = 'series title', title = 'My_Title' WHERE id = ?", id)
	f.read(t, "Star/v2.epub", store.Book{Title: "Second again"})
	f.read(t, "Star/v1.epub", store.Book{Title: "From the file"})
	catalogExec(t, f.db, "DELETE FROM catalog_settings")
	storeOK(t, f.c.TidyAll(t.Context()))
	storeWant(t, f.at(t, "Star/v1.epub"), "Mine 9, My_Title")
	storeWant(t, f.at(t, "Star/v2.epub"), "Star 2, Second again")

	// "From the file" gives the folder back at once.
	storeOK(t, f.c.SeriesFromFile(t.Context(), id))
	storeWant(t, f.at(t, "Star/v1.epub"), "Star 1, My_Title")
}

// TestFolderSwitch: a library can also be sorted by what the books say, and back.
func TestFolderSwitch(t *testing.T) {
	f := newFolderTest(t, "Star/v1.epub", "Star/v2.epub")
	f.read(t, "Star/v1.epub", store.Book{Title: "A", Series: in("Own 4")})
	f.read(t, "Star/v2.epub", store.Book{Title: "B"})
	catalogExec(t, f.db, "UPDATE libraries SET managed_by = 'BROWSER'")
	books, folders, name := "books", "folders", "New name"
	storeOK(t, f.c.UpdateBrowserLibrary(t.Context(), f.source.LibraryID, nil, &books))
	storeWant(t, []string{f.at(t, "Star/v1.epub"), f.at(t, "Star/v2.epub")}, []string{"Own 4, A", "none, B"})
	storeWant(t, f.cards(t, store.ShelfQuery{View: "series", Limit: 9}), "")
	// The folders can still be opened.
	storeWant(t, f.open(t, "", ""), "[Star 0]*2(A)")
	storeOK(t, f.c.UpdateBrowserLibrary(t.Context(), f.source.LibraryID, &name, &folders))
	storeWant(t, []string{f.at(t, "Star/v1.epub"), f.at(t, "Star/v2.epub")}, []string{"Star 1, A", "Star 2, B"})
}

// TestFolderChanges: new, moved and renamed files change the series of their neighbours too.
func TestFolderChanges(t *testing.T) {
	f := newFolderTest(t, "Star/v1.epub")
	f.read(t, "Star/v1.epub", store.Book{Title: "A"})
	storeWant(t, f.at(t, "Star/v1.epub"), "none, A")
	// A second file makes the folder a series, before anybody has read it.
	saveFound(t, f.c, f.source.ID, "tag", "Star/v2.epub")
	storeWant(t, f.at(t, "Star/v1.epub"), "Star 1, A")

	// A missing file keeps its place, so a disk that is off for a day changes nothing.
	catalogExec(t, f.db, "UPDATE files SET presence = 'MISSING' WHERE path = 'Star/v2.epub'")
	f.read(t, "Star/v1.epub", store.Book{Title: "A"})
	storeWant(t, f.at(t, "Star/v1.epub"), "Star 1, A")
}

// TestTidyOldCatalog: a catalog from before this version is sorted without opening a book, in batches, and a second time changes nothing.
func TestTidyOldCatalog(t *testing.T) {
	var paths []string

	for i := range 450 {
		paths = append(paths, fmt.Sprintf("Shelf/Saga %d/Saga_%d_v%02d.epub", i/9, i/9, i%9+1))
	}

	f := newFolderTest(t, paths...)

	for i, path := range paths {
		name := []string{"Ann One", "One, Ann", "ANN ONE", "---"}[i%4]
		f.read(t, path, store.Book{Title: fmt.Sprintf("Part %d", i%9+1), People: by(name)})
	}

	// This is how it looked before: no folders, no keys, one person for each spelling, and the names of the files as they were.
	catalogExec(t, f.db, `UPDATE books SET from_file = NULL, title = 'old_' || rowid; UPDATE files SET folder_id = NULL; DELETE FROM library_folders; DELETE FROM book_series;
		DELETE FROM catalog_settings; UPDATE people SET name_key = NULL; INSERT INTO people (id, name, sort_name) VALUES ('p2', 'One, Ann', 'One, Ann'), ('p3', '---', '---');
		UPDATE book_people SET person_id = 'p2' WHERE rowid % 3 = 1; UPDATE book_people SET person_id = 'p3' WHERE rowid % 3 = 2`)
	read := "SELECT COUNT(*) FROM files WHERE read_version = 1"
	snapshotValue(t, f.db.QueryRow(read), 450)
	begin := time.Now()
	storeOK(t, f.c.TidyAll(t.Context()))
	t.Logf("450 books took %s", time.Since(begin))
	snapshotValue(t, f.db.QueryRow(read), 450)
	storeWant(t, f.at(t, paths[10])[:9], "Saga 1 2,")
	snapshotValue(t, f.db.QueryRow("SELECT COUNT(*) FROM books WHERE title LIKE '%\\_%' ESCAPE '\\'"), 0)
	snapshotValue(t, f.db.QueryRow("SELECT group_concat(DISTINCT p.name) FROM book_people bp JOIN people p ON p.id = bp.person_id"), "Ann One")
	storeWant(t, strings.Count(f.cards(t, store.ShelfQuery{View: "series", Limit: 100}), "*9("), 50)
	state := "SELECT (SELECT group_concat(id || title || sort_title) FROM books) || (SELECT group_concat(book_id || series_id || position) FROM book_series) || (SELECT group_concat(id || name) FROM library_folders)"
	var before, after string
	storeOK(t, f.db.QueryRow(state).Scan(&before))
	catalogExec(t, f.db, "DELETE FROM catalog_settings")
	storeOK(t, f.c.TidyAll(t.Context()))
	storeOK(t, f.db.QueryRow(state).Scan(&after))
	storeWant(t, before == after, true)
}

// TestFoldersLikeARealLibrary has the shape of a real library of 1,350 books: most books name no series, but they lie in folders.
func TestFoldersLikeARealLibrary(t *testing.T) {
	var paths []string
	add := func(folder string, books int) {
		for i := range books {
			paths = append(paths, fmt.Sprintf("%s/_site.com_%s_v%02d.epub", folder, strings.ReplaceAll(folder[strings.LastIndex(folder, "/")+1:], " ", "_"), i+1))
		}
	}

	for i := range 59 {
		add(fmt.Sprintf("Far East/Tale %02d [LN]", i), 8)
	}

	for i := range 113 {
		add(fmt.Sprintf("World %03d", i), 7)
	}

	for i := range 3 {
		add(fmt.Sprintf("Kingdom/Part %d", i), 3)
	}

	for i := range 4 {
		add(fmt.Sprintf("Order/Cycle %d", i), 3)
	}

	db, c, s := contentSetup(t, paths...)
	defer db.Close()
	f := &folderTest{&shelf{db: db, c: c, ids: map[string]string{}}, s}
	begin := time.Now()
	files := map[string]store.File{}

	for _, file := range storeFiles(t, c, s.ID) {
		files[file.Path] = file
	}

	for i, path := range paths {
		b := store.Book{People: by("Ann One")}

		// Every ninth book names a series, and hardly ever the one of its folder.
		if i%9 == 0 {
			b.Series = in(fmt.Sprintf("Own %d 1", i))
		}

		storeOK(t, c.SaveContent(t.Context(), files[path].ID, files[path].Tag, store.FileContent{Version: 1, Book: b}))
	}

	t.Logf("%d books saved in %s", len(paths), time.Since(begin))
	count := func(q store.ShelfQuery) int {
		q.Limit = 5000
		cards, _, err := c.Shelf(t.Context(), q)
		storeOK(t, err)
		return len(cards)
	}

	storeWant(t, []int{count(store.ShelfQuery{View: "folders"}), count(store.ShelfQuery{View: "series"}), len(paths)}, []int{116, 179, 59*8 + 113*7 + 9 + 12})
	storeWant(t, f.at(t, "World 007/_site.com_World_007_v03.epub"), "World 007 3, World 007 v03")
	storeWant(t, f.open(t, "Kingdom", ""), "[Part 0 0]*3(Part 0 v01), [Part 1 0]*3(Part 1 v01), [Part 2 0]*3(Part 2 v01)")
}

// TestFoldersFast keeps the first level fast with 5,000 books in 500 folders. The limit is high because the race detector on GitHub is about 40 times slower.
// With 20,000 books in 2,000 folders, the first level took 0.27 seconds on a laptop on 2027-01-01.
func TestFoldersFast(t *testing.T) {
	t.Parallel()
	s := newShelf(t)
	catalogExec(t, s.db, `CREATE TEMP TABLE n AS WITH RECURSIVE c(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM c WHERE i < 5000) SELECT i FROM c;
		INSERT INTO library_folders (id, source_id, parent_id, path, name, sort_name) SELECT 'd' || i, 's', CASE WHEN i > 80 THEN 'd' || (i % 80 + 1) END, 'x' || i, 'F' || i, 'F' || i FROM n WHERE i <= 500;
		INSERT INTO books (id, library_id, title, sort_title, added_at) SELECT 'b' || i, 'l', 'T' || i, 'T' || i, '`+catalogTime+`' FROM n;
		INSERT INTO editions (id, book_id, format, added_at) SELECT 'e' || i, 'b' || i, 'EPUB', '`+catalogTime+`' FROM n`)
	tx, err := s.db.BeginTx(t.Context(), &sql.TxOptions{})
	storeOK(t, err)

	for i := 1; i <= 5000; i++ {
		id := fmt.Sprint("x", i)
		_, err := tx.Exec(catalogInsertFile, id, "s", id+".epub", "EPUB", nil, nil)
		storeOK(t, err)
	}

	storeOK(t, tx.Commit())
	catalogExec(t, s.db, "UPDATE files SET folder_id = 'd' || (substr(id, 2) % 500 + 1); INSERT INTO edition_files (file_id, edition_id, position) SELECT 'x' || i, 'e' || i, 1 FROM n")

	for name, q := range map[string]store.ShelfQuery{"first level": {View: "folders", Limit: 60}, "inside": {View: "folders", FolderID: "d5", Limit: 5}, "newest": {View: "folders", Limit: 60, Order: "added"}} {
		begin := time.Now()
		cards, _, err := s.c.Shelf(t.Context(), q)
		took := time.Since(begin)
		t.Logf("%s: %s", name, took)

		if err != nil || len(cards) != q.Limit || took > 10*time.Second {
			t.Errorf("%s: %d cards in %s, %v", name, len(cards), took, err)
		}
	}
}

func TestLibraryUnread(t *testing.T) {
	f := newFolderTest(t, "a.epub", "b.epub", "c.pdf")
	versions := map[string]int{"EPUB": 1, "PDF": 1}
	unread := func() int {
		t.Helper()
		got, err := f.c.LibraryUnread(t.Context(), "", versions)
		storeOK(t, err)
		return got[f.source.LibraryID]
	}

	storeWant(t, unread(), 3)
	f.read(t, "a.epub", store.Book{Title: "A"})
	storeWant(t, unread(), 2)
	catalogExec(t, f.db, "UPDATE files SET presence = 'MISSING' WHERE path = 'c.pdf'")
	storeWant(t, unread(), 1)
}

func TestFolderTitleOrderAcrossPages(t *testing.T) {
	paths := []string{"Zebra/North/A.epub", "Zebra/North/B.epub", "Amber/C.epub", "Amber/D.epub", "Apex.epub"}
	f := newFolderTest(t, paths...)

	for _, path := range paths {
		f.read(t, path, store.Book{})
	}

	storeWant(t, f.cards(t, store.ShelfQuery{View: "folders", Order: "title", Limit: 1}), "[Zebra 1]*2(A) | [Amber 0]*2(C) | Apex")
}
