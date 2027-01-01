package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"slices"
	"strings"
)

// ErrSeries is about a series that the owner typed. The text is for people.
var ErrSeries = errors.New("A series has a name of 1 to 200 characters, and a number such as 2 or 2.5, or none")

// "2", "2.5" and "12345.125" are fine. "1e5", "-1" and "1,5" are not.
var seriesNumber = regexp.MustCompile(`^[0-9]{1,5}(\.[0-9]{1,3})?$`)

// SetSeries puts a book into this one series, or into none when series is nil. The book remembers that a person did this, so no scan changes it again.
func (c *Catalog) SetSeries(ctx context.Context, bookID string, series *Series) error {
	var places []Series

	if series != nil {
		name, number := strings.TrimSpace(series.Name), strings.TrimSpace(series.Number)

		if !validText(name, 200) || number != "" && !seriesNumber.MatchString(number) {
			return ErrSeries
		}

		places = []Series{{Name: name, Number: number}}
	}

	return c.inTx(ctx, false, func(tx *sql.Tx) error {
		locked, err := lockedFields(ctx, tx, bookID)

		if err != nil {
			return err
		}

		if !slices.Contains(locked, "series") {
			locked = append(locked, "series")
		}

		return saveSeriesEdit(ctx, tx, bookID, locked, places)
	})
}

// SeriesFromFile restores the automatic series from saved metadata and the folder. It leaves the file's read version alone.
func (c *Catalog) SeriesFromFile(ctx context.Context, bookID string) error {
	return c.inTx(ctx, false, func(tx *sql.Tx) error {
		locked, err := lockedFields(ctx, tx, bookID)

		if err != nil {
			return err
		}

		if err := backfillMetadata(ctx, tx, bookID); err != nil {
			return err
		}

		locked = slices.DeleteFunc(locked, func(field string) bool { return field == "series" })

		if _, err := tx.ExecContext(ctx, "UPDATE books SET locked_fields = ? WHERE id = ?", strings.Join(locked, " "), bookID); err != nil {
			return err
		}

		folder, err := bookFolder(ctx, tx, bookID)

		if err != nil {
			return err
		}

		if folder == "" {
			return tidyRootSeries(ctx, tx, bookID)
		}

		return tidyFolder(ctx, tx, folder)
	})
}

// lockedFields gives ["title", "series"] for a book in which the owner has changed these two. A book that people cannot see is ErrNotFound.
func lockedFields(ctx context.Context, tx *sql.Tx, bookID string) ([]string, error) {
	var locked string
	err := tx.QueryRowContext(ctx, "SELECT b.locked_fields FROM books b WHERE b.id = ? AND "+visibleBook, bookID).Scan(&locked)

	return strings.Fields(locked), mustExist(err, "book", bookID)
}

// saveSeriesEdit saves the locked fields, the series and the words for the search.
func saveSeriesEdit(ctx context.Context, tx *sql.Tx, bookID string, locked []string, places []Series) error {
	if _, err := tx.ExecContext(ctx, "UPDATE books SET locked_fields = ? WHERE id = ?", strings.Join(locked, " "), bookID); err != nil {
		return err
	}

	if err := saveBookSeries(ctx, tx, bookID, places); err != nil {
		return err
	}

	return saveSearch(ctx, tx, bookID)
}
