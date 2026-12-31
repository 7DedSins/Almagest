package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// Named is the id and display name of a person.
type Named struct{ ID, Name string }

// Credit is a person and their work on a book, for example "translator".
type Credit struct{ ID, Name, Role string }

// SeriesPlace is a series and the book's number in it, for example "2.5" or "".
type SeriesPlace struct{ ID, Name, Number string }

// Summary is what a reader sees for one book in a list.
type Summary struct {
	ID, LibraryID, Title, Subtitle string
	Authors                        []Named
	Series                         []SeriesPlace
	Cover                          Cover
	Formats                        []string
	AddedAt                        time.Time
	Missing                        bool
}

// BookQuery chooses a page of books. An empty filter includes every id.
type BookQuery struct {
	LibraryID, AuthorID, SeriesID, Order, After string
	Limit                                       int
	Initials                                    []string
}

// Group is an author or series and the number of visible books it has.
type Group struct {
	ID, Name string
	Books    int
}

// GroupQuery chooses a page of authors or series, optionally in one library.
type GroupQuery struct {
	LibraryID, After string
	Limit            int
	Initials         []string
}

// Details adds the full description, credits and editions of one book.
type Details struct {
	Summary
	Description, Language, Publisher, Published string
	Identifiers                                 map[string]string
	People                                      []Credit
	Subjects                                    []string
	Editions                                    []Edition
	SeriesByHand                                bool // The owner has set the series, so a scan leaves it.
}

// ErrCursor means the last item of the previous page has gone away.
var ErrCursor = errors.New("the last item of the previous page no longer exists")

// ErrOrder means the requested order cannot be used with these filters.
var ErrOrder = errors.New("the requested book order is not available")

// visibleBook is the rule for every book that people can see: not hidden, and in a library that was not removed. Its SQL uses b for books.
const visibleBook = `b.hidden_at IS NULL AND EXISTS (
	SELECT 1 FROM libraries WHERE id = b.library_id AND removed_at IS NULL)`

const summaryColumns = `b.id, b.library_id, b.title, COALESCE(b.subtitle, ''),
	COALESCE(b.cover_key, ''), COALESCE(b.cover_palette, ''), COALESCE(b.cover_thumbhash, ''),
	COALESCE(b.cover_ratio, 0), b.added_at,
	NOT EXISTS (SELECT 1 FROM editions e JOIN edition_files ef ON ef.edition_id = e.id
		JOIN files f ON f.id = ef.file_id WHERE e.book_id = b.id AND f.presence <> 'MISSING')`

const (
	titleOrder  = "b.sort_title COLLATE NOCASE, b.id"
	addedOrder  = "b.added_at DESC, b.id DESC"
	seriesOrder = "(bs.position IS NULL), COALESCE(bs.position, 0), " + titleOrder
)

// Browse reads one page in the chosen order. The next id is empty on the last page.
func (c *Catalog) Browse(ctx context.Context, q BookQuery) (books []Summary, next string, err error) {
	if q.Limit < 1 {
		return nil, "", errors.New("a book page limit must be at least 1")
	}

	err = c.inTx(ctx, true, func(tx *sql.Tx) error {
		var err error
		books, err = browseBooks(ctx, tx, q)

		if err != nil {
			return err
		}

		if len(books) > q.Limit {
			books = books[:q.Limit]
			next = books[len(books)-1].ID
		}

		return fillSummaries(ctx, tx, books)
	})

	return books, next, err
}

