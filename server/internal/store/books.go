package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/7DedSins/Almagest/server/internal/format"
)

// Book is one title, for example "Dune", whatever forms it comes in.
type Book struct {
	ID, LibraryID    string
	Title, SortTitle string // "The Hobbit" and "Hobbit, The"
	Subtitle         string
	Description      string
	Language         string
	Publisher        string
	Published        string            // As the book says it: "1965" or "1965-08-01".
	Identifiers      map[string]string // "isbn": "9780441172719"
	AddedAt          time.Time
	LockedFields     []string  // Columns that the owner edited, for example "title".
	HiddenAt         time.Time // Zero when the book is not hidden.
	Editions         []Edition // Filled by Book. Books leaves it empty.
	People           []Person  // Filled by AddBook and Book. Books leaves it nil.
	Series           []Series  // Filled by AddBook and Book. Books leaves it nil.
	Subjects         []string  // Filled by AddBook and Book. Books leaves it nil.
	Cover            Cover     // Zero when the book has no cover.
}

// Edition is one readable form of a book: its EPUB, its PDF, or an audiobook made of many files.
type Edition struct {
	ID, BookID, Format string
	PageCount          int // 0 when not known.
	AddedAt            time.Time
	Files              []EditionFile
}

// EditionFile is a file with its place in the edition. Putting File inside without a name gives EditionFile
// all its fields, so f.Path works.
type EditionFile struct {
	File
	Position int // 12 is part 12. Two files with the same position are copies of one part.
}

// BookCursor is the last book of the page before. The zero value asks for the first page.
type BookCursor struct{ SortTitle, ID string }

const bookColumns = `id, library_id, title, sort_title, COALESCE(subtitle, ''), COALESCE(description, ''),
	COALESCE(language, ''), COALESCE(publisher, ''), COALESCE(published, ''), COALESCE(identifiers, ''),
	added_at, locked_fields, hidden_at, COALESCE(cover_key, ''), COALESCE(cover_palette, ''),
	COALESCE(cover_thumbhash, ''), COALESCE(cover_ratio, 0)`

// scanBook reads the columns above, in the same order.
func scanBook(row scanner) (Book, error) {
	var b Book
	var identifiers, locked string
	err := row.Scan(&b.ID, &b.LibraryID, &b.Title, &b.SortTitle, &b.Subtitle, &b.Description, &b.Language,
		&b.Publisher, &b.Published, &identifiers, (*catalogTime)(&b.AddedAt), &locked, (*catalogTime)(&b.HiddenAt),
		&b.Cover.Key, &b.Cover.Palette, &b.Cover.ThumbHash, &b.Cover.Ratio)

	if err != nil {
		return Book{}, err
	}

	if identifiers != "" {
		if err := json.Unmarshal([]byte(identifiers), &b.Identifiers); err != nil {
			return Book{}, fmt.Errorf("book %q identifiers: %w", b.ID, err)
		}
	}

	// "title publisher" becomes []string{"title", "publisher"}, and "" becomes an empty list.
	b.LockedFields = strings.Fields(locked)
	return b, nil
}

// bookValues gives the eight values that a scan may write, in the order of the SQL below.
func bookValues(b Book) ([]any, error) {
	if b.Title == "" {
		return nil, errors.New("a book needs a title")
	}

	if b.SortTitle == "" {
		b.SortTitle = b.Title
	}

	var identifiers any

	if b.Identifiers != nil {
		data, err := json.Marshal(b.Identifiers)

		if err != nil {
			return nil, err
		}

		identifiers = string(data)
	}

	values := []any{cleanText(b.Title), cleanText(b.SortTitle), identifiers}

	for _, text := range []string{b.Subtitle, b.Description, b.Language, b.Publisher, b.Published} {
		values = append(values, saveText(cleanText(text)))
	}

	return values, nil
}

// cleanText replaces bytes that are not valid UTF-8 by the sign U+FFFD, a question mark in a diamond. A title is only shown to people, so
// unlike a path it need not be turned back. Titles can come from an old file name or a badly made book.
func cleanText(text string) string {
	return strings.ToValidUTF8(text, "\uFFFD")
}

