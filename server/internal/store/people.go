package store

// This file saves who made a book, and which series and subjects it belongs to. Every name has one row of its own, and small link tables say which book it
// belongs to. So "all books by Jane Austen" is one question later, and her name is saved once for all of them.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"math"
	"strconv"
	"strings"
)

// Person is a name such as "J. R. R. Tolkien" and the work that person did on a book.
type Person struct {
	Name     string // "J. R. R. Tolkien"
	SortName string // "Tolkien, J. R. R.". When saving, "" means that the book does not say it.
	Role     string // "author", "translator", ...
}

// Series is a named collection such as "Dune".
type Series struct {
	Name   string
	Number string // "2" or "1.5", or "" when not known.
}

// sortName gives "Herbert, Frank" for "Frank Herbert". A single word or a name with a comma stays as it is.
func sortName(name string) string {
	words := strings.Fields(name)

	if len(words) < 2 || strings.Contains(name, ",") {
		return name
	}

	last := words[len(words)-1]
	first := strings.TrimSpace(name[:strings.LastIndex(name, last)])
	return last + ", " + first
}

// saveBookLists replaces the links for each unlocked list. The shared names stay even when no book uses them.
func saveBookLists(ctx context.Context, tx *sql.Tx, bookID string, book Book) error {
	var locked string
	err := tx.QueryRowContext(ctx, "SELECT locked_fields FROM books WHERE id = ?", bookID).Scan(&locked)

	if err != nil {
		return err
	}

	// " people " matches only a whole word, just as it does for a book column.
	locked = " " + locked + " "

	if !strings.Contains(locked, " people ") {
		if err := saveBookPeople(ctx, tx, bookID, book.People); err != nil {
			return err
		}
	}

	if !strings.Contains(locked, " series ") {
		if err := saveBookSeries(ctx, tx, bookID, book.Series); err != nil {
			return err
		}
	}

	if !strings.Contains(locked, " subjects ") {
		if err := saveBookSubjects(ctx, tx, bookID, book.Subjects); err != nil {
			return err
		}
	}

	return saveSearch(ctx, tx, bookID)
}

// saveBookPeople replaces the persons of a book. The first one gets position 0, the next one 1, because the order on the cover matters.
// One name is one person. "J.R.R. Tolkien" and "J. R. R. Tolkien" stay two: a program that guesses would sometimes join two real people.
func saveBookPeople(ctx context.Context, tx *sql.Tx, bookID string, people []Person) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM book_people WHERE book_id = ?", bookID); err != nil {
		return err
	}

	seen := make(map[[2]string]bool)

	for _, person := range people {
		name, role := cleanText(person.Name), cleanText(person.Role)

		if name == "" {
			continue
		}

		if role == "" {
			role = "author"
		}

		key := [2]string{name, role}

		if seen[key] {
			continue
		}

		calculated := sortName(name)
		sorting := cleanText(person.SortName)

		if sorting == "" {
			sorting = calculated
		}

		// When the name is there already, ON CONFLICT turns the INSERT into an UPDATE. excluded is the row that could not be inserted.
		// The name for sorting changes only when the saved one was calculated. Otherwise two books could change it back and forth.
		_, err := tx.ExecContext(ctx, `INSERT INTO people (id, name, sort_name) VALUES (?, ?, ?)
			ON CONFLICT (name) DO UPDATE SET sort_name = excluded.sort_name
			WHERE people.sort_name = ?`, rand.Text(), name, sorting, calculated)

		if err != nil {
			return err
		}

		// The name may already have an id, so SELECT looks it up after the insert.
		_, err = tx.ExecContext(ctx, `INSERT INTO book_people (book_id, person_id, role, position)
			SELECT ?, id, ?, ? FROM people WHERE name = ?`, bookID, role, len(seen), name)

		if err != nil {
			return err
		}

		seen[key] = true
	}

	return nil
}