func browseBooks(ctx context.Context, tx *sql.Tx, q BookQuery) ([]Summary, error) {
	order := q.Order

	if order == "" {
		order = "title"

		if q.SeriesID != "" {
			order = "series"
		}
	}

	var ordering, cursorColumns, comparison string

	switch order {
	case "title":
		ordering, cursorColumns, comparison = titleOrder, titleOrder, ">"
	case "added":
		ordering, cursorColumns, comparison = addedOrder, "b.added_at, b.id", "<"
	case "series":
		if q.SeriesID == "" {
			return nil, ErrOrder
		}

		ordering, cursorColumns, comparison = seriesOrder, seriesOrder, ">"
	default:
		return nil, ErrOrder
	}

	var args []any
	from := " FROM books b"
	where := " WHERE " + visibleBook

	for _, filter := range []struct{ table, name, id string }{
		{"libraries", "library", q.LibraryID},
		{"people", "author", q.AuthorID},
		{"series", "series", q.SeriesID},
	} {
		if filter.id != "" {
			if err := requireID(ctx, tx, filter.table, filter.name, filter.id); err != nil {
				return nil, err
			}
		}
	}

	if order == "series" {
		// Start with the series' books so SQLite can read their numbers in index order.
		from = " FROM book_series bs CROSS JOIN books b ON b.id = bs.book_id"
		where += " AND bs.series_id = ?"
		args = append(args, q.SeriesID)
	} else if q.SeriesID != "" {
		where += " AND EXISTS (SELECT 1 FROM book_series WHERE book_id = b.id AND series_id = ?)"
		args = append(args, q.SeriesID)
	}

	if q.LibraryID != "" {
		where += " AND b.library_id = ?"
		args = append(args, q.LibraryID)
	}

	if q.AuthorID != "" {
		where += " AND EXISTS (SELECT 1 FROM book_people WHERE book_id = b.id AND person_id = ? AND role = 'author')"
		args = append(args, q.AuthorID)
	}

	where, args = filterInitials(where, args, "b.sort_title", q.Initials)

	if q.After != "" {
		cursor, err := bookCursorValues(ctx, tx, q, order)

		if err != nil {
			return nil, err
		}

		// SQLite can seek directly to this title when the leading bound is written on its own.
		if order == "title" {
			where += " AND b.sort_title COLLATE NOCASE >= ?"
			args = append(args, cursor[0])
		}

		where += " AND (" + cursorColumns + ") " + comparison + " (" + placeholders(len(cursor)) + ")"
		args = append(args, cursor...)
	}

	rows, err := tx.QueryContext(ctx, "SELECT "+summaryColumns+from+where+" ORDER BY "+ordering+" LIMIT (? + 1)",
		append(args, q.Limit)...)
	return readRows(rows, err, scanSummary)
}

// bookCursorValues reads the saved sort values even when this book has become hidden or left the series.
func bookCursorValues(ctx context.Context, tx *sql.Tx, q BookQuery, order string) ([]any, error) {
	var value string
	var number float64
	var unknown bool
	var args []any
	from := " FROM books b"
	columns := "b.sort_title"
	dest := []any{&value}

	switch order {
	case "added":
		columns = "b.added_at"
	case "series":
		columns = "(bs.position IS NULL), COALESCE(bs.position, 0), b.sort_title"
		from += " LEFT JOIN book_series bs ON bs.book_id = b.id AND bs.series_id = ?"
		args = append(args, q.SeriesID)
		dest = []any{&unknown, &number, &value}
	}

	err := tx.QueryRowContext(ctx, "SELECT "+columns+from+" WHERE b.id = ?", append(args, q.After)...).Scan(dest...)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCursor
	}

	if order == "series" {
		return []any{unknown, number, value, q.After}, err
	}

	return []any{value, q.After}, err
}

// scanSummary reads one row selected with summaryColumns.
func scanSummary(row scanner) (Summary, error) {
	var b Summary
	err := row.Scan(summaryFields(&b)...)
	return b, err
}

// summaryFields gives Scan the fields in the same order as summaryColumns.
func summaryFields(b *Summary) []any {
	return []any{&b.ID, &b.LibraryID, &b.Title, &b.Subtitle,
		&b.Cover.Key, &b.Cover.Palette, &b.Cover.ThumbHash, &b.Cover.Ratio, (*catalogTime)(&b.AddedAt), &b.Missing}
}

// placeholders gives one SQL question mark for each value in a row comparison.
func placeholders(count int) string {
	return strings.Repeat("?, ", count-1) + "?"
}