// AddBook saves a new book without editions. The id and the date are made here.
func (c *Catalog) AddBook(ctx context.Context, b Book) (Book, error) {
	values, err := bookValues(b)

	if err != nil {
		return Book{}, err
	}

	var saved Book
	err = c.inTx(ctx, false, func(tx *sql.Tx) error {
		var err error
		saved, err = addBook(ctx, tx, b.LibraryID, values, b)

		if err != nil {
			return err
		}

		if err := tidyBookAndFolder(ctx, tx, saved.ID); err != nil {
			return err
		}

		saved, err = scanBook(tx.QueryRowContext(ctx, "SELECT "+bookColumns+" FROM books WHERE id = ?", saved.ID))

		if err != nil {
			return err
		}

		return readBookLists(ctx, tx, &saved)
	})

	if err != nil {
		return Book{}, err
	}

	return saved, nil
}

// addBook, updateBook, addEdition and linkEditionFile do their work inside a transaction of the caller, so several of them can be saved together.
// values come from bookValues.
func addBook(ctx context.Context, tx *sql.Tx, libraryID string, values []any, lists Book) (Book, error) {
	args := append([]any{rand.Text()}, values...)
	args = append(args, saveTime(time.Now()), libraryID)
	// SELECT finds no row when the library does not exist, and then nothing is added. RETURNING gives the saved row back.
	row := tx.QueryRowContext(ctx, `INSERT INTO books
		(id, library_id, title, sort_title, identifiers, subtitle, description, language, publisher, published, added_at)
		SELECT ?, id, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM libraries WHERE id = ? RETURNING `+bookColumns, args...)
	book, err := scanBook(row)

	if err != nil {
		return Book{}, mustExist(err, "library", libraryID)
	}

	if lists.Cover.Key != "" {
		if err := saveBookCover(ctx, tx, book.ID, lists.Cover); err != nil {
			return Book{}, err
		}

		book.Cover = lists.Cover
	}

	return book, saveBookLists(ctx, tx, book.ID, lists)
}

// UpdateBook brings in what a new scan read from the file. A field that the owner edited keeps the owner's value.
func (c *Catalog) UpdateBook(ctx context.Context, b Book) error {
	values, err := bookValues(b)

	if err != nil {
		return err
	}

	return c.inTx(ctx, false, func(tx *sql.Tx) error {
		if err := updateBook(ctx, tx, b.ID, values, b); err != nil {
			return err
		}

		return tidyBookAndFolder(ctx, tx, b.ID)
	})
}

// updateBook writes the columns and lists in the caller's transaction. A lock keeps the saved value of its field.
func updateBook(ctx context.Context, tx *sql.Tx, bookID string, values []any, lists Book) error {
	if err := saveBookLists(ctx, tx, bookID, lists); err != nil {
		return err
	}

	// The title and sort title come from tidyBook. The remaining values start at slot 2.
	values = values[2:]
	columns := []string{"identifiers", "subtitle", "description", "language", "publisher", "published"}
	changes := make([]string, len(columns))

	for i, column := range columns {
		// For "publisher", instr finds the whole word in " title publisher " and keeps the saved value.
		changes[i] = fmt.Sprintf("%[1]s = CASE WHEN instr(' ' || locked_fields || ' ', ' %[1]s ') > 0 THEN %[1]s ELSE ? END", column)
	}

	result, err := tx.ExecContext(ctx, "UPDATE books SET "+strings.Join(changes, ", ")+" WHERE id = ?", append(values, bookID)...)

	if err := mustAffect(result, err, "book", bookID); err != nil {
		return err
	}

	if err := saveBookCover(ctx, tx, bookID, lists.Cover); err != nil {
		return err
	}

	return nil
}

// AddEdition gives a book another form, for example "PDF" beside its EPUB. LinkFile then adds the files.
func (c *Catalog) AddEdition(ctx context.Context, bookID, formatName string) (Edition, error) {
	if _, known := format.Get(formatName); !known {
		return Edition{}, fmt.Errorf("unknown format %q", formatName)
	}

	var edition Edition
	err := c.inTx(ctx, false, func(tx *sql.Tx) error {
		var err error
		edition, err = addEdition(ctx, tx, bookID, formatName, 0)
		return err
	})

	if err != nil {
		return Edition{}, err
	}

	return edition, nil
}

