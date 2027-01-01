package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// Card is one folder, series or book in the grid.
type Card struct {
	ID     string
	Folder *ShelfFolder
	Series *Named  // nil outside the series view.
	Books  int     // The visible books this card represents.
	Book   Summary // The book itself, or the cover book for the series or folder.
}

type ShelfFolder struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Folders int     `json:"folders"`
	Series  *string `json:"series"`
}

type ShelfPlace struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Parent *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"parent"`
	LibraryID string `json:"libraryId"`
}

// ShelfQuery chooses the order, library and size of a page of cards.
type ShelfQuery struct {
	LibraryID, Order, After, View, FolderID string
	Limit                                   int
}

// Shelf reads one page of cards. The next id is empty on the last page.
func (c *Catalog) Shelf(ctx context.Context, q ShelfQuery) (cards []Card, next string, err error) {
	cards, next, _, err = c.ShelfWithPlace(ctx, q)
	return cards, next, err
}

// ShelfWithPlace reads the cards and their parent link in the same database snapshot.
func (c *Catalog) ShelfWithPlace(ctx context.Context, q ShelfQuery) (cards []Card, next string, place *ShelfPlace, err error) {
	if q.Limit < 1 {
		return nil, "", nil, errors.New("a shelf page limit must be at least 1")
	}

	if q.Order != "" && q.Order != "title" && q.Order != "added" {
		return nil, "", nil, ErrOrder
	}

	err = c.inTx(ctx, true, func(tx *sql.Tx) error {
		if q.LibraryID != "" {
			if err := requireID(ctx, tx, "libraries", "library", q.LibraryID); err != nil {
				return err
			}
		}

		var err error

		if q.View == "folders" {
			if q.FolderID != "" {
				place, err = readShelfPlace(ctx, tx, q)

				if err != nil {
					return err
				}
			}

			cards, err = folderCards(ctx, tx, q)
		} else {
			cards, err = shelfCards(ctx, tx, q)
		}

		if err != nil {
			return err
		}

		if len(cards) > q.Limit {
			cards = cards[:q.Limit]
			next = cards[len(cards)-1].ID
		}

		return fillShelfBooks(ctx, tx, q.LibraryID, cards)
	})

	return cards, next, place, err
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
	seriesKey := shelfSeriesTitle
	ordering, bound := "sort_key COLLATE NOCASE, card_id", "(sort_key COLLATE NOCASE, card_id) > (?, ?)"

	if q.Order == "added" {
		seriesKey = "g.newest"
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

	// long_series has one row for each series with at least two visible books.
	rows, err := tx.QueryContext(ctx, `WITH visible AS MATERIALIZED (
		SELECT b.id, b.added_at FROM books b WHERE `+shelfVisible+`
	), long_series AS MATERIALIZED (
		SELECT bs.series_id, COUNT(*) AS books, MAX(v.added_at) AS newest
		FROM visible v CROSS JOIN book_series bs ON bs.book_id = v.id
		GROUP BY bs.series_id HAVING COUNT(*) >= 2
	), cards AS (
		SELECT 's:' || s.id AS card_id, s.id AS series_id, s.name, g.books, '' AS book_id, `+seriesKey+` AS sort_key
		FROM long_series g JOIN series s ON s.id = g.series_id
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

func readShelfPlace(ctx context.Context, tx *sql.Tx, q ShelfQuery) (*ShelfPlace, error) {
	var place ShelfPlace
	var parentID, parentName sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT d.id, d.name, p.id, p.name, s.library_id
		FROM library_folders d JOIN sources s ON s.id = d.source_id JOIN libraries l ON l.id = s.library_id
		LEFT JOIN library_folders p ON p.id = d.parent_id
		WHERE d.id = ? AND l.removed_at IS NULL AND (? = '' OR s.library_id = ?)`,
		q.FolderID, q.LibraryID, q.LibraryID).Scan(&place.ID, &place.Name, &parentID, &parentName, &place.LibraryID)

	if err != nil {
		return nil, mustExist(err, "folder", q.FolderID)
	}

	if parentID.Valid {
		place.Parent = &struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}{parentID.String, parentName.String}
	}

	return &place, nil
}

func folderCards(ctx context.Context, tx *sql.Tx, q ShelfQuery) ([]Card, error) {
	ordering := "kind, no_number, number, sort_name COLLATE NOCASE, card_id"

	if q.Order == "added" {
		ordering = "newest DESC, card_id DESC"
	}

	// Each subtree row carries the card's folder id and the first child on the way to a book.
	// When opening one folder, "inside" limits the book lookup to files in that part of the library.
	// Kind 0 is a shelf, 1 is a folder without subfolders, and 2 is a book. Title order compares kind first.
	// Ranking picks a cover from direct books first, then follows the sorted folders below them.
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE
		children AS MATERIALIZED (
			SELECT d.id, d.name, d.sort_name, d.series_id FROM library_folders d
			JOIN sources s ON s.id = d.source_id JOIN libraries l ON l.id = s.library_id
			WHERE d.parent_id IS NULLIF(?1, '') AND l.removed_at IS NULL AND (?2 = '' OR l.id = ?2)
		), subtree(card, folder, branch, route) AS (
			SELECT id, id, NULL, '' FROM children
			UNION ALL
			SELECT t.card, d.id, COALESCE(t.branch, d.id), t.route || lower(d.sort_name) || char(1) || d.id || char(1)
			FROM subtree t JOIN library_folders d ON d.parent_id = t.folder
		), inside AS (
			SELECT folder FROM subtree WHERE ?1 <> ''
			UNION ALL
			SELECT ?1 WHERE ?1 <> ''
		), visible AS MATERIALIZED (
			SELECT b.id, b.added_at, b.sort_title, b.cover_key, f.folder_id
			FROM books b LEFT JOIN files f ON f.id = `+bookFileID+`
			WHERE `+visibleBook+` AND (?2 = '' OR b.library_id = ?2)
			AND (?1 = '' OR b.id IN (
			SELECT e.book_id FROM inside i JOIN files local ON local.folder_id = i.folder
			JOIN edition_files ef ON ef.file_id = local.id JOIN editions e ON e.id = ef.edition_id
			))
		), ranked_books AS (
			SELECT t.card, v.id, ROW_NUMBER() OVER (
			PARTITION BY t.card ORDER BY (COALESCE(v.cover_key, '') = ''), t.route,
			bs.position IS NULL, bs.position, v.sort_title COLLATE NOCASE, v.id
			) AS rank
			FROM subtree t JOIN visible v ON v.folder_id = t.folder
			JOIN library_folders d ON d.id = t.folder
			LEFT JOIN book_series bs ON bs.book_id = v.id AND bs.series_id = d.series_id
		), totals AS (
			SELECT t.card, COUNT(*) AS books, COUNT(DISTINCT t.branch) AS folders, MAX(v.added_at) AS newest
			FROM subtree t JOIN visible v ON v.folder_id = t.folder GROUP BY t.card
		), cards AS (
			SELECT CASE WHEN a.books = 1 THEN 'b:' || v.id ELSE 'f:' || d.id END AS card_id,
			CASE WHEN a.books = 1 THEN '' ELSE d.id END AS folder_id, d.name, a.folders, d.series_id,
			a.books, v.id AS book_id, a.newest,
			CASE WHEN a.books = 1 THEN 2 WHEN a.folders > 0 THEN 0 ELSE 1 END AS kind,
			CASE WHEN a.books = 1 THEN bs.position IS NULL ELSE 0 END AS no_number,
			CASE WHEN a.books = 1 THEN bs.position ELSE 0 END AS number,
			CASE WHEN a.books = 1 THEN v.sort_title ELSE d.sort_name END AS sort_name
			FROM children d JOIN totals a ON a.card = d.id JOIN ranked_books r ON r.card = d.id AND r.rank = 1
			JOIN visible v ON v.id = r.id
			LEFT JOIN library_folders parent ON parent.id = NULLIF(?1, '')
			LEFT JOIN book_series bs ON bs.book_id = v.id AND bs.series_id = parent.series_id
			UNION ALL
			SELECT 'b:' || v.id, '', '', 0, NULL, 1, v.id, v.added_at, 2, bs.position IS NULL, bs.position, v.sort_title
			FROM visible v LEFT JOIN library_folders d ON d.id = v.folder_id
			LEFT JOIN book_series bs ON bs.book_id = v.id AND bs.series_id = d.series_id
			WHERE v.folder_id IS NULLIF(?1, '')
		), ordered AS MATERIALIZED (
			SELECT *, ROW_NUMBER() OVER (ORDER BY `+ordering+`) AS place FROM cards
		), cursor AS (
			SELECT CASE WHEN ?3 = '' THEN 0 ELSE (SELECT place FROM ordered WHERE card_id = ?3) END AS place
		)
		SELECT card_id, folder_id, name, folders, series_id, books, book_id, 0 AS bad_cursor, ordered.place
		FROM ordered, cursor WHERE ordered.place > cursor.place
		UNION ALL
		SELECT '', '', '', 0, NULL, 0, '', 1, 0 FROM cursor WHERE place IS NULL
		ORDER BY 9 LIMIT (?4 + 1)`, q.FolderID, q.LibraryID, q.After, q.Limit)

	return readRows(rows, err, func(row scanner) (Card, error) {
		var card Card
		var folder ShelfFolder
		var badCursor bool
		var place int
		err := row.Scan(&card.ID, &folder.ID, &folder.Name, &folder.Folders, &folder.Series, &card.Books, &card.Book.ID, &badCursor, &place)

		if err == nil && badCursor {
			return Card{}, ErrCursor
		}

		if folder.ID != "" {
			card.Folder = &folder
		}

		return card, err
	})
}
