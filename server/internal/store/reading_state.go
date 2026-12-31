package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrNewerPlace says that the saved version differs from the version the reader sent.
var ErrNewerPlace = errors.New("the saved place has a different version")

// Place is where one person is in one edition.
type Place struct {
	Locator          string  // A Readium Locator as JSON, for example {"href":"a.xhtml","type":"application/xhtml+xml"}. "" without a place.
	TotalProgression float64 // 0.25 after a quarter of the book.
	Version          int     // Goes up by 1 with each save. 0 without a place.
	Device           string  // The name of the sign-in that saved it.
	UpdatedAt        time.Time
}

// BookState is what one person says about a whole book.
type BookState struct {
	Status                string
	Favorite              bool
	StartedAt, FinishedAt time.Time
}

// Continue is one book that a person is reading.
type Continue struct {
	Book             Summary
	EditionID        string
	TotalProgression float64
}

// readingQuery lets a read use either the database or the transaction of a save.
type readingQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Place reads the caller's place in a visible edition. Version 0 means there is no place yet.
func (c *Catalog) Place(ctx context.Context, userID, editionID string) (Place, error) {
	place, _, err := readPlace(ctx, c.db, userID, editionID)
	return place, err
}

// readPlace also reads the book id so a save can update that book in the same transaction.
func readPlace(ctx context.Context, db readingQuery, userID, editionID string) (Place, string, error) {
	var place Place
	var bookID string
	err := db.QueryRowContext(ctx, `SELECT b.id, COALESCE(p.locator, ''), COALESCE(p.total_progression, 0),
		COALESCE(p.version, 0), COALESCE(p.device_label, ''), p.updated_at
		FROM editions e JOIN books b ON b.id = e.book_id
		LEFT JOIN progress p ON p.edition_id = e.id AND p.user_id = ? AND p.form = 'ORIGINAL'
		WHERE e.id = ? AND `+visibleBook, userID, editionID).Scan(
		&bookID, &place.Locator, &place.TotalProgression, &place.Version, &place.Device, (*catalogTime)(&place.UpdatedAt))
	return place, bookID, mustExist(err, "edition", editionID)
}

// SavePlace saves version 5 only when the caller sent version 4 and the database still has version 4.
func (c *Catalog) SavePlace(ctx context.Context, userID, editionID string, baseVersion int, place Place) (Place, error) {
	var current Place
	// The write transaction keeps another save from passing the same version check.
	err := c.inTx(ctx, false, func(tx *sql.Tx) error {
		saved, bookID, err := readPlace(ctx, tx, userID, editionID)

		if err != nil {
			return err
		}

		if saved.Version != baseVersion {
			current = saved
			return ErrNewerPlace
		}

		place.Version = saved.Version + 1
		place.UpdatedAt = time.Now().UTC().Truncate(time.Millisecond)
		now := saveTime(place.UpdatedAt)
		// Take the first file with a known hash, in part order. No such file gives NULL.
		_, err = tx.ExecContext(ctx, `INSERT INTO progress
			(user_id, edition_id, form, locator, total_progression, version, content_stamp, device_label, updated_at)
			VALUES (?, ?, 'ORIGINAL', ?, ?, ?, (SELECT f.sha256 FROM edition_files ef JOIN files f ON f.id = ef.file_id
				WHERE ef.edition_id = ? AND f.sha256 <> '' ORDER BY ef.position, ef.file_id LIMIT 1), ?, ?)
			ON CONFLICT (user_id, edition_id, form) DO UPDATE SET
				locator = excluded.locator, total_progression = excluded.total_progression, version = excluded.version,
				content_stamp = excluded.content_stamp, device_label = excluded.device_label, updated_at = excluded.updated_at`,
			userID, editionID, place.Locator, place.TotalProgression, place.Version, editionID, place.Device, now)

		if err != nil {
			return err
		}

		// A first save starts an unread book. Every save updates the time used by the home screen.
		_, err = tx.ExecContext(ctx, `INSERT INTO book_state (user_id, book_id, status, started_at, updated_at)
			VALUES (?, ?, 'READING', ?, ?)
			ON CONFLICT (user_id, book_id) DO UPDATE SET
				status = CASE WHEN book_state.status = 'UNREAD' THEN 'READING' ELSE book_state.status END,
				started_at = CASE WHEN book_state.status = 'UNREAD' THEN COALESCE(book_state.started_at, excluded.started_at)
					ELSE book_state.started_at END,
				updated_at = excluded.updated_at`, userID, bookID, now, now)
		return err
	})

	if err != nil {
		return current, err
	}

	return place, nil
}

