package tests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/store"
)

func storeTestDB(t *testing.T, dir string) (*sql.DB, *store.Catalog) {
	t.Helper()
	db, path := snapshotDB(t, dir)
	logger, _ := snapshotLogger()
	_, err := store.Migrate(db, path, logger)
	storeOK(t, err)
	return db, store.NewCatalog(db)
}

func storeOK(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func storeWant[T any](t *testing.T, got, want T) {
	t.Helper()

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func storeTestSource(t *testing.T, c *store.Catalog, libraryID, id string) store.Source {
	t.Helper()
	s, err := c.AddSource(context.Background(), store.Source{
		ID: id, LibraryID: libraryID, Driver: "fs", DisplayName: id,
	})

	storeOK(t, err)
	return s
}

func storeTestLibrary(t *testing.T, c *store.Catalog, kind format.Kind) store.Source {
	t.Helper()
	library, err := c.AddLibrary(context.Background(), "Library", kind)
	storeOK(t, err)
	return storeTestSource(t, c, library.ID, "main")
}

func storeSave(t *testing.T, c *store.Catalog, sourceID string, page []store.FoundFile, want store.SaveResult) {
	t.Helper()
	got, err := c.SaveFiles(context.Background(), sourceID, page)
	storeOK(t, err)
	storeWant(t, got, want)
}

func storeFiles(t *testing.T, c *store.Catalog, sourceID string) []store.File {
	t.Helper()
	files, err := c.Files(context.Background(), sourceID)
	storeOK(t, err)
	return files
}

// TestStoreLibrariesAndSources checks the saved values and list order.
func TestStoreLibrariesAndSources(t *testing.T) {
	_, c := storeTestDB(t, testDir(t))
	ctx := context.Background()
	start := time.Now().Add(-time.Second)
	z, err := c.AddLibrary(ctx, "Zebra", format.Ebook)
	storeOK(t, err)
	a, err := c.AddLibrary(ctx, "Audio", format.Audiobook)
	storeOK(t, err)
	end := time.Now().Add(time.Second)
	storeWant(t, z, store.Library{ID: z.ID, Name: "Zebra", SortBy: "FOLDERS", ManagedBy: "FILE", Kind: format.Ebook, CreatedAt: z.CreatedAt})
	storeWant(t, a, store.Library{ID: a.ID, Name: "Audio", SortBy: "FOLDERS", ManagedBy: "FILE", Kind: format.Audiobook, CreatedAt: a.CreatedAt})

	if z.ID == a.ID || z.ID == "" || a.ID == "" {
		t.Fatalf("library IDs = %q, %q", z.ID, a.ID)
	}

	libraries, err := c.Libraries(ctx)
	storeOK(t, err)
	storeWant(t, libraries, []store.Library{a, z})

	for _, library := range libraries {
		if library.CreatedAt.Location() != time.UTC || library.CreatedAt.Before(start) || library.CreatedAt.After(end) {
			t.Fatalf("%s created at %v (%v), want UTC between %v and %v", library.Name, library.CreatedAt, library.CreatedAt.Location(), start, end)
		}
	}

	second := store.Source{ID: "a", LibraryID: z.ID, Driver: "fs", DisplayName: "Remote", Settings: `{"root":"/books"}`, State: "OK"}
	first := store.Source{ID: "z", LibraryID: z.ID, Driver: "fs", DisplayName: "Local", State: "MISSING"}
	savedSecond, err := c.AddSource(ctx, second)
	storeOK(t, err)
	savedFirst, err := c.AddSource(ctx, first)
	storeOK(t, err)
	second.State = "NEVER_SCANNED"
	first.State = "NEVER_SCANNED"
	first.Settings = "{}"
	storeWant(t, savedSecond, second)
	storeWant(t, savedFirst, first)
	sources, err := c.Sources(ctx, z.ID)
	storeOK(t, err)
	storeWant(t, sources, []store.Source{first, second})
	sources, err = c.Sources(ctx, a.ID)
	storeOK(t, err)
	storeWant(t, sources, []store.Source{})
}

// TestStoreSaveFilesCounts checks scan counts and rollback of a bad page.
func TestStoreSaveFilesCounts(t *testing.T) {
	_, c := storeTestDB(t, testDir(t))
	s := storeTestLibrary(t, c, format.Ebook)
	page := make([]store.FoundFile, 100)

	for i := range page {
		page[i] = store.FoundFile{Path: fmt.Sprintf("%03d.epub", i), Size: int64(i), Tag: "first", Format: "EPUB"}
	}

	storeSave(t, c, s.ID, page, store.SaveResult{New: 100})
	before := storeFiles(t, c, s.ID)
	storeWant(t, len(before), len(page))
	page[0].Size = 123
	page[0].ModTime = time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	storeSave(t, c, s.ID, page, store.SaveResult{Same: 100})
	after := storeFiles(t, c, s.ID)
	storeWant(t, len(after), len(page))

	for i, file := range after {
		storeWant(t, file.Path, page[i].Path)
		storeWant(t, file.Size, page[i].Size)
		storeWant(t, file.ModTime, page[i].ModTime)
		storeWant(t, file.ID, before[i].ID)
		storeWant(t, file.FirstSeenAt, before[i].FirstSeenAt)
	}

	page[42].Tag = "second"
	storeSave(t, c, s.ID, page, store.SaveResult{Changed: 1, Same: 99})
	before = storeFiles(t, c, s.ID)
	storeWant(t, len(before), len(page))
	storeWant(t, before[42].Tag, page[42].Tag)
	storeSave(t, c, s.ID, nil, store.SaveResult{})
	storeWant(t, storeFiles(t, c, s.ID), before)
	badPage := []store.FoundFile{
		{Path: "new.epub", Size: 10, Tag: "new", Format: "EPUB"},
		{Path: page[0].Path, Size: 20, Tag: "updated", Format: "EPUB"},
		{Path: "bad.epub", Size: 30, Tag: "bad", Format: "UNKNOWN"},
	}

	result, err := c.SaveFiles(context.Background(), s.ID, badPage)

	if err == nil {
		t.Fatal("SaveFiles accepted an unknown format")
	}

	storeWant(t, result, store.SaveResult{})
	storeWant(t, storeFiles(t, c, s.ID), before)
}

// TestStoreChangedFileForgetsOldContent checks what a changed file clears and keeps.
func TestStoreChangedFileForgetsOldContent(t *testing.T) {
	db, c := storeTestDB(t, testDir(t))
	ctx := context.Background()
	s := storeTestLibrary(t, c, format.Audiobook)
	page := []store.FoundFile{
		{Path: "one.mp3", Size: 12, Tag: "one", Format: "MP3"},
		{Path: "two.mp3", Size: 30, Tag: "two", Format: "MP3"},
	}

	storeSave(t, c, s.ID, page, store.SaveResult{New: 2})
	files := storeFiles(t, c, s.ID)
	storeWant(t, len(files), 2)
	first, second := files[0], files[1]
	b, err := c.AddBook(ctx, store.Book{LibraryID: s.LibraryID, Title: "Dune"})
	storeOK(t, err)
	e, err := c.AddEdition(ctx, b.ID, "MP3")
	storeOK(t, err)
	storeOK(t, c.LinkFile(ctx, e.ID, first.ID, 4))
	const stamp = "2026-12-28T00:00:00.000Z"
	// The scanner fills these columns after it reads the file's content.
	catalogExec(t, db, `UPDATE files SET sha256 = 'sha', koreader_hash = 'ko', duration_seconds = 60.5, meta_error = 'warning' WHERE id = ?`, first.ID)
	catalogExec(t, db, `INSERT INTO chapters (file_id, position, title, start_seconds)
		VALUES (?, 1, 'Start', 0), (?, 2, 'Middle', 15.5), (?, 1, 'Other', 0)`, first.ID, first.ID, second.ID)
	catalogExec(t, db, `INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('ann', 'ann', 'hash', 'owner', ?)`, stamp)
	catalogExec(t, db, `INSERT INTO progress (user_id, edition_id, form, locator, total_progression, version, content_stamp, device_label, updated_at)
		VALUES ('ann', ?, 'ORIGINAL', '{"t":15.5}', 0.25, 3, 'sha', 'phone', ?)`, e.ID, stamp)
	catalogExec(t, db, `INSERT INTO book_state (user_id, book_id, status, favorited_at, started_at, updated_at)
		VALUES ('ann', ?, 'READING', ?, ?, ?)`, b.ID, stamp, stamp, stamp)

	checkReader := func() {
		// JSON arrays compare every column of both reader rows, including NULL values.
		snapshotValue(t, db.QueryRow(`SELECT json_group_array(json_array(user_id, edition_id, form, locator,
			total_progression, version, content_stamp, device_label, updated_at)) FROM progress`),
			fmt.Sprintf(`[["ann",%q,"ORIGINAL","{\"t\":15.5}",0.25,3,"sha","phone",%q]]`, e.ID, stamp))
		snapshotValue(t, db.QueryRow(`SELECT json_group_array(json_array(user_id, book_id, status, favorited_at,
			started_at, finished_at, updated_at)) FROM book_state`),
			fmt.Sprintf(`[["ann",%q,"READING",%q,%q,null,%q]]`, b.ID, stamp, stamp, stamp))
	}

	// Chapter arrays compare position, title and start time in position order.
	const chapters = `SELECT json_group_array(json_array(position, title, start_seconds))
		FROM (SELECT * FROM chapters WHERE file_id = ? ORDER BY position)`
	checkFile := func(want store.File) {
		got := storeFiles(t, c, s.ID)
		storeWant(t, len(got), 2)
		// LastSeenAt is the scan time. Compare the other values with the expected row.
		want.LastSeenAt = got[0].LastSeenAt
		storeWant(t, got, []store.File{want, second})
		book, err := c.Book(ctx, b.ID)
		storeOK(t, err)
		storeWant(t, len(book.Editions), 1)
		edition := e
		edition.Files = []store.EditionFile{{File: want, Position: 4}}
		storeWant(t, book.Editions[0], edition)
		checkReader()
		snapshotValue(t, db.QueryRow(chapters, second.ID), `[[1,"Other",0.0]]`)
	}

	storeSave(t, c, s.ID, page[:1], store.SaveResult{Same: 1})
	kept := first
	kept.SHA256, kept.KOReaderHash, kept.DurationSeconds, kept.MetaError = "sha", "ko", 60.5, "warning"
	checkFile(kept)
	snapshotValue(t, db.QueryRow(chapters, first.ID), `[[1,"Start",0.0],[2,"Middle",15.5]]`)

	page[0].Tag, page[0].Size = "replaced", 90
	page[0].ModTime = time.Date(2026, 12, 28, 9, 0, 0, 123000000, time.FixedZone("east", 3600))
	storeSave(t, c, s.ID, page[:1], store.SaveResult{Changed: 1})
	first.Tag, first.Size, first.ModTime = page[0].Tag, page[0].Size, page[0].ModTime.UTC()
	checkFile(first)
	snapshotValue(t, db.QueryRow(chapters, first.ID), `[]`)
	// The stored time includes milliseconds and the UTC suffix.
	snapshotValue(t, db.QueryRow("SELECT mtime FROM files WHERE id = ?", first.ID), "2026-12-28T08:00:00.123Z")
	snapshotValue(t, db.QueryRow("SELECT mtime IS NULL FROM files WHERE id = ?", second.ID), true)
	// The API reads empty values for NULL. Check the stored values are NULL as well.
	snapshotValue(t, db.QueryRow(`SELECT sha256 IS NULL AND koreader_hash IS NULL AND duration_seconds IS NULL AND meta_error IS NULL
		FROM files WHERE id = ?`, first.ID), true)

	page[0].Format = "M4B"
	storeSave(t, c, s.ID, page[:1], store.SaveResult{Changed: 1})
	first.Format = "M4B"
	checkFile(first)
}

// TestStoreFileComesBack checks that a scan brings back only the files it sees.
func TestStoreFileComesBack(t *testing.T) {
	db, c := storeTestDB(t, testDir(t))
	s := storeTestLibrary(t, c, format.Ebook)
	page := []store.FoundFile{
		{Path: "a.epub", Tag: "a", Format: "EPUB"},
		{Path: "b.epub", Tag: "b", Format: "EPUB"},
		{Path: "c.epub", Tag: "c", Format: "EPUB"},
	}

	storeSave(t, c, s.ID, page, store.SaveResult{New: 3})
	before := storeFiles(t, c, s.ID)
	storeWant(t, len(before), 3)
	catalogExec(t, db, "UPDATE files SET presence = 'MISSING' WHERE id IN (?, ?)", before[0].ID, before[2].ID)
	catalogExec(t, db, "UPDATE files SET presence = 'ABSENT_ONCE' WHERE id = ?", before[1].ID)
	before = storeFiles(t, c, s.ID)
	storeSave(t, c, s.ID, page[:2], store.SaveResult{Same: 2})
	after := storeFiles(t, c, s.ID)
	storeWant(t, len(after), 3)

	for i := range page[:2] {
		before[i].Presence = "PRESENT"
		before[i].LastSeenAt = after[i].LastSeenAt
	}

	storeWant(t, after, before)
}

// TestStoreOddNames checks that both catalog reads return the original path bytes.
func TestStoreOddNames(t *testing.T) {
	db, c := storeTestDB(t, testDir(t))
	ctx := context.Background()
	s := storeTestLibrary(t, c, format.Ebook)
	page := []store.FoundFile{
		{Path: "caf\xe9.epub", Tag: "one", Format: "EPUB"},
		{Path: "caf\xe8.epub", Tag: "two", Format: "EPUB"},
		{Path: "a\\b.epub", Tag: "three", Format: "EPUB"},
	}

	storeSave(t, c, s.ID, page, store.SaveResult{New: 3})
	files := storeFiles(t, c, s.ID)
	storeWant(t, len(files), 3)
	b, err := c.AddBook(ctx, store.Book{LibraryID: s.LibraryID, Title: "Odd names"})
	storeOK(t, err)
	e, err := c.AddEdition(ctx, b.ID, "EPUB")
	storeOK(t, err)
	want := []string{page[2].Path, page[1].Path, page[0].Path}
	parts := make([]store.EditionFile, len(want))

	for i, file := range files {
		storeWant(t, file.Path, want[i])
		// The saved path must use the encoded spelling even when the API round trip succeeds.
		snapshotValue(t, db.QueryRow("SELECT path FROM files WHERE id = ?", file.ID), store.EncodePath(want[i]))
		storeOK(t, c.LinkFile(ctx, e.ID, file.ID, i+1))
		parts[i] = store.EditionFile{File: file, Position: i + 1}
	}

	book, err := c.Book(ctx, b.ID)
	storeOK(t, err)
	e.Files = parts
	storeWant(t, book.Editions, []store.Edition{e})
	storeSave(t, c, s.ID, page, store.SaveResult{Same: 3})
}

// TestStoreAudiobook checks part order, copies and relinking.
func TestStoreAudiobook(t *testing.T) {
	db, c := storeTestDB(t, testDir(t))
	ctx := context.Background()
	s := storeTestLibrary(t, c, format.Audiobook)
	replica := storeTestSource(t, c, s.LibraryID, "replica")
	b, err := c.AddBook(ctx, store.Book{LibraryID: s.LibraryID, Title: "Audiobook"})
	storeOK(t, err)
	e, err := c.AddEdition(ctx, b.ID, "MP3")
	storeOK(t, err)
	other, err := c.AddEdition(ctx, b.ID, "MP3")
	storeOK(t, err)
	page := make([]store.FoundFile, 30)

	for i := range page {
		page[i] = store.FoundFile{Path: fmt.Sprintf("part-%02d.mp3", i+1), Tag: "v1", Format: "MP3"}
	}

	storeSave(t, c, s.ID, page, store.SaveResult{New: 30})
	files := storeFiles(t, c, s.ID)
	storeWant(t, len(files), 30)
	want := make([]store.EditionFile, 30)

	// A step of 7 visits each of the 30 positions once before repeating.
	for i := range files {
		j := (i*7 + 11) % len(files)
		storeWant(t, files[j].Path, page[j].Path)
		storeOK(t, c.LinkFile(ctx, e.ID, files[j].ID, j+1))
		want[j] = store.EditionFile{File: files[j], Position: j + 1}
	}

	checkParts := func(want []store.EditionFile) {
		t.Helper()
		got, err := c.Book(ctx, b.ID)
		storeOK(t, err)
		storeWant(t, len(got.Editions), 2)
		editions := []store.Edition{e, other}
		editions[0].Files = want
		editions[1].Files = []store.EditionFile{}
		slices.SortFunc(editions, func(a, b store.Edition) int {
			if order := a.AddedAt.Compare(b.AddedAt); order != 0 {
				return order
			}

			return strings.Compare(a.ID, b.ID)
		})

		storeWant(t, got.Editions, editions)
	}

	checkParts(want)

	storeSave(t, c, replica.ID, page[11:12], store.SaveResult{New: 1})
	copies := storeFiles(t, c, replica.ID)
	storeWant(t, len(copies), 1)
	copyOfPart := store.EditionFile{File: copies[0], Position: 12}
	storeOK(t, c.LinkFile(ctx, e.ID, copyOfPart.ID, 12))
	want = slices.Insert(want, 12, copyOfPart)
	checkParts(want)

	catalogExec(t, db, "UPDATE files SET presence = 'MISSING' WHERE id = ?", files[11].ID)
	want[11].Presence = "MISSING"
	want[11], want[12] = want[12], want[11]
	checkParts(want)

	moved := want[0]
	moved.Position = 31
	storeOK(t, c.LinkFile(ctx, e.ID, moved.ID, 31))
	want = append(want[1:], moved)
	checkParts(want)

	if err := c.LinkFile(ctx, other.ID, moved.ID, 1); err == nil {
		t.Fatal("LinkFile moved a file to another edition")
	}

	checkParts(want)
}

// TestStoreUpdateBook checks metadata, owner locks and optional columns.
func TestStoreUpdateBook(t *testing.T) {
	db, c := storeTestDB(t, testDir(t))
	ctx := context.Background()
	s := storeTestLibrary(t, c, format.Ebook)
	input := store.Book{
		ID: "caller-id", LibraryID: s.LibraryID, Title: "Dune", Subtitle: "First",
		Description: "Desert", Language: "en", Publisher: "First press", Published: "1965",
		Identifiers: map[string]string{"isbn": "9780441172719"},
		AddedAt:     time.Unix(1, 0), HiddenAt: time.Unix(2, 0), LockedFields: []string{"title"},
		Editions: []store.Edition{{ID: "caller-edition"}},
	}

	b, err := c.AddBook(ctx, input)
	storeOK(t, err)

	if b.ID == "" || b.ID == input.ID || b.AddedAt.IsZero() || b.AddedAt.Equal(input.AddedAt) {
		t.Fatalf("AddBook did not set a new ID and time: %#v", b)
	}

	want := input
	want.ID, want.AddedAt, want.SortTitle = b.ID, b.AddedAt, input.Title
	want.HiddenAt, want.LockedFields, want.Editions = time.Time{}, nil, nil
	// Nobody is named in this book. The lists are empty and not nil.
	want.People, want.Series, want.Subjects = []store.Person{}, []store.Series{}, []string{}
	checkBook := func(got, expected store.Book) {
		t.Helper()
		storeWant(t, len(got.Editions), 0)

		if len(got.LockedFields) == 0 {
			got.LockedFields = nil
		}

		got.Editions = nil
		storeWant(t, got, expected)
	}

	readBook := func(expected store.Book) {
		t.Helper()
		got, err := c.Book(ctx, b.ID)
		storeOK(t, err)
		checkBook(got, expected)
	}

	checkBook(b, want)
	readBook(want)

	other, err := c.AddLibrary(ctx, "Other", format.Ebook)
	storeOK(t, err)
	next := store.Book{
		ID: b.ID, LibraryID: other.ID, Title: "Dune Messiah", SortTitle: "Messiah, Dune",
		Subtitle: "Second", Description: "Court", Language: "fr", Publisher: "Second press", Published: "1969",
		Identifiers: map[string]string{"isbn": "second"}, LockedFields: []string{"title"},
		AddedAt: time.Unix(3, 0), HiddenAt: time.Unix(4, 0),
	}

	storeOK(t, c.UpdateBook(ctx, next))
	want = next
	want.LibraryID, want.AddedAt, want.HiddenAt, want.LockedFields = s.LibraryID, b.AddedAt, time.Time{}, nil
	want.People, want.Series, want.Subjects = []store.Person{}, []store.Series{}, []string{}
	readBook(want)

	// A title from an old file name can hold the byte E9. The saved text must be valid UTF-8.
	odd, err := c.AddBook(ctx, store.Book{LibraryID: s.LibraryID, Title: "caf\xe9", Publisher: "\xff"})
	storeOK(t, err)
	storeWant(t, []string{odd.Title, odd.SortTitle, odd.Publisher}, []string{"caf\uFFFD", "caf\uFFFD", "\uFFFD"})

	const hidden = "2026-12-28T00:00:00.000Z"
	catalogExec(t, db, "UPDATE books SET locked_fields = 'title publisher', hidden_at = ? WHERE id = ?", hidden, b.ID)
	want.HiddenAt = time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	want.LockedFields = []string{"title", "publisher"}
	next.Title, next.SortTitle, next.Publisher = "Children of Dune", "Children", "Third press"
	next.Subtitle, next.Description, next.Language, next.Published = "Third", "", "de", "1976"
	next.Identifiers, next.LockedFields = map[string]string{"isbn": "third", "asin": "third-code"}, nil
	storeOK(t, c.UpdateBook(ctx, next))
	want.Subtitle, want.Description = next.Subtitle, next.Description
	want.Language, want.Published, want.Identifiers = next.Language, next.Published, next.Identifiers
	readBook(want)
	// An empty description reads as an empty string. The database must store NULL.
	snapshotValue(t, db.QueryRow("SELECT description IS NULL FROM books WHERE id = ?", b.ID), true)

	catalogExec(t, db, "UPDATE books SET locked_fields = 'sort_title' WHERE id = ?", b.ID)
	next.Title, next.SortTitle = "God Emperor of Dune", "Emperor"
	storeOK(t, c.UpdateBook(ctx, next))
	want.Title, want.Publisher, want.LockedFields = next.Title, next.Publisher, []string{"sort_title"}
	readBook(want)

	catalogExec(t, db, "UPDATE books SET locked_fields = 'title' WHERE id = ?", b.ID)
	next.Title, next.SortTitle, next.Subtitle = "Heretics of Dune", "Heretics", "Fifth"
	storeOK(t, c.UpdateBook(ctx, next))
	// A title that the owner has set also keeps its place in the order.
	want.Subtitle, want.LockedFields = next.Subtitle, []string{"title"}
	readBook(want)

	catalogExec(t, db, "UPDATE books SET locked_fields = '' WHERE id = ?", b.ID)
	next.SortTitle = ""
	storeOK(t, c.UpdateBook(ctx, next))
	want.Title, want.SortTitle, want.LockedFields = next.Title, next.Title, nil
	readBook(want)
}

// TestStoreRefusals checks that bad inputs leave all six catalog tables the same size.
func TestStoreRefusals(t *testing.T) {
	db, c := storeTestDB(t, testDir(t))
	ctx := context.Background()
	s := storeTestLibrary(t, c, format.Ebook)
	other, err := c.AddLibrary(ctx, "Other", format.Ebook)
	storeOK(t, err)
	remote := storeTestSource(t, c, other.ID, "remote")
	b, err := c.AddBook(ctx, store.Book{LibraryID: s.LibraryID, Title: "Dune"})
	storeOK(t, err)
	e, err := c.AddEdition(ctx, b.ID, "EPUB")
	storeOK(t, err)
	goodFile := store.FoundFile{Path: "dune.epub", Size: 10, Tag: "v1", Format: "EPUB"}
	storeSave(t, c, s.ID, []store.FoundFile{goodFile}, store.SaveResult{New: 1})
	storeSave(t, c, remote.ID, []store.FoundFile{goodFile}, store.SaveResult{New: 1})
	localFiles, remoteFiles := storeFiles(t, c, s.ID), storeFiles(t, c, remote.ID)
	storeWant(t, len(localFiles), 1)
	storeWant(t, len(remoteFiles), 1)

	counts := func(t *testing.T) [6]int {
		t.Helper()
		var n [6]int
		// Each subquery counts one table, so one row holds all six counts.
		err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM libraries), (SELECT COUNT(*) FROM sources),
			(SELECT COUNT(*) FROM files), (SELECT COUNT(*) FROM books), (SELECT COUNT(*) FROM editions),
			(SELECT COUNT(*) FROM edition_files)`).Scan(&n[0], &n[1], &n[2], &n[3], &n[4], &n[5])
		storeOK(t, err)
		return n
	}

	before := counts(t)
	goodSource := store.Source{ID: "candidate", LibraryID: s.LibraryID, Driver: "fs", DisplayName: "Candidate", Settings: "{}"}
	addSource := func(change func(*store.Source)) error {
		input := goodSource
		change(&input)
		_, err := c.AddSource(ctx, input)
		return err
	}

	save := func(change func(*store.FoundFile)) error {
		input := goodFile
		input.Path = "candidate.epub"
		change(&input)
		_, err := c.SaveFiles(ctx, s.ID, []store.FoundFile{input})
		return err
	}

	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"empty library name", func() error {
			_, err := c.AddLibrary(ctx, "", format.Ebook)
			return err
		}},
		{"unknown library kind", func() error {
			_, err := c.AddLibrary(ctx, "Candidate", format.Kind("UNKNOWN"))
			return err
		}},
		{"empty source id", func() error {
			return addSource(func(s *store.Source) {
				s.ID = ""
			})
		}},
		{"empty source driver", func() error {
			return addSource(func(s *store.Source) {
				s.Driver = ""
			})
		}},
		{"empty source display name", func() error {
			return addSource(func(s *store.Source) {
				s.DisplayName = ""
			})
		}},
		{"bad source settings", func() error {
			return addSource(func(s *store.Source) {
				s.Settings = "{"
			})
		}},
		{"empty file path", func() error {
			return save(func(f *store.FoundFile) {
				f.Path = ""
			})
		}},
		{"empty file tag", func() error {
			return save(func(f *store.FoundFile) {
				f.Tag = ""
			})
		}},
		{"negative file size", func() error {
			return save(func(f *store.FoundFile) {
				f.Size = -1
			})
		}},
		{"unknown file format", func() error {
			return save(func(f *store.FoundFile) {
				f.Format = "UNKNOWN"
			})
		}},
		{"empty new book title", func() error {
			_, err := c.AddBook(ctx, store.Book{LibraryID: s.LibraryID})
			return err
		}},
		{"empty updated book title", func() error {
			input := b
			input.Title = ""
			return c.UpdateBook(ctx, input)
		}},
		{"unknown edition format", func() error {
			_, err := c.AddEdition(ctx, b.ID, "UNKNOWN")
			return err
		}},
		{"zero position", func() error {
			return c.LinkFile(ctx, e.ID, localFiles[0].ID, 0)
		}},
		{"file from another library", func() error {
			return c.LinkFile(ctx, e.ID, remoteFiles[0].ID, 1)
		}},
		{"zero limit", func() error {
			_, err := c.Books(ctx, s.LibraryID, store.BookCursor{}, 0)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); err == nil {
				t.Error("invalid input was accepted")
			}

			storeWant(t, counts(t), before)
			book, err := c.Book(ctx, b.ID)
			storeOK(t, err)
			storeWant(t, book.Title, b.Title)
		})
	}
}

// TestStoreNotFound checks the error code and ID for each missing reference.
func TestStoreNotFound(t *testing.T) {
	_, c := storeTestDB(t, testDir(t))
	ctx := context.Background()
	s := storeTestLibrary(t, c, format.Ebook)
	b, err := c.AddBook(ctx, store.Book{LibraryID: s.LibraryID, Title: "Dune"})
	storeOK(t, err)
	e, err := c.AddEdition(ctx, b.ID, "EPUB")
	storeOK(t, err)
	page := []store.FoundFile{{Path: "dune.epub", Tag: "v1", Format: "EPUB"}}
	storeSave(t, c, s.ID, page, store.SaveResult{New: 1})
	files := storeFiles(t, c, s.ID)
	storeWant(t, len(files), 1)
	const missing = "unknown-42"

	for _, tc := range []struct {
		name string
		kind string
		call func() error
	}{
		{"AddSource", "library", func() error {
			_, err := c.AddSource(ctx, store.Source{ID: "new", LibraryID: missing, Driver: "fs", DisplayName: "New"})
			return err
		}},
		{"Sources", "library", func() error {
			_, err := c.Sources(ctx, missing)
			return err
		}},
		{"SaveFiles", "source", func() error {
			_, err := c.SaveFiles(ctx, missing, page)
			return err
		}},
		{"SaveFiles empty", "source", func() error {
			_, err := c.SaveFiles(ctx, missing, nil)
			return err
		}},
		{"Files", "source", func() error {
			_, err := c.Files(ctx, missing)
			return err
		}},
		{"AddBook", "library", func() error {
			_, err := c.AddBook(ctx, store.Book{LibraryID: missing, Title: "Dune"})
			return err
		}},
		{"UpdateBook", "book", func() error {
			return c.UpdateBook(ctx, store.Book{ID: missing, Title: "Dune"})
		}},
		{"AddEdition", "book", func() error {
			_, err := c.AddEdition(ctx, missing, "EPUB")
			return err
		}},
		{"LinkFile edition", "edition", func() error {
			return c.LinkFile(ctx, missing, files[0].ID, 1)
		}},
		{"LinkFile file", "file", func() error {
			return c.LinkFile(ctx, e.ID, missing, 1)
		}},
		{"Book", "book", func() error {
			_, err := c.Book(ctx, missing)
			return err
		}},
		{"Books", "library", func() error {
			_, err := c.Books(ctx, missing, store.BookCursor{}, 1)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()

			if !errors.Is(err, store.ErrNotFound) || !strings.Contains(err.Error(), missing) ||
				!strings.Contains(strings.ToLower(err.Error()), tc.kind) {
				t.Fatalf("error = %v, want ErrNotFound naming %s %q", err, tc.kind, missing)
			}
		})
	}
}

// TestStoreBooksPages checks cursor order through ties and an insertion before the cursor.
func TestStoreBooksPages(t *testing.T) {
	db, c := storeTestDB(t, testDir(t))
	ctx := context.Background()
	s := storeTestLibrary(t, c, format.Ebook)
	other, err := c.AddLibrary(ctx, "Other", format.Ebook)
	storeOK(t, err)
	add := func(libraryID, title, sortTitle string) store.Book {
		t.Helper()
		b, err := c.AddBook(ctx, store.Book{
			LibraryID: libraryID, Title: title, SortTitle: sortTitle,
			Identifiers: map[string]string{"fixture": title},
		})

		storeOK(t, err)
		// Books leaves these lists out, so that a page of books stays quick.
		b.People, b.Series, b.Subjects = nil, nil, nil
		return b
	}

	want := make([]store.Book, 120)

	for i := range want {
		title := fmt.Sprintf("Book %03d", len(want)-i)
		sortTitle := fmt.Sprintf("Title %03d", i)

		if i >= 47 && i <= 53 {
			title = "Title 049"
			sortTitle = title

			if i == 48 || i == 52 {
				title = "TITLE 049"
				sortTitle = title
			}
		}

		want[i] = add(s.LibraryID, title, sortTitle)
	}

	_, err = c.AddEdition(ctx, want[0].ID, "EPUB")
	storeOK(t, err)
	hidden := add(s.LibraryID, "Hidden", "AAA Hidden")
	catalogExec(t, db, "UPDATE books SET hidden_at = '2026-12-28T00:00:00.000Z' WHERE id = ?", hidden.ID)
	add(other.ID, "Elsewhere", "AAA Elsewhere")
	// The fixture uses ASCII titles. Lowercasing them gives the same order as SQLite NOCASE.
	slices.SortFunc(want, func(a, b store.Book) int {
		if order := strings.Compare(strings.ToLower(a.SortTitle), strings.ToLower(b.SortTitle)); order != 0 {
			return order
		}

		return strings.Compare(a.ID, b.ID)
	})

	var after store.BookCursor
	offset := 0

	for page, size := range []int{50, 50, 20} {
		got, err := c.Books(ctx, s.LibraryID, after, 50)
		storeOK(t, err)
		storeWant(t, len(got), size)

		for i, b := range got {
			storeWant(t, len(b.Editions), 0)
			expected := want[offset+i]
			b.Editions, expected.Editions = nil, nil
			storeWant(t, len(b.LockedFields), 0)
			b.LockedFields, expected.LockedFields = nil, nil
			storeWant(t, b, expected)
		}

		last := got[len(got)-1]
		after = store.BookCursor{SortTitle: last.SortTitle, ID: last.ID}
		offset += size

		if page == 0 {
			add(s.LibraryID, "Inserted", "AAA Inserted")
		}
	}

	empty, err := c.Books(ctx, s.LibraryID, after, 50)
	storeOK(t, err)
	storeWant(t, empty, []store.Book{})
}

// TestStoreTwoAtOnce checks concurrent scans of different pages and of the same page.
func TestStoreTwoAtOnce(t *testing.T) {
	dir := testDir(t)
	_, first := storeTestDB(t, dir)
	db, _ := snapshotDB(t, dir)
	second := store.NewCatalog(db)
	s := storeTestLibrary(t, first, format.Ebook)
	ctx := context.Background()
	makePage := func(prefix string) []store.FoundFile {
		page := make([]store.FoundFile, 10)

		for i := range page {
			page[i] = store.FoundFile{Path: fmt.Sprintf("%s-%02d.epub", prefix, i), Size: 10, Tag: "v1", Format: "EPUB"}
		}

		return page
	}

	type scan struct {
		result store.SaveResult
		err    error
	}

	start := make(chan struct{})
	results := make(chan scan, 40)

	for worker, c := range []*store.Catalog{first, second} {
		go func() {
			<-start

			for i := range 20 {
				page := makePage(fmt.Sprintf("worker-%d-page-%02d", worker, i))
				result, err := c.SaveFiles(ctx, s.ID, page)
				results <- scan{result, err}
			}
		}()
	}

	close(start)

	for range 40 {
		got := <-results

		if got.err != nil || got.result != (store.SaveResult{New: 10}) {
			t.Errorf("scan = %+v, error = %v, want 10 new files", got.result, got.err)
		}
	}

	storeWant(t, len(storeFiles(t, first, s.ID)), 400)
	shared := makePage("shared")
	sameStart := make(chan struct{})

	for _, c := range []*store.Catalog{first, second} {
		go func() {
			<-sameStart
			result, err := c.SaveFiles(ctx, s.ID, shared)
			results <- scan{result, err}
		}()
	}

	close(sameStart)
	a, b := <-results, <-results
	storeOK(t, a.err)
	storeOK(t, b.err)

	if a.result.New == 0 {
		a, b = b, a
	}

	storeWant(t, a.result, store.SaveResult{New: 10})
	storeWant(t, b.result, store.SaveResult{Same: 10})
	storeWant(t, len(storeFiles(t, second, s.ID)), 410)
}

// TestStoreCancelled checks that a cancelled scan saves nothing and a cancelled read fails.
func TestStoreCancelled(t *testing.T) {
	_, c := storeTestDB(t, testDir(t))
	s := storeTestLibrary(t, c, format.Ebook)
	b, err := c.AddBook(context.Background(), store.Book{LibraryID: s.LibraryID, Title: "Dune"})
	storeOK(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	page := []store.FoundFile{{Path: "dune.epub", Tag: "v1", Format: "EPUB"}}
	result, err := c.SaveFiles(ctx, s.ID, page)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SaveFiles error = %v, want context.Canceled", err)
	}

	storeWant(t, result, store.SaveResult{})
	_, err = c.Book(ctx, b.ID)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Book error = %v, want context.Canceled", err)
	}

	storeWant(t, storeFiles(t, c, s.ID), []store.File{})
}
