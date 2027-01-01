package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/7DedSins/Almagest/server/internal/format"
)

// ErrNotFound says that an id does not exist. The full text is for example `book "X7K": not found`.
// Ask for it with errors.Is(err, ErrNotFound). The web server can then answer "404".
var ErrNotFound = errors.New("not found")

// Catalog is the only place with SQL for libraries, sources, files, books and editions. Everybody else calls its functions,
// so nobody can forget a rule, for example that a scan never overwrites what the owner edited.
type Catalog struct{ db *sql.DB }

// NewCatalog wants a database that is open and upgraded, so call Open and Migrate first.
func NewCatalog(db *sql.DB) *Catalog {
	return &Catalog{db: db}
}

// Library is one collection, for example "Novels".
type Library struct {
	ID, Name  string
	SortBy    string
	ManagedBy string // "FILE" for the settings file, or "BROWSER".
	Kind      format.Kind
	CreatedAt time.Time
}

// AddLibrary makes a new, empty library.
func (c *Catalog) AddLibrary(ctx context.Context, name string, kind format.Kind) (Library, error) {
	if name == "" || (kind != format.Ebook && kind != format.Audiobook) {
		return Library{}, errors.New("a library needs a name and kind EBOOK or AUDIOBOOK")
	}

	// rand.Text() gives 26 random letters and digits, so two libraries never get the same id.
	// The database keeps milliseconds. Truncate makes the returned time equal to the saved one.
	l := Library{ID: rand.Text(), Name: name, Kind: kind, ManagedBy: "FILE", SortBy: "FOLDERS", CreatedAt: time.Now().UTC().Truncate(time.Millisecond)}
	_, err := c.db.ExecContext(ctx, "INSERT INTO libraries (id, name, kind, created_at) VALUES (?, ?, ?, ?)",
		l.ID, l.Name, l.Kind, saveTime(l.CreatedAt))

	if err != nil {
		return Library{}, err
	}

	return l, nil
}

// Libraries gives all libraries by name.
func (c *Catalog) Libraries(ctx context.Context) ([]Library, error) {
	rows, err := c.db.QueryContext(ctx, "SELECT id, name, kind, created_at, managed_by, sort_by FROM libraries WHERE removed_at IS NULL ORDER BY name, id")
	return readRows(rows, err, func(row scanner) (Library, error) {
		var l Library
		err := row.Scan(&l.ID, &l.Name, &l.Kind, (*catalogTime)(&l.CreatedAt), &l.ManagedBy, &l.SortBy)
		return l, err
	})
}

// Source is one place with files.
type Source struct {
	ID          string // "books", chosen by the owner in the settings.
	LibraryID   string
	Driver      string // "fs", a folder.
	DisplayName string
	Settings    string // JSON for the driver, for example {"root":"/library"}. Never a password.
	State       string // "NEVER_SCANNED" until the first scan.

	StateDetail    string    // Why State is not "OK".
	LastGoodScanAt time.Time // Zero before the first good scan.
	LastFileCount  int       // The present files after that scan.
}

// AddSource adds a place with files to a library.
func (c *Catalog) AddSource(ctx context.Context, s Source) (Source, error) {
	if s.Settings == "" {
		s.Settings = "{}"
	}

	if s.ID == "" || s.Driver == "" || s.DisplayName == "" || !json.Valid([]byte(s.Settings)) {
		return Source{}, errors.New("a source needs an id, driver, display name and valid JSON settings")
	}

	s.State = "NEVER_SCANNED"
	// INSERT ... SELECT adds one row for each row that SELECT finds. If the library exists that is one, else none.
	result, err := c.db.ExecContext(ctx, `INSERT INTO sources (id, library_id, driver, display_name, settings, state)
		SELECT ?, id, ?, ?, ?, ? FROM libraries WHERE id = ? AND removed_at IS NULL`,
		s.ID, s.Driver, s.DisplayName, s.Settings, s.State, s.LibraryID)

	if err := mustAffect(result, err, "library", s.LibraryID); err != nil {
		return Source{}, err
	}

	return s, nil
}

// A source that has never been scanned has "" for detail and 0 for the file count.
const sourceColumns = `id, library_id, driver, display_name, settings, state,
	COALESCE(state_detail, ''), last_good_scan_at, COALESCE(last_file_count, 0)`

// scanSourceRow reads the columns above, in the same order.
func scanSourceRow(row scanner) (Source, error) {
	var s Source
	err := row.Scan(&s.ID, &s.LibraryID, &s.Driver, &s.DisplayName, &s.Settings, &s.State,
		&s.StateDetail, (*catalogTime)(&s.LastGoodScanAt), &s.LastFileCount)

	return s, err
}

