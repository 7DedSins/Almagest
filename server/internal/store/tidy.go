package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/names"
)

const tidyRules = 1
const tidyBatch = 200

type fileMetadata struct {
	Title     string   `json:"title"`
	SortTitle string   `json:"sortTitle"`
	People    []Person `json:"people"`
	Series    []Series `json:"series"`
	saved     bool
}

func saveFileMetadata(ctx context.Context, tx *sql.Tx, id string, book Book) error {
	data, err := json.Marshal(fileMetadata{Title: book.Title, SortTitle: book.SortTitle,
		People: append([]Person{}, book.People...), Series: append([]Series{}, book.Series...)})

	if err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx, "UPDATE books SET from_file = ? WHERE id = ?", string(data), id)
	return err
}

func decodeFileMetadata(raw sql.NullString) (fileMetadata, error) {
	var data fileMetadata

	if raw.Valid {
		if err := json.Unmarshal([]byte(raw.String), &data); err != nil {
			return data, errors.New("The saved book metadata is invalid.")
		}

		data.saved = true
	}

	return data, nil
}

func hasLock(locked, field string) bool {
	return strings.Contains(" "+locked+" ", " "+field+" ")
}

func bookFolder(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	var folder string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT f.folder_id FROM files f WHERE f.id = `+bookFileID+`), '')
		FROM books b WHERE b.id = ?`, id).Scan(&folder)
	return folder, err
}

func tidyBook(ctx context.Context, tx *sql.Tx, bookID string) error {
	return tidyBookDisplay(ctx, tx, bookID, true)
}

// A full tidy refreshes linked books in its final batches.
func tidyBookDisplay(ctx context.Context, tx *sql.Tx, bookID string, refreshLinked bool) error {
	var raw sql.NullString
	var locked, savedPath, title, sorting string
	err := tx.QueryRowContext(ctx, `SELECT b.from_file, b.locked_fields, b.title, b.sort_title,
		COALESCE((SELECT f.path FROM files f WHERE f.id = `+bookFileID+`), '') FROM books b WHERE b.id = ?`,
		bookID).Scan(&raw, &locked, &title, &sorting, &savedPath)

	if err != nil {
		return err
	}

	data, err := decodeFileMetadata(raw)

	if err != nil || !data.saved {
		return err
	}

	fileName, err := displayPath(savedPath)

	if err != nil {
		return err
	}

	shown := names.Title(cleanText(data.Title), fileName)

	if shown == "" {
		shown = title
	}

	sortTitle := shown

	if shown == data.Title && data.SortTitle != "" {
		sortTitle = data.SortTitle
	}

	if !hasLock(locked, "title") && !hasLock(locked, "sort_title") {
		sortTitle = names.SortKey(sortTitle)
	} else if hasLock(locked, "title") {
		shown, sortTitle = title, sorting
	} else {
		sortTitle = sorting
	}

	if shown != title || sortTitle != sorting {
		if _, err := tx.ExecContext(ctx, "UPDATE books SET title = ?, sort_title = ? WHERE id = ?", shown, sortTitle, bookID); err != nil {
			return err
		}
	}

	if !hasLock(locked, "people") {
		if err := saveBookPeople(ctx, tx, bookID, data.People, refreshLinked); err != nil {
			return err
		}
	}

	return saveSearch(ctx, tx, bookID)
}

func tidyBookAndFolder(ctx context.Context, tx *sql.Tx, id string) error {
	if err := tidyBook(ctx, tx, id); err != nil {
		return err
	}

	folder, err := bookFolder(ctx, tx, id)

	if err != nil {
		return err
	}

	if folder == "" {
		return tidyRootSeries(ctx, tx, id)
	}

	var wasSeries bool

	if err := tx.QueryRowContext(ctx, "SELECT series_id IS NOT NULL FROM library_folders WHERE id = ?", folder).Scan(&wasSeries); err != nil {
		return err
	}

	name, err := folderSeries(ctx, tx, folder)

	if err != nil {
		return err
	}

	// In a folder that was no series and is none now, no neighbour changes. Without this, every book of a folder with 10,000 books would look at all others.
	if name == "" && !wasSeries {
		return tidyRootSeries(ctx, tx, id)
	}

	return tidyFolder(ctx, tx, folder)
}

func tidyRootSeries(ctx context.Context, tx *sql.Tx, id string) error {
	var raw sql.NullString
	var locked string
	err := tx.QueryRowContext(ctx, "SELECT from_file, locked_fields FROM books WHERE id = ?", id).Scan(&raw, &locked)

	if err != nil || hasLock(locked, "series") {
		return err
	}

	data, err := decodeFileMetadata(raw)

	if err != nil || !data.saved {
		return err
	}

	return tidyBookSeries(ctx, tx, id, data.Series)
}

func tidyBookSeries(ctx context.Context, tx *sql.Tx, id string, series []Series) error {
	current, err := readBookSeries(ctx, tx, id)

	if err != nil {
		return err
	}

	// The stored link has the first spelling of each series and a canonical decimal number.
	wanted := make([]Series, 0, len(series))
	seen := make(map[string]bool)

	for _, entry := range series {
		name := cleanText(entry.Name)

		if name == "" || seen[name] {
			continue
		}

		seen[name] = true
		number, valid := parseSeriesNumber(entry.Number)
		wanted = append(wanted, Series{Name: name, Number: formatSeriesNumber(sql.NullFloat64{Float64: number, Valid: valid})})
	}

	if slices.Equal(current, wanted) {
		return nil
	}

	if err := saveBookSeries(ctx, tx, id, series); err != nil {
		return err
	}

	return saveSearch(ctx, tx, id)
}

// backfillMetadata saves the old display values before any rule changes them.
func backfillMetadata(ctx context.Context, tx *sql.Tx, id string) error {
	book := Book{ID: id}
	var raw sql.NullString
	err := tx.QueryRowContext(ctx, "SELECT from_file, title, sort_title FROM books WHERE id = ?", id).
		Scan(&raw, &book.Title, &book.SortTitle)

	if err != nil || raw.Valid {
		return err
	}

	if err := readBookLists(ctx, tx, &book); err != nil {
		return err
	}

	return saveFileMetadata(ctx, tx, id, book)
}

// TidyAll upgrades saved metadata and folders whenever the saved rule number differs.
func (c *Catalog) TidyAll(ctx context.Context) error {
	version := strconv.Itoa(tidyRules)
	var saved string
	err := c.db.QueryRowContext(ctx, "SELECT value FROM catalog_settings WHERE key = 'tidy_rules'").Scan(&saved)

	if (err != nil && err != sql.ErrNoRows) || saved == version {
		return err
	}

	if err := c.tidyBatches(ctx, "", func(tx *sql.Tx, ids []string) error {
		for _, id := range ids {
			if err := backfillMetadata(ctx, tx, id); err != nil {
				return err
			}
		}

		return nil
	}); err != nil {
		return err
	}

	if err := c.backfillFolders(ctx); err != nil {
		return err
	}

	if err := c.tidyPeople(ctx); err != nil {
		return err
	}

	if err := c.tidyBatches(ctx, "", func(tx *sql.Tx, ids []string) error {
		for _, id := range ids {
			if err := tidyBookDisplay(ctx, tx, id, false); err != nil {
				return err
			}
		}

		return nil
	}); err != nil {
		return err
	}

	if err := c.tidyLibrary(ctx, ""); err != nil {
		return err
	}

	_, err = c.db.ExecContext(ctx, `INSERT INTO catalog_settings (key, value) VALUES ('tidy_rules', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, version)
	return err
}