// BookState reads the caller's state for a visible book. A book with no state is UNREAD.
func (c *Catalog) BookState(ctx context.Context, userID, bookID string) (BookState, error) {
	state, _, err := readBookState(ctx, c.db, userID, bookID)
	return state, err
}

// readBookState also reads the favourite time so setting favorite to true again can keep it.
func readBookState(ctx context.Context, db readingQuery, userID, bookID string) (BookState, time.Time, error) {
	var state BookState
	var favoritedAt time.Time
	err := db.QueryRowContext(ctx, `SELECT COALESCE(s.status, 'UNREAD'), s.started_at, s.finished_at, s.favorited_at
		FROM books b LEFT JOIN book_state s ON s.book_id = b.id AND s.user_id = ?
		WHERE b.id = ? AND `+visibleBook, userID, bookID).Scan(
		&state.Status, (*catalogTime)(&state.StartedAt), (*catalogTime)(&state.FinishedAt), (*catalogTime)(&favoritedAt))
	state.Favorite = !favoritedAt.IsZero()
	return state, favoritedAt, mustExist(err, "book", bookID)
}

// SetBookState changes the status, the favourite flag, or both. A nil pointer leaves that field as it is.
func (c *Catalog) SetBookState(ctx context.Context, userID, bookID string, status *string, favorite *bool) (BookState, error) {
	var state BookState
	// Read and write together so changing a favourite cannot undo another request's status change.
	err := c.inTx(ctx, false, func(tx *sql.Tx) error {
		saved, favoritedAt, err := readBookState(ctx, tx, userID, bookID)

		if err != nil {
			return err
		}

		now := time.Now().UTC().Truncate(time.Millisecond)

		if status != nil {
			setReadingStatus(&saved, *status, now)
		}

		if favorite != nil {
			saved.Favorite = *favorite

			if !saved.Favorite {
				favoritedAt = time.Time{}
			} else if favoritedAt.IsZero() {
				favoritedAt = now
			}
		}

		_, err = tx.ExecContext(ctx, `INSERT INTO book_state
			(user_id, book_id, status, started_at, finished_at, favorited_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (user_id, book_id) DO UPDATE SET status = excluded.status, started_at = excluded.started_at,
				finished_at = excluded.finished_at, favorited_at = excluded.favorited_at, updated_at = excluded.updated_at`,
			userID, bookID, saved.Status, saveTime(saved.StartedAt), saveTime(saved.FinishedAt), saveTime(favoritedAt), saveTime(now))
		state = saved
		return err
	})

	if err != nil {
		return BookState{}, err
	}

	return state, nil
}

// setReadingStatus keeps the first start and records the time the book becomes FINISHED.
func setReadingStatus(state *BookState, status string, now time.Time) {
	if status == "READING" && state.StartedAt.IsZero() {
		state.StartedAt = now
	}

	if status != "FINISHED" {
		state.FinishedAt = time.Time{}
	} else if state.Status != "FINISHED" {
		state.FinishedAt = now
	}

	state.Status = status
}

// Reading lists visible books the caller is reading, with the most recently updated book first.
func (c *Catalog) Reading(ctx context.Context, userID string, limit int) ([]Continue, error) {
	var items []Continue
	// Read the books, their last saved editions and their links from the same view of the database.
	err := c.inTx(ctx, true, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT "+summaryColumns+`, COALESCE(p.edition_id, ''), COALESCE(p.total_progression, 0)
			FROM book_state s JOIN books b ON b.id = s.book_id
			LEFT JOIN progress p ON p.rowid = (
				SELECT last.rowid FROM progress last JOIN editions e ON e.id = last.edition_id
				WHERE last.user_id = s.user_id AND e.book_id = b.id
				ORDER BY last.updated_at DESC, last.edition_id, last.form LIMIT 1)
			WHERE s.user_id = ? AND s.status = 'READING' AND `+visibleBook+`
			ORDER BY s.updated_at DESC, b.id LIMIT ?`, userID, limit)
		found, err := readRows(rows, err, scanContinue)

		if err != nil {
			return err
		}

		books := make([]Summary, len(found))

		for i := range found {
			books[i] = found[i].Book
		}

		if err := fillSummaries(ctx, tx, books); err != nil {
			return err
		}

		for i := range found {
			found[i].Book = books[i]
		}

		items = found
		return nil
	})
	return items, err
}

// scanContinue reads the book summary and the last edition's id and progression.
func scanContinue(row scanner) (Continue, error) {
	var item Continue
	err := row.Scan(append(summaryFields(&item.Book), &item.EditionID, &item.TotalProgression)...)
	return item, err
}
