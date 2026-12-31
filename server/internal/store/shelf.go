package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// Card is one place in the grid: a series, or a book that stands alone.
type Card struct {
	ID     string  // "s:" or "b:" and the id of the series or the book.
	Series *Named  // nil for a book that stands alone.
	Books  int     // How many visible books the series has. 1 for a book that stands alone.
	Book   Summary // The book itself, or the one whose cover stands for the series.
}

// ShelfQuery chooses the order, library and size of a page of cards.
type ShelfQuery struct {
	LibraryID, Order, After string
	Limit                   int
}

// Shelf reads one page of cards. The next id is empty on the last page.
func (c *Catalog) Shelf(ctx context.Context, q ShelfQuery) (cards []Card, next string, err error) {
	if q.Limit < 1 {
		return nil, "", errors.New("a shelf page limit must be at least 1")
	}

	if q.Order != "" && q.Order != "title" && q.Order != "added" {
		return nil, "", ErrOrder
	}

	err = c.inTx(ctx, true, func(tx *sql.Tx) error {
		if q.LibraryID != "" {
			if err := requireID(ctx, tx, "libraries", "library", q.LibraryID); err != nil {
				return err
			}
		}

		var err error
		cards, err = shelfCards(ctx, tx, q)

		if err != nil {
			return err
		}

		if len(cards) > q.Limit {
			cards = cards[:q.Limit]
			next = cards[len(cards)-1].ID
		}

		return fillShelfBooks(ctx, tx, q.LibraryID, cards)
	})

	return cards, next, err
}

// shelfSeriesTitle puts "The Dune Tales" under D, as sort_title does for a book.
const shelfSeriesTitle = `CASE
	WHEN lower(substr(s.name, 1, 4)) = 'the ' THEN substr(s.name, 5) || ', ' || substr(s.name, 1, 3)
	WHEN lower(substr(s.name, 1, 3)) = 'an ' THEN substr(s.name, 4) || ', ' || substr(s.name, 1, 2)
	WHEN lower(substr(s.name, 1, 2)) = 'a ' THEN substr(s.name, 3) || ', ' || substr(s.name, 1, 1)
	ELSE s.name END`

// shelfVisible chooses the books that count. Both question marks are the id of the library, or "" for all of them.
const shelfVisible = visibleBook + " AND (? = '' OR b.library_id = ?)"

// shelfCards gives the cards of one page, with only the ids of their books. fillShelfBooks brings the rest.
// It reads one extra card to find out if there is another page.
func shelfCards(ctx context.Context, tx *sql.Tx, q ShelfQuery) ([]Card, error) {
	bookKey, seriesKey := "sort_title", shelfSeriesTitle
	ordering, bound := "sort_key COLLATE NOCASE, card_id", "(sort_key COLLATE NOCASE, card_id) > (?, ?)"

	if q.Order == "added" {
		bookKey, seriesKey = "added_at", "g.newest"
		ordering, bound = "sort_key DESC, card_id DESC", "(sort_key, card_id) < (?, ?)"
	}

	args := []any{q.LibraryID, q.LibraryID}
	where := ""

	if q.After != "" {
		key, err := shelfCursor(ctx, tx, q)

		if err != nil {
			return nil, err
		}

		where = " WHERE " + bound
		args = append(args, key, q.After)
	}

	// visible has every book that counts, long_series the series with two of them or more, and cards both kinds in one list.
	// Books in any series with at least two visible books already have a place.
	rows, err := tx.QueryContext(ctx, `WITH visible AS MATERIALIZED (
		SELECT b.id, b.`+bookKey+` AS book_key, b.added_at FROM books b WHERE `+shelfVisible+`
	), long_series AS MATERIALIZED (
		SELECT bs.series_id, COUNT(*) AS books, MAX(v.added_at) AS newest
		FROM visible v CROSS JOIN book_series bs ON bs.book_id = v.id
		GROUP BY bs.series_id HAVING COUNT(*) >= 2
	), cards AS (
		SELECT 's:' || s.id AS card_id, s.id AS series_id, s.name, g.books, '' AS book_id, `+seriesKey+` AS sort_key
		FROM long_series g JOIN series s ON s.id = g.series_id
		UNION ALL
		SELECT 'b:' || v.id, '', '', 1, v.id, v.book_key FROM visible v
		WHERE v.id NOT IN (
			SELECT bs.book_id FROM long_series g CROSS JOIN book_series bs ON bs.series_id = g.series_id
		)
	)
	SELECT card_id, series_id, name, books, book_id FROM cards`+where+`
	ORDER BY `+ordering+` LIMIT (? + 1)`, append(args, q.Limit)...)

	return readRows(rows, err, func(row scanner) (Card, error) {
		var card Card
		var series Named
		err := row.Scan(&card.ID, &series.ID, &series.Name, &card.Books, &card.Book.ID)

		if series.ID != "" {
			card.Series = &series
		}

		return card, err
	})
}