// tidyLibrary reapplies the series rules using the library setting and saved metadata.
func (c *Catalog) tidyLibrary(ctx context.Context, libraryID string) error {
	err := c.tidyBatches(ctx, libraryID, func(tx *sql.Tx, ids []string) error {
		folders := make(map[string]map[string]bool)

		for _, id := range ids {
			folder, err := bookFolder(ctx, tx, id)

			if err != nil {
				return err
			}

			if folder == "" {
				if err := tidyRootSeries(ctx, tx, id); err != nil {
					return err
				}

				continue
			}

			if folders[folder] == nil {
				folders[folder] = make(map[string]bool)
			}

			folders[folder][id] = true
		}

		for folder, selected := range folders {
			if err := tidyFolderBooks(ctx, tx, folder, selected); err != nil {
				return err
			}
		}

		if libraryID == "" {
			for _, id := range ids {
				if err := saveSearch(ctx, tx, id); err != nil {
					return err
				}
			}
		}

		return nil
	})

	if err != nil {
		return err
	}

	return c.tidyFolderNames(ctx, libraryID)
}

func (c *Catalog) tidyBatches(ctx context.Context, libraryID string, work func(*sql.Tx, []string) error) error {
	after := ""

	for {
		done := false
		err := c.inTx(ctx, false, func(tx *sql.Tx) error {
			query := "SELECT id FROM books WHERE id > ?"
			args := []any{after}

			if libraryID != "" {
				query += " AND library_id = ?"
				args = append(args, libraryID)
			}

			rows, err := tx.QueryContext(ctx, query+" ORDER BY id LIMIT ?", append(args, tidyBatch)...)
			ids, err := readRows(rows, err, scanString)

			if err != nil {
				return err
			}

			done = len(ids) < tidyBatch

			if len(ids) == 0 {
				return nil
			}

			after = ids[len(ids)-1]
			return work(tx, ids)
		})

		if err != nil || done {
			return err
		}
	}
}