// saveBookSeries keeps the first link for each name. Its number is stored as a REAL, or as NULL when unknown.
func saveBookSeries(ctx context.Context, tx *sql.Tx, bookID string, series []Series) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM book_series WHERE book_id = ?", bookID); err != nil {
		return err
	}

	for _, entry := range series {
		name := cleanText(entry.Name)

		if name == "" {
			continue
		}

		_, err := tx.ExecContext(ctx, `INSERT INTO series (id, name) VALUES (?, ?)
			ON CONFLICT (name) DO NOTHING`, rand.Text(), name)

		if err != nil {
			return err
		}

		number, err := strconv.ParseFloat(cleanText(entry.Number), 64)
		var position any

		// "NaN" and "Inf" parse without an error, but neither is a book number. A nil value is stored as NULL.
		if err == nil && !math.IsNaN(number) && !math.IsInf(number, 0) {
			position = number
		}

		_, err = tx.ExecContext(ctx, `INSERT INTO book_series (book_id, series_id, position)
			SELECT ?, id, ? FROM series WHERE name = ?
			ON CONFLICT (book_id, series_id) DO NOTHING`, bookID, position, name)

		if err != nil {
			return err
		}
	}

	return nil
}

// saveBookSubjects keeps the first spelling of each subject. SQLite treats "History" and "history" as the same name.
func saveBookSubjects(ctx context.Context, tx *sql.Tx, bookID string, subjects []string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM book_subjects WHERE book_id = ?", bookID); err != nil {
		return err
	}

	for _, subject := range subjects {
		name := cleanText(subject)

		if name == "" {
			continue
		}

		_, err := tx.ExecContext(ctx, `INSERT INTO subjects (id, name) VALUES (?, ?)
			ON CONFLICT (name) DO NOTHING`, rand.Text(), name)

		if err != nil {
			return err
		}

		// WHERE uses the same comparison as the unique name column, so it finds the id for either spelling.
		_, err = tx.ExecContext(ctx, `INSERT INTO book_subjects (book_id, subject_id)
			SELECT ?, id FROM subjects WHERE name = ?
			ON CONFLICT (book_id, subject_id) DO NOTHING`, bookID, name)

		if err != nil {
			return err
		}
	}

	return nil
}

// readBookLists fills all three lists in the caller's transaction. readRows gives an empty slice when there are no links.
func readBookLists(ctx context.Context, tx *sql.Tx, book *Book) error {
	rows, err := tx.QueryContext(ctx, `SELECT p.name, p.sort_name, bp.role
		FROM book_people bp JOIN people p ON p.id = bp.person_id
		WHERE bp.book_id = ? ORDER BY bp.position, bp.rowid`, book.ID)
	book.People, err = readRows(rows, err, func(row scanner) (Person, error) {
		var person Person
		err := row.Scan(&person.Name, &person.SortName, &person.Role)
		return person, err
	})

	if err != nil {
		return err
	}

	// The link rowid follows insertion order. The series position is a book number, so it is not used to sort.
	rows, err = tx.QueryContext(ctx, `SELECT s.name, bs.position
		FROM book_series bs JOIN series s ON s.id = bs.series_id
		WHERE bs.book_id = ? ORDER BY bs.rowid`, book.ID)
	book.Series, err = readRows(rows, err, func(row scanner) (Series, error) {
		var series Series
		var number sql.NullFloat64
		err := row.Scan(&series.Name, &number)
		series.Number = formatSeriesNumber(number)
		return series, err
	})

	if err != nil {
		return err
	}

	book.Subjects, err = readBookSubjects(ctx, tx, book.ID)
	return err
}

// readBookSubjects gives the saved subject names in their original order.
func readBookSubjects(ctx context.Context, tx *sql.Tx, bookID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT s.name
		FROM book_subjects bs JOIN subjects s ON s.id = bs.subject_id
		WHERE bs.book_id = ? ORDER BY bs.rowid`, bookID)
	return readRows(rows, err, func(row scanner) (string, error) {
		var subject string
		err := row.Scan(&subject)
		return subject, err
	})
}

// formatSeriesNumber gives "2" for 2.0 and "" for NULL. Precision -1 keeps only the digits needed to get the same number back.
func formatSeriesNumber(number sql.NullFloat64) string {
	if !number.Valid {
		return ""
	}

	return strconv.FormatFloat(number.Float64, 'f', -1, 64)
}