// addEdition saves one form of a book, such as EPUB, in the caller's transaction.
func addEdition(ctx context.Context, tx *sql.Tx, bookID, formatName string, pages int) (Edition, error) {
	e := Edition{ID: rand.Text(), BookID: bookID, Format: formatName, PageCount: pages,
		AddedAt: time.Now().UTC().Truncate(time.Millisecond), Files: []EditionFile{}}
	// As in AddSource: no book, no row.
	result, err := tx.ExecContext(ctx, `INSERT INTO editions (id, book_id, format, added_at, page_count)
		SELECT ?, id, ?, ?, NULLIF(?, 0) FROM books WHERE id = ?`, e.ID, e.Format, saveTime(e.AddedAt), pages, e.BookID)

	if err := mustAffect(result, err, "book", e.BookID); err != nil {
		return Edition{}, err
	}

	return e, nil
}

// LinkFile says that a file is part number position of an edition. Calling it again with another number moves the file.
// A file that already belongs to another edition is refused: people may have their place in that one.
func (c *Catalog) LinkFile(ctx context.Context, editionID, fileID string, position int) error {
	if position < 1 {
		return errors.New("a file position must be at least 1")
	}

	return c.inTx(ctx, false, func(tx *sql.Tx) error {
		var editionLibrary, fileLibrary, bookID string
		// The database itself does not check that both are in the same library. The edition gets its library from its book.
		err := tx.QueryRowContext(ctx, `SELECT b.library_id, b.id FROM editions e JOIN books b ON b.id = e.book_id
			WHERE e.id = ?`, editionID).Scan(&editionLibrary, &bookID)

		if err != nil {
			return mustExist(err, "edition", editionID)
		}

		// The file gets its library from its source.
		err = tx.QueryRowContext(ctx, `SELECT s.library_id FROM files f JOIN sources s ON s.id = f.source_id
			WHERE f.id = ?`, fileID).Scan(&fileLibrary)

		if err != nil {
			return mustExist(err, "file", fileID)
		}

		if editionLibrary != fileLibrary {
			return fmt.Errorf("edition %q and file %q belong to different libraries", editionID, fileID)
		}

		previous, err := bookFolder(ctx, tx, bookID)

		if err != nil {
			return err
		}

		if err := linkEditionFile(ctx, tx, editionID, fileID, position); err != nil {
			return err
		}

		if err := tidyLinkedFile(ctx, tx, fileID); err != nil {
			return err
		}

		if previous == "" {
			return nil
		}

		chosen, err := bookFolder(ctx, tx, bookID)

		if err != nil || chosen == previous {
			return err
		}

		return tidyFolder(ctx, tx, previous)
	})
}

// linkEditionFile saves one file's place in its edition in the caller's transaction.
func linkEditionFile(ctx context.Context, tx *sql.Tx, editionID, fileID string, position int) error {
	// file_id is the key, so a file that is already linked gives a conflict. Then only the position changes,
	// and only when the edition is the same. Otherwise nothing changes and count is 0.
	result, err := tx.ExecContext(ctx, `INSERT INTO edition_files (edition_id, file_id, position) VALUES (?, ?, ?)
		ON CONFLICT (file_id) DO UPDATE SET position = excluded.position
		WHERE edition_files.edition_id = excluded.edition_id`, editionID, fileID, position)

	if err != nil {
		return err
	}

	count, err := result.RowsAffected()

	if err == nil && count == 0 {
		return fmt.Errorf("file %q already belongs to another edition", fileID)
	}

	return err
}

// Book gives one book with its people, series, subjects, editions and files in order. All its questions see the same state of the database.
func (c *Catalog) Book(ctx context.Context, id string) (b Book, err error) {
	err = c.inTx(ctx, true, func(tx *sql.Tx) error {
		book, err := scanBook(tx.QueryRowContext(ctx, "SELECT "+bookColumns+" FROM books WHERE id = ?", id))

		if err != nil {
			return mustExist(err, "book", id)
		}

		if err := readBookLists(ctx, tx, &book); err != nil {
			return err
		}

		book.Editions, err = readBookEditions(ctx, tx, id)

		if err != nil {
			return err
		}

		b = book
		return nil
	})

	return b, err
}