// fillSummaries gets each kind of link once for the whole page. json_each turns the ids into a small table.
func fillSummaries(ctx context.Context, tx *sql.Tx, books []Summary) error {
	if len(books) == 0 {
		return nil
	}

	ids := make([]string, 0, len(books))
	byID := make(map[string]*Summary, len(books))

	for i := range books {
		book := &books[i]
		book.Authors, book.Series, book.Formats = []Named{}, []SeriesPlace{}, []string{}
		ids = append(ids, book.ID)
		byID[book.ID] = book
	}

	data, err := json.Marshal(ids)

	if err != nil {
		return err
	}

	rows, err := tx.QueryContext(ctx, `SELECT bp.book_id, p.id, p.name
		FROM book_people bp JOIN people p ON p.id = bp.person_id
		WHERE bp.book_id IN (SELECT value FROM json_each(?)) AND bp.role = 'author'
		ORDER BY bp.book_id, bp.position, bp.rowid`, string(data))
	_, err = readRows(rows, err, func(row scanner) (struct{}, error) {
		var id string
		var name Named

		if err := row.Scan(&id, &name.ID, &name.Name); err != nil {
			return struct{}{}, err
		}

		book := byID[id]
		book.Authors = append(book.Authors, name)
		return struct{}{}, nil
	})

	if err != nil {
		return err
	}

	rows, err = tx.QueryContext(ctx, `SELECT bs.book_id, s.id, s.name, bs.position
		FROM book_series bs JOIN series s ON s.id = bs.series_id
		WHERE bs.book_id IN (SELECT value FROM json_each(?)) ORDER BY bs.book_id, bs.rowid`, string(data))
	_, err = readRows(rows, err, func(row scanner) (struct{}, error) {
		var id string
		var place SeriesPlace
		var number sql.NullFloat64

		if err := row.Scan(&id, &place.ID, &place.Name, &number); err != nil {
			return struct{}{}, err
		}

		place.Number = formatSeriesNumber(number)
		book := byID[id]
		book.Series = append(book.Series, place)
		return struct{}{}, nil
	})

	if err != nil {
		return err
	}

	rows, err = tx.QueryContext(ctx, `SELECT DISTINCT book_id, format FROM editions
		WHERE book_id IN (SELECT value FROM json_each(?)) ORDER BY book_id, format`, string(data))
	_, err = readRows(rows, err, func(row scanner) (struct{}, error) {
		var id, format string

		if err := row.Scan(&id, &format); err != nil {
			return struct{}{}, err
		}

		book := byID[id]
		book.Formats = append(book.Formats, format)
		return struct{}{}, nil
	})

	return err
}

type groupKind struct {
	table, sort, links, kind string
}

var authorGroup = groupKind{"people", "sort_name", "book_people l WHERE l.person_id = g.id AND l.role = 'author'", "PERSON"}
var seriesGroup = groupKind{"series", "name", "book_series l WHERE l.series_id = g.id", "SERIES"}

// groupBooks selects the linked books that a reader can see.
func groupBooks(g groupKind, libraryID string) string {
	where := " WHERE b.id = l.book_id AND " + visibleBook

	if libraryID != "" {
		where += " AND b.library_id = ?"
	}

	return " FROM " + g.links + " AND EXISTS (SELECT 1 FROM books b" + where + ")"
}

// Authors gives the authors of visible books in their saved sorting order.
func (c *Catalog) Authors(ctx context.Context, q GroupQuery) ([]Group, string, error) {
	return c.browseGroups(ctx, q, authorGroup)
}

// SeriesList gives the series of visible books by name.
func (c *Catalog) SeriesList(ctx context.Context, q GroupQuery) ([]Group, string, error) {
	return c.browseGroups(ctx, q, seriesGroup)
}