// Sources gives the sources of one library by name.
func (c *Catalog) Sources(ctx context.Context, libraryID string) ([]Source, error) {
	return readFor(ctx, c, "libraries", "library", libraryID,
		"SELECT "+sourceColumns+" FROM sources WHERE library_id = ? ORDER BY display_name, id", scanSourceRow)
}

// Source gives one source.
func (c *Catalog) Source(ctx context.Context, id string) (Source, error) {
	s, err := scanSourceRow(c.db.QueryRowContext(ctx, "SELECT "+sourceColumns+" FROM sources WHERE id = ?", id))

	return s, mustExist(err, "source", id)
}

// inTx runs work inside a transaction: all its changes are saved together, or none are.
func (c *Catalog) inTx(ctx context.Context, readOnly bool, work func(*sql.Tx) error) error {
	return inTx(ctx, c.db, readOnly, work)
}

// inTx is the same for everything that has SQL. Accounts uses it too.
func inTx(ctx context.Context, db *sql.DB, readOnly bool, work func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: readOnly})

	if err != nil {
		return err
	}

	// Rollback undoes everything when work fails. After a successful Commit it does nothing.
	defer tx.Rollback()

	if err := work(tx); err != nil {
		return err
	}

	return tx.Commit()
}

// Go writes a time layout as an example of one fixed date. A saved time is "2026-12-29T08:15:30.250Z", always UTC and always
// of the same length, so sorting the texts also sorts the times.
const catalogTimeLayout = "2006-01-02T15:04:05.000Z"

// saveTime gives the text for the database, or nil, which is saved as NULL, for a time that is not known.
func saveTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}

	return t.UTC().Format(catalogTimeLayout)
}

// catalogTime reads a saved time back. database/sql calls Scan with the value of the column.
type catalogTime time.Time

func (t *catalogTime) Scan(value any) error {
	var text sql.NullString

	if err := text.Scan(value); err != nil {
		return err
	}

	if !text.Valid {
		*t = catalogTime{}
		return nil
	}

	// NULL gave the zero time above. RFC3339Nano also accepts a time without milliseconds.
	parsed, err := time.Parse(time.RFC3339Nano, text.String)
	*t = catalogTime(parsed.UTC())
	return err
}

// saveText saves an empty text as NULL, "not known".
func saveText(text string) any {
	if text == "" {
		return nil
	}

	return text
}

// mustExist turns "no rows" into ErrNotFound with the name of the thing: `library "X7K": not found`.
func mustExist(err error, thing, id string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%s %q: %w", thing, id, ErrNotFound)
	}

	return err
}

// requireID gives ErrNotFound when the table has no row with this id.
func requireID(ctx context.Context, tx *sql.Tx, table, thing, id string) error {
	// SQL allows "?" only for values, not for a table name. table is always a fixed word from our own code, never input.
	query := "SELECT 1 FROM " + table + " WHERE id = ?"

	// A library that was removed is still in the table, but for everybody who asks it does not exist.
	if table == "libraries" {
		query += " AND removed_at IS NULL"
	}

	err := tx.QueryRowContext(ctx, query, id).Scan(new(int))
	return mustExist(err, thing, id)
}

// mustAffect gives ErrNotFound when a statement changed no row, because its id does not exist.
func mustAffect(result sql.Result, err error, thing, id string) error {
	if err != nil {
		return err
	}

	count, err := result.RowsAffected()

	if err == nil && count == 0 {
		return mustExist(sql.ErrNoRows, thing, id)
	}

	return err
}

// readFor gives a list that belongs to one library or source. An empty list and an id that does not exist look the same
// to SQL, so it checks the id first. Both questions are in one transaction and see the same state of the database.
func readFor[T any](ctx context.Context, c *Catalog, table, thing, id, query string, scan func(scanner) (T, error), args ...any) ([]T, error) {
	var items []T
	err := c.inTx(ctx, true, func(tx *sql.Tx) error {
		if err := requireID(ctx, tx, table, thing, id); err != nil {
			return err
		}

		rows, err := tx.QueryContext(ctx, query, append([]any{id}, args...)...)
		items, err = readRows(rows, err, scan)
		return err
	})

	return items, err
}

// scanner is what *sql.Row and *sql.Rows have in common, so one function can read a line from both.
type scanner interface {
	Scan(...any) error
}

// readRows turns every line of an answer into an item. T is the type of the item, for example Library.
func readRows[T any](rows *sql.Rows, err error, scan func(scanner) (T, error)) ([]T, error) {
	if err != nil {
		return nil, err
	}

	defer rows.Close()
	// []T{} is an empty list and not nil, so it becomes [] in JSON and not null.
	items := []T{}

	for rows.Next() {
		item, err := scan(rows)

		if err != nil {
			return nil, err
		}

		items = append(items, item)
	}

	// The loop also ends when reading breaks off. Without this check, half a list would look complete.
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return items, nil
}
