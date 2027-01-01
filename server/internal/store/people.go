package store

// Small link tables say who made a book and which series and subjects it belongs to.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"math"
	"strconv"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/names"
)

// Person is a name such as "J. R. R. Tolkien" and the work that person did on a book.
type Person struct {
	Name     string `json:"name"`     // "J. R. R. Tolkien"
	SortName string `json:"sortName"` // "Tolkien, J. R. R.". When saving, "" means that the book does not say it.
	Role     string `json:"role"`     // "author", "translator", ...
}

// Series is a named collection such as "Dune".
type Series struct {
	Name   string `json:"name"`
	Number string `json:"number"` // "2" or "1.5", or "" when not known.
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

// saveBookLists keeps the file's metadata before applying any display rules.
func saveBookLists(ctx context.Context, tx *sql.Tx, bookID string, book Book) error {
	if err := saveFileMetadata(ctx, tx, bookID, book); err != nil {
		return err
	}

	var locked string

	if err := tx.QueryRowContext(ctx, "SELECT locked_fields FROM books WHERE id = ?", bookID).Scan(&locked); err != nil {
		return mustExist(err, "book", bookID)
	}

	if !hasLock(locked, "subjects") {
		return saveBookSubjects(ctx, tx, bookID, book.Subjects)
	}

	return nil
}

// saveBookPeople replaces the persons of a book. The first one gets position 0, the next one 1, because the order on the cover matters.
// "Austen, Jane" and "Jane Austen" share a key and use the better spelling.
func saveBookPeople(ctx context.Context, tx *sql.Tx, bookID string, people []Person, refreshLinked bool) error {
	type personLink struct{ id, role string }
	var links []personLink
	seen := make(map[[2]string]bool)

	for _, person := range people {
		name, role := names.Person(cleanText(person.Name)), cleanText(person.Role)

		if name == "" {
			continue
		}

		if role == "" {
			role = "author"
		}

		key := names.PersonKey(name)
		link := [2]string{key, role}

		if seen[link] {
			continue
		}

		id, err := savePerson(ctx, tx, name, key, cleanText(person.SortName), refreshLinked)

		if err != nil {
			return err
		}

		links = append(links, personLink{id, role})
		seen[link] = true
	}

	// Keep the old links until the spelling choice has counted them.
	if _, err := tx.ExecContext(ctx, "DELETE FROM book_people WHERE book_id = ?", bookID); err != nil {
		return err
	}

	for position, link := range links {
		if _, err := tx.ExecContext(ctx, "INSERT INTO book_people (book_id, person_id, role, position) VALUES (?, ?, ?, ?)",
			bookID, link.id, link.role, position); err != nil {
			return err
		}
	}

	return nil
}

type personSpelling struct {
	id, name string
	books    int
}

// bestPerson keeps the better spelling, then the person with more books. The id breaks a remaining tie.
func bestPerson(people []personSpelling) personSpelling {
	var best personSpelling

	for _, p := range people {
		if best.id == "" || names.Better(p.name, best.name) ||
			(!names.Better(best.name, p.name) && p.books > best.books) {
			best = p
		}
	}

	return best
}

func personSpellings(ctx context.Context, tx *sql.Tx, key string) ([]personSpelling, error) {
	// One spelling needs no book count. With two or more, COUNT ignores a book's extra roles.
	rows, err := tx.QueryContext(ctx, `WITH matching AS MATERIALIZED (
		SELECT id, name FROM people WHERE name_key = ?
		) SELECT p.id, p.name, CASE WHEN (SELECT COUNT(*) FROM matching) > 1 THEN
		(SELECT COUNT(DISTINCT bp.book_id) FROM book_people bp WHERE bp.person_id = p.id)
		ELSE 0 END FROM matching p ORDER BY p.id`, key)

	return readRows(rows, err, func(row scanner) (personSpelling, error) {
		var p personSpelling
		err := row.Scan(&p.id, &p.name, &p.books)
		return p, err
	})
}

func savePerson(ctx context.Context, tx *sql.Tx, name, key, sorting string, refreshLinked bool) (string, error) {
	people, err := personSpellings(ctx, tx, key)

	if err != nil {
		return "", err
	}

	best := bestPerson(people)

	if best.id == "" {
		if sorting == "" || key == "" {
			sorting = sortName(name)
		}

		// An old row can already have the exact name while its key waits to be filled.
		var id string
		err := tx.QueryRowContext(ctx, `INSERT INTO people (id, name, sort_name, name_key)
				VALUES (?, ?, ?, ?) ON CONFLICT (name) DO UPDATE SET name_key = excluded.name_key RETURNING id`,
			rand.Text(), name, sorting, key).Scan(&id)
		return id, err
	}

	if name == best.name && sorting != "" {
		_, err := tx.ExecContext(ctx, "UPDATE people SET sort_name = ? WHERE id = ? AND sort_name = ? AND sort_name <> ?",
			sorting, best.id, sortName(name), sorting)
		return best.id, err
	}

	better := names.Better(name, best.name)

	if !better && !(name != best.name && name == names.Person(best.name)) {
		return best.id, nil
	}

	// If the nicer spelling already has a row, use that row instead of violating UNIQUE(name).
	var existing string
	err = tx.QueryRowContext(ctx, "SELECT id FROM people WHERE name = ?", name).Scan(&existing)

	if err == nil {
		if !better {
			return best.id, nil
		}

		return existing, nil
	}

	if err != sql.ErrNoRows {
		return "", err
	}

	if _, err := tx.ExecContext(ctx, "UPDATE people SET name = ?, sort_name = ? WHERE id = ?", name, sortName(name), best.id); err != nil {
		return "", err
	}

	if _, err := tx.ExecContext(ctx, "UPDATE search_docs SET title = ? WHERE kind = 'PERSON' AND item_id = ?", name, best.id); err != nil {
		return "", err
	}

	if !refreshLinked {
		return best.id, nil
	}

	rows, err := tx.QueryContext(ctx, "SELECT DISTINCT book_id FROM book_people WHERE person_id = ?", best.id)
	ids, err := readRows(rows, err, scanString)

	if err != nil {
		return "", err
	}

	for _, id := range ids {
		if err := saveSearch(ctx, tx, id); err != nil {
			return "", err
		}
	}

	return best.id, nil
}

func (c *Catalog) tidyPeople(ctx context.Context) error {
	for {
		done := false
		err := c.inTx(ctx, false, func(tx *sql.Tx) error {
			rows, err := tx.QueryContext(ctx, "SELECT id, name FROM people WHERE name_key IS NULL ORDER BY id LIMIT ?", tidyBatch)
			people, err := readRows(rows, err, func(row scanner) (personSpelling, error) {
				var p personSpelling
				err := row.Scan(&p.id, &p.name)
				return p, err
			})

			if err != nil {
				return err
			}

			done = len(people) < tidyBatch

			for _, p := range people {
				key := names.PersonKey(names.Person(p.name))

				if _, err := tx.ExecContext(ctx, "UPDATE people SET name_key = ? WHERE id = ?", key, p.id); err != nil {
					return err
				}
			}

			return nil
		})

		if err != nil {
			return err
		}

		if done {
			break
		}
	}

	rows, err := c.db.QueryContext(ctx, "SELECT name_key FROM people WHERE name_key <> '' GROUP BY name_key HAVING COUNT(*) > 1")
	keys, err := readRows(rows, err, scanString)

	if err != nil {
		return err
	}

	for _, key := range keys {
		if err := c.mergePeople(ctx, key); err != nil {
			return err
		}
	}

	return nil
}

func (c *Catalog) mergePeople(ctx context.Context, key string) error {
	var winner string

	for {
		done := false
		err := c.inTx(ctx, false, func(tx *sql.Tx) error {
			if winner == "" {
				people, err := personSpellings(ctx, tx, key)

				if err != nil {
					return err
				}

				winner = bestPerson(people).id
			}

			rows, err := tx.QueryContext(ctx, `SELECT DISTINCT bp.book_id FROM people p JOIN book_people bp ON bp.person_id = p.id
					WHERE p.name_key = ? AND p.id <> ? ORDER BY bp.book_id LIMIT ?`, key, winner, tidyBatch)
			ids, err := readRows(rows, err, scanString)

			if err != nil {
				return err
			}

			done = len(ids) < tidyBatch

			for _, id := range ids {
				// When both spellings already occur with the same role, keep the first position.
				if _, err := tx.ExecContext(ctx, `INSERT INTO book_people (book_id, person_id, role, position)
							SELECT bp.book_id, ?, bp.role, bp.position FROM book_people bp JOIN people p ON p.id = bp.person_id
							WHERE bp.book_id = ? AND p.name_key = ? AND p.id <> ?
							ON CONFLICT (book_id, person_id, role) DO UPDATE SET position = MIN(book_people.position, excluded.position)`, winner, id, key, winner); err != nil {
					return err
				}

				if _, err := tx.ExecContext(ctx, `DELETE FROM book_people WHERE book_id = ? AND person_id IN
							(SELECT id FROM people WHERE name_key = ? AND id <> ?)`, id, key, winner); err != nil {
					return err
				}

				if err := saveSearch(ctx, tx, id); err != nil {
					return err
				}
			}

			return nil
		})

		if err != nil || done {
			return err
		}
	}
}

func parseSeriesNumber(text string) (float64, bool) {
	number, err := strconv.ParseFloat(strings.TrimSpace(cleanText(text)), 64)
	return number, err == nil && !math.IsNaN(number) && !math.IsInf(number, 0)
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

		number, valid := parseSeriesNumber(entry.Number)
		var position any

		// "NaN" and "Inf" parse without an error, but neither is a book number. A nil value is stored as NULL.
		if valid {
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

	book.Series, err = readBookSeries(ctx, tx, book.ID)

	if err != nil {
		return err
	}

	book.Subjects, err = readBookSubjects(ctx, tx, book.ID)
	return err
}

func readBookSeries(ctx context.Context, tx *sql.Tx, bookID string) ([]Series, error) {
	// The link rowid follows insertion order. The series position is a book number, so it is not used to sort.
	rows, err := tx.QueryContext(ctx, `SELECT s.name, bs.position
		FROM book_series bs JOIN series s ON s.id = bs.series_id
		WHERE bs.book_id = ? ORDER BY bs.rowid`, bookID)
	return readRows(rows, err, func(row scanner) (Series, error) {
		var series Series
		var number sql.NullFloat64
		err := row.Scan(&series.Name, &number)
		series.Number = formatSeriesNumber(number)
		return series, err
	})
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