func (c *Catalog) browseGroups(ctx context.Context, q GroupQuery, g groupKind) (groups []Group, next string, err error) {
	if q.Limit < 1 {
		return nil, "", errors.New("a group page limit must be at least 1")
	}

	err = c.inTx(ctx, true, func(tx *sql.Tx) error {
		var args []any

		if q.LibraryID != "" {
			if err := requireID(ctx, tx, "libraries", "library", q.LibraryID); err != nil {
				return err
			}

			args = append(args, q.LibraryID, q.LibraryID)
		}

		order := "g." + g.sort + " COLLATE NOCASE, g.id"
		linked := groupBooks(g, q.LibraryID)
		where := " WHERE EXISTS (SELECT 1" + linked + ")"
		where, args = filterInitials(where, args, "g."+g.sort, q.Initials)

		if q.After != "" {
			var name string
			err := tx.QueryRowContext(ctx, "SELECT "+g.sort+" FROM "+g.table+" WHERE id = ?", q.After).Scan(&name)

			if errors.Is(err, sql.ErrNoRows) {
				return ErrCursor
			}

			if err != nil {
				return err
			}

			where += " AND g." + g.sort + " COLLATE NOCASE >= ? AND (" + order + ") > (?, ?)"
			args = append(args, name, name, q.After)
		}

		rows, err := tx.QueryContext(ctx, "SELECT g.id, g.name, (SELECT count(*)"+linked+") FROM "+
			g.table+" g"+where+" ORDER BY "+order+" LIMIT (? + 1)", append(args, q.Limit)...)
		groups, err = readRows(rows, err, scanGroup)

		if len(groups) > q.Limit {
			groups = groups[:q.Limit]
			next = groups[len(groups)-1].ID
		}

		return err
	})

	return groups, next, err
}

func scanGroup(row scanner) (Group, error) {
	var group Group
	err := row.Scan(&group.ID, &group.Name, &group.Books)
	return group, err
}

// Details gives a visible book with all its saved credits, subjects, and editions.
func (c *Catalog) Details(ctx context.Context, id string) (details Details, err error) {
	err = c.inTx(ctx, true, func(tx *sql.Tx) error {
		summary, err := scanSummary(tx.QueryRowContext(ctx, "SELECT "+summaryColumns+" FROM books b WHERE b.id = ? AND "+visibleBook, id))

		if err != nil {
			return mustExist(err, "book", id)
		}

		page := []Summary{summary}

		if err := fillSummaries(ctx, tx, page); err != nil {
			return err
		}

		b, err := scanBook(tx.QueryRowContext(ctx, "SELECT "+bookColumns+" FROM books WHERE id = ?", id))

		if err != nil {
			return err
		}

		details = Details{Summary: page[0], Description: b.Description, Language: b.Language,
			Publisher: b.Publisher, Published: b.Published, Identifiers: b.Identifiers,
			SeriesByHand: slices.Contains(b.LockedFields, "series")}
		rows, err := tx.QueryContext(ctx, `SELECT p.id, p.name, bp.role FROM book_people bp
			JOIN people p ON p.id = bp.person_id WHERE bp.book_id = ? ORDER BY bp.position, bp.rowid`, id)
		details.People, err = readRows(rows, err, func(row scanner) (Credit, error) {
			var credit Credit
			err := row.Scan(&credit.ID, &credit.Name, &credit.Role)
			return credit, err
		})

		if err != nil {
			return err
		}

		details.Subjects, err = readBookSubjects(ctx, tx, id)

		if err != nil {
			return err
		}

		details.Editions, err = readBookEditions(ctx, tx, id)
		return err
	})

	return details, err
}

// CountBooks gives the number of visible books in each library, including empty ones.
func (c *Catalog) CountBooks(ctx context.Context) (map[string]int, error) {
	counts := make(map[string]int)
	rows, err := c.db.QueryContext(ctx, `SELECT l.id, (SELECT count(*) FROM books b
		WHERE b.library_id = l.id AND `+visibleBook+`) FROM libraries l WHERE l.removed_at IS NULL`)
	_, err = readRows(rows, err, func(row scanner) (struct{}, error) {
		var id string
		var count int

		if err := row.Scan(&id, &count); err != nil {
			return struct{}{}, err
		}

		counts[id] = count
		return struct{}{}, nil
	})

	return counts, err
}

// AllSources gives the storage of one library or, with an empty id, of every library.
func (c *Catalog) AllSources(ctx context.Context, libraryID string) ([]Source, error) {
	const query = "SELECT " + sourceColumns + " FROM sources"

	if libraryID != "" {
		return readFor(ctx, c, "libraries", "library", libraryID, query+" WHERE library_id = ? ORDER BY id", scanSourceRow)
	}

	rows, err := c.db.QueryContext(ctx, query+" WHERE library_id IN (SELECT id FROM libraries WHERE removed_at IS NULL) ORDER BY library_id, id")
	return readRows(rows, err, scanSourceRow)
}