// shelfCursor gives what the last card is sorted by, for example "Dune Tales, The" for "s:abc".
// It finds the place of a card even when it no longer appears on the shelf.
func shelfCursor(ctx context.Context, tx *sql.Tx, q ShelfQuery) (string, error) {
	// "s:abc" gives "s" and "abc".
	kind, id, _ := strings.Cut(q.After, ":")

	if id == "" {
		return "", ErrCursor
	}

	var key sql.NullString
	var err error

	switch kind {
	case "b":
		column := "sort_title"

		if q.Order == "added" {
			column = "added_at"
		}

		// A book keeps its sort value even after it is hidden or joins a series.
		err = tx.QueryRowContext(ctx, "SELECT "+column+" FROM books WHERE id = ?", id).Scan(&key)
	case "s":
		if q.Order == "added" {
			// A series has an added date only when it still has a visible book in this view.
			err = tx.QueryRowContext(ctx, `SELECT MAX(b.added_at) FROM series s
				JOIN book_series bs ON bs.series_id = s.id JOIN books b ON b.id = bs.book_id
				WHERE s.id = ? AND `+shelfVisible, id, q.LibraryID, q.LibraryID).Scan(&key)
		} else {
			// A series name still gives a place when all its books are hidden.
			err = tx.QueryRowContext(ctx, "SELECT "+shelfSeriesTitle+" FROM series s WHERE s.id = ?", id).Scan(&key)
		}
	default:
		return "", ErrCursor
	}

	if errors.Is(err, sql.ErrNoRows) || (err == nil && !key.Valid) {
		return "", ErrCursor
	}

	return key.String, err
}

// fillShelfBooks loads the books for the whole page, including authors, series and formats.
func fillShelfBooks(ctx context.Context, tx *sql.Tx, libraryID string, cards []Card) error {
	if len(cards) == 0 {
		return nil
	}

	seriesIDs := []string{}
	bySeries := make(map[string]*Card)

	for i := range cards {
		card := &cards[i]

		if card.Series != nil {
			id := card.Series.ID
			seriesIDs = append(seriesIDs, id)
			bySeries[id] = card
		}
	}

	if len(seriesIDs) > 0 {
		data, err := json.Marshal(seriesIDs)

		if err != nil {
			return err
		}

		// Rank only series on this page. Books with a cover come first, then the normal series order.
		rows, err := tx.QueryContext(ctx, `SELECT series_id, book_id FROM (
			SELECT bs.series_id, b.id AS book_id, ROW_NUMBER() OVER (
				PARTITION BY bs.series_id ORDER BY (COALESCE(b.cover_key, '') = ''), `+seriesOrder+`
			) AS place
			FROM json_each(?) ids CROSS JOIN book_series bs ON bs.series_id = ids.value
			JOIN books b ON b.id = bs.book_id WHERE `+shelfVisible+`
		) WHERE place = 1`, string(data), libraryID, libraryID)
		_, err = readRows(rows, err, func(row scanner) (struct{}, error) {
			var seriesID, bookID string

			if err := row.Scan(&seriesID, &bookID); err != nil {
				return struct{}{}, err
			}

			bySeries[seriesID].Book.ID = bookID
			return struct{}{}, nil
		})

		if err != nil {
			return err
		}
	}

	bookIDs := make([]string, 0, len(cards))

	for _, card := range cards {
		bookIDs = append(bookIDs, card.Book.ID)
	}

	data, err := json.Marshal(bookIDs)

	if err != nil {
		return err
	}

	// IN reads each book once even if it stands for two series on the page.
	rows, err := tx.QueryContext(ctx, "SELECT "+summaryColumns+` FROM books b
		WHERE b.id IN (SELECT value FROM json_each(?))`, string(data))
	books, err := readRows(rows, err, scanSummary)

	if err != nil {
		return err
	}

	if err := fillSummaries(ctx, tx, books); err != nil {
		return err
	}

	byBook := make(map[string]Summary, len(books))

	for _, book := range books {
		byBook[book.ID] = book
	}

	for i := range cards {
		cards[i].Book = byBook[cards[i].Book.ID]
	}

	return nil
}