// readBookEditions gives the editions and their files in reading order, using the caller's transaction.
func readBookEditions(ctx context.Context, tx *sql.Tx, id string) ([]Edition, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, book_id, format, COALESCE(page_count, 0), added_at
		FROM editions WHERE book_id = ? ORDER BY added_at, id`, id)
	editions, err := readRows(rows, err, func(row scanner) (Edition, error) {
		var e Edition
		err := row.Scan(&e.ID, &e.BookID, &e.Format, &e.PageCount, (*catalogTime)(&e.AddedAt))
		return e, err
	})

	if err != nil {
		return nil, err
	}

	for i := range editions {
		e := &editions[i]
		// Of two copies of a part, the one that is there comes first, so a reader can always take the first.
		// The comparison gives 1 for PRESENT and 0 for the others, and DESC puts 1 in front.
		rows, err := tx.QueryContext(ctx, "SELECT "+fileColumns+`, ef.position
			FROM edition_files ef JOIN files f ON f.id = ef.file_id WHERE ef.edition_id = ?
			ORDER BY ef.position, (f.presence = 'PRESENT') DESC, f.source_id, f.id`, e.ID)
		e.Files, err = readRows(rows, err, func(row scanner) (EditionFile, error) {
			var f EditionFile
			file, err := scanFile(row, &f.Position)
			f.File = file
			return f, err
		})

		if err != nil {
			return nil, err
		}
	}

	return editions, nil
}

// Books gives the next books of a library by title, without the hidden ones. It continues after a book, not at a number.
// "Start at number 50" would show a book twice when a new one is added in front of it between two pages.
func (c *Catalog) Books(ctx context.Context, libraryID string, after BookCursor, limit int) ([]Book, error) {
	if limit < 1 {
		return nil, errors.New("a book page limit must be at least 1")
	}

	// The first ? is true for the first page, which skips nothing. (a, b) > (?, ?) compares the title first, and the id only
	// when the titles are equal. COLLATE NOCASE takes "dune" and "Dune" as equal. SQLite does that only for A to Z.
	return readFor(ctx, c, "libraries", "library", libraryID, "SELECT "+bookColumns+` FROM books b
		WHERE library_id = ? AND `+visibleBook+` AND (? OR (sort_title COLLATE NOCASE, id) > (?, ?))
		ORDER BY sort_title COLLATE NOCASE, id LIMIT ?`, scanBook, after == (BookCursor{}), after.SortTitle, after.ID, limit)
}

// TitledFile is a file with the title, the authors and the first series of its book.
type TitledFile struct {
	Title, Path string
	Authors     []string
	Series      Series
	Pages       int
}

// Titles gives the present files of a source that have a book, in title order.
func (c *Catalog) Titles(ctx context.Context, sourceID string) ([]TitledFile, error) {
	// A book can have many authors, but each file needs one line. json_group_array makes one text from them: ["Terry Pratchett","Neil Gaiman"].
	// MIN(rowid) is the series that was saved first. LEFT JOIN keeps the books that have none.
	return readFor(ctx, c, "sources", "source", sourceID, `SELECT b.title, f.path,
		(SELECT json_group_array(name) FROM (
			SELECT p.name FROM book_people bp JOIN people p ON p.id = bp.person_id
			WHERE bp.book_id = b.id AND bp.role = 'author' ORDER BY bp.position)),
		COALESCE(s.name, ''), bs.position, COALESCE(e.page_count, 0)
		FROM files f
		JOIN edition_files ef ON ef.file_id = f.id
		JOIN editions e ON e.id = ef.edition_id JOIN books b ON b.id = e.book_id
		LEFT JOIN book_series bs ON bs.rowid = (SELECT MIN(rowid) FROM book_series WHERE book_id = b.id)
		LEFT JOIN series s ON s.id = bs.series_id
		WHERE f.source_id = ? AND f.presence = 'PRESENT'
		ORDER BY b.sort_title COLLATE NOCASE, f.path`, scanTitledFile)
}

// scanTitledFile reads one line of the answer.
func scanTitledFile(row scanner) (TitledFile, error) {
	var file TitledFile
	var path, authors string
	var number sql.NullFloat64

	if err := row.Scan(&file.Title, &path, &authors, &file.Series.Name, &number, &file.Pages); err != nil {
		return TitledFile{}, err
	}

	// Without authors the text is "[]", and that gives an empty list.
	if err := json.Unmarshal([]byte(authors), &file.Authors); err != nil {
		return TitledFile{}, err
	}

	file.Series.Number = formatSeriesNumber(number)
	name, err := DecodePath(path)
	file.Path = name
	return file, err
}