func (c *Catalog) backfillFolders(ctx context.Context) error {
	after := ""

	for {
		done := false
		err := c.inTx(ctx, false, func(tx *sql.Tx) error {
			rows, err := tx.QueryContext(ctx, `SELECT id, source_id, path FROM files WHERE id > ?
					AND folder_id IS NULL AND instr(path, '/') > 0 ORDER BY id LIMIT ?`, after, tidyBatch)
			type file struct{ id, source, path string }
			files, err := readRows(rows, err, func(row scanner) (file, error) {
				var f file
				err := row.Scan(&f.id, &f.source, &f.path)
				return f, err
			})

			if err != nil {
				return err
			}

			done = len(files) < tidyBatch

			for _, f := range files {
				folder, err := fileFolder(ctx, tx, f.source, f.path)

				if err != nil {
					return err
				}

				if _, err := tx.ExecContext(ctx, "UPDATE files SET folder_id = ? WHERE id = ?", folder, f.id); err != nil {
					return err
				}

				after = f.id
			}

			return nil
		})

		if err != nil || done {
			return err
		}
	}
}

// tidyLinkedFile cleans the book and refreshes both its chosen folder and the folder the file is in.
func tidyLinkedFile(ctx context.Context, tx *sql.Tx, fileID string) error {
	var bookID, folderID string
	err := tx.QueryRowContext(ctx, `SELECT e.book_id, COALESCE(f.folder_id, '') FROM files f
		JOIN edition_files ef ON ef.file_id = f.id JOIN editions e ON e.id = ef.edition_id WHERE f.id = ?`, fileID).Scan(&bookID, &folderID)

	if err == sql.ErrNoRows {
		return nil
	}

	if err != nil {
		return err
	}

	if err := tidyBookAndFolder(ctx, tx, bookID); err != nil {
		return err
	}

	chosen, err := bookFolder(ctx, tx, bookID)

	if err != nil || folderID == "" || chosen == folderID {
		return err
	}

	return tidyFolder(ctx, tx, folderID)
}
