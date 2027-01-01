package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"path"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/names"
)

// fileFolder turns "Asia/Star/Vol 1.epub" into the id for "Asia/Star".
func fileFolder(ctx context.Context, tx *sql.Tx, sourceID, savedPath string) (sql.NullString, error) {
	var parent sql.NullString
	dir := path.Dir(savedPath)

	if dir == "." {
		return parent, nil
	}

	var prefix string

	for _, part := range strings.Split(dir, "/") {
		prefix += part
		var id string
		err := tx.QueryRowContext(ctx, "SELECT id FROM library_folders WHERE source_id = ? AND path = ?", sourceID, prefix).Scan(&id)

		if err == sql.ErrNoRows {
			decoded, decodeErr := displayPath(part)

			if decodeErr != nil {
				return parent, decodeErr
			}

			name := names.Folder(decoded)
			id = rand.Text()
			_, err = tx.ExecContext(ctx, `INSERT INTO library_folders (id, source_id, parent_id, path, name, sort_name)
					VALUES (?, ?, ?, ?, ?, ?)`, id, sourceID, parent, prefix, name, names.SortKey(name))
		}

		if err != nil {
			return parent, err
		}

		parent = sql.NullString{String: id, Valid: true}
		prefix += "/"
	}

	return parent, nil
}

// bookFileID picks one file for a book. The file with the smallest saved path wins, even when it is missing.
const bookFileID = `(SELECT f.id FROM editions e JOIN edition_files ef ON ef.edition_id = e.id
	JOIN files f ON f.id = ef.file_id WHERE e.book_id = b.id ORDER BY f.path, f.id LIMIT 1)`

type folderBook struct {
	id, savedPath, locked string
	data                  fileMetadata
}

// folderBooks returns books that take their place from a file directly in this folder.
func folderBooks(ctx context.Context, tx *sql.Tx, folderID string) ([]folderBook, error) {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT b.id, f.path, b.locked_fields, b.from_file
		FROM files f JOIN edition_files ef ON ef.file_id = f.id JOIN editions e ON e.id = ef.edition_id
		JOIN books b ON b.id = e.book_id
		WHERE f.folder_id = ? AND f.id = `+bookFileID, folderID)

	return readRows(rows, err, func(row scanner) (folderBook, error) {
		var book folderBook
		var raw sql.NullString
		err := row.Scan(&book.id, &book.savedPath, &book.locked, &raw)

		if err == nil {
			book.data, err = decodeFileMetadata(raw)
		}

		return book, err
	})
}

// folderSeries uses the listing even when only one of its volumes has been read.
func folderSeries(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	var name, sortBy, parent string
	err := tx.QueryRowContext(ctx, `SELECT d.name, l.sort_by,
		COALESCE((SELECT p.name FROM library_folders p WHERE p.id = d.parent_id
			AND EXISTS (SELECT 1 FROM files f WHERE f.folder_id = p.id)), '')
		FROM library_folders d JOIN sources s ON s.id = d.source_id JOIN libraries l ON l.id = s.library_id
		WHERE d.id = ?`, id).Scan(&name, &sortBy, &parent)

	if err != nil || sortBy == "BOOKS" {
		return "", err
	}

	rows, err := tx.QueryContext(ctx, "SELECT path FROM files WHERE folder_id = ?", id)
	paths, err := readRows(rows, err, scanString)

	if err != nil {
		return "", err
	}

	bases := make(map[string]bool)

	for _, saved := range paths {
		base := path.Base(saved)
		bases[format.Title(base)] = true
	}

	if len(bases) < 2 {
		return "", nil
	}

	// "Jane Austen" and "Austen, Jane" are folders of an author and no series, also when only a book in another folder names her.
	var isAuthor bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM people p JOIN book_people bp ON bp.person_id = p.id
		WHERE p.name_key = ? AND bp.role = 'author')`, names.PersonKey(name)).Scan(&isAuthor)

	if err != nil || isAuthor {
		return "", err
	}

	rows, err = tx.QueryContext(ctx, `SELECT COUNT(DISTINCT e.book_id) FROM files f JOIN edition_files ef ON ef.file_id = f.id
		JOIN editions e ON e.id = ef.edition_id JOIN book_people bp ON bp.book_id = e.book_id
		JOIN books b ON b.id = e.book_id JOIN people p ON p.id = bp.person_id
		WHERE f.folder_id = ? AND bp.role = 'author' AND f.id = `+bookFileID+` GROUP BY p.id`, id)
	authors, err := readRows(rows, err, func(row scanner) (int, error) {
		var books int
		err := row.Scan(&books)
		return books, err
	})

	if err != nil {
		return "", err
	}

	most, all := 0, 0

	for _, books := range authors {
		most = max(most, books)
		all += books
	}

	// A folder such as "Novels" with one book each by Ann, Bob, Cy and Dan is a shelf and no series. In a series, one author wrote at least half of the books.
	// Books without a known author do not count, and with fewer than four authors nobody can tell.
	if len(authors) >= 4 && most*2 < all {
		return "", nil
	}

	if parent != "" {
		name = parent + ": " + name
	}

	return name, nil
}

func scanString(row scanner) (string, error) {
	var value string
	err := row.Scan(&value)
	return value, err
}

// tidyFolder recalculates series for books that take their place from this folder.
func tidyFolder(ctx context.Context, tx *sql.Tx, folderID string) error {
	return tidyFolderBooks(ctx, tx, folderID, nil)
}

// A nil selection updates every book. A batch selection still uses every neighbour to decide the numbering.
func tidyFolderBooks(ctx context.Context, tx *sql.Tx, folderID string, selected map[string]bool) error {
	books, err := folderBooks(ctx, tx, folderID)

	if err != nil {
		return err
	}

	name, err := folderSeries(ctx, tx, folderID)

	if err != nil {
		return err
	}

	if err := saveFolderSeries(ctx, tx, folderID, name); err != nil {
		return err
	}

	// A book that names this very series should know its number. But some makers write 1 into every book, and then no number of this folder is believed.
	trusted := make(map[string]string)
	used := make(map[float64]bool)

	for _, book := range books {
		for _, entry := range book.data.Series {
			number, ok := parseSeriesNumber(entry.Number)

			if !ok || names.PersonKey(names.Folder(entry.Name)) != names.PersonKey(name) {
				continue
			}

			if used[number] {
				trusted = nil
				break
			}

			used[number] = true
			trusted[book.id] = entry.Number
			break
		}

		if trusted == nil {
			break
		}
	}

	for _, book := range books {
		if (selected != nil && !selected[book.id]) || hasLock(book.locked, "series") || !book.data.saved {
			continue
		}

		series := book.data.Series

		if name != "" {
			number := trusted[book.id]

			if number == "" {
				decoded, err := displayPath(path.Base(book.savedPath))

				if err != nil {
					return err
				}

				number = guessNumber(format.Title(decoded), book.data)
			}

			series = []Series{{Name: name, Number: number}}
		}

		if err := tidyBookSeries(ctx, tx, book.id, series); err != nil {
			return err
		}
	}

	return nil
}

// guessNumber looks for the number of a volume: in the name of the file ("Star v03"), then in the title ("The Wall (Star Book 3)"), and at last in another
// series that the book names. It gives "" when nobody knows.
func guessNumber(fileTitle string, data fileMetadata) string {
	for _, text := range []string{fileTitle, data.Title} {
		if number, ok := names.Number(text); ok {
			return formatSeriesNumber(sql.NullFloat64{Float64: number, Valid: true})
		}
	}

	for _, entry := range data.Series {
		if _, ok := parseSeriesNumber(entry.Number); ok {
			return entry.Number
		}
	}

	return ""
}

// The folder keeps its series id even when its direct files have yet to be read.
func saveFolderSeries(ctx context.Context, tx *sql.Tx, folderID, name string) error {
	var seriesID any

	if name != "" {
		if _, err := tx.ExecContext(ctx, "INSERT INTO series (id, name) VALUES (?, ?) ON CONFLICT (name) DO NOTHING",
			rand.Text(), name); err != nil {
			return err
		}

		var id string

		if err := tx.QueryRowContext(ctx, "SELECT id FROM series WHERE name = ?", name).Scan(&id); err != nil {
			return err
		}

		seriesID = id
	}

	_, err := tx.ExecContext(ctx, "UPDATE library_folders SET series_id = ? WHERE id = ? AND series_id IS NOT ?", seriesID, folderID, seriesID)
	return err
}

// A change to direct files can change this folder's series and the names of its children's series.
func tidyFolderListing(ctx context.Context, tx *sql.Tx, id string) error {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM library_folders WHERE id = ? OR parent_id = ?", id, id)
	ids, err := readRows(rows, err, scanString)

	if err != nil {
		return err
	}

	for _, folderID := range ids {
		if err := tidyFolder(ctx, tx, folderID); err != nil {
			return err
		}
	}

	return nil
}

// TidyFolders looks at all folders of a storage again. The scan calls it at its end: a book that was read late can name an author, and the folder with the name
// of this author is then no series any more.
func (c *Catalog) TidyFolders(ctx context.Context, sourceID string) error {
	var libraryID string
	err := c.db.QueryRowContext(ctx, "SELECT library_id FROM sources WHERE id = ?", sourceID).Scan(&libraryID)

	if err != nil {
		return mustExist(err, "source", sourceID)
	}

	return c.tidyFolderNames(ctx, libraryID)
}

// tidyFolderNames decides for each folder whether it is a series, also when none of its books was read yet. Books are changed only where the answer is new.
func (c *Catalog) tidyFolderNames(ctx context.Context, libraryID string) error {
	after := ""

	for {
		done := false
		err := c.inTx(ctx, false, func(tx *sql.Tx) error {
			type savedFolder struct{ id, series string }
			rows, err := tx.QueryContext(ctx, `SELECT d.id, COALESCE(n.name, '') FROM library_folders d JOIN sources s ON s.id = d.source_id
				LEFT JOIN series n ON n.id = d.series_id
				WHERE d.id > ? AND (? = '' OR s.library_id = ?) ORDER BY d.id LIMIT ?`,
				after, libraryID, libraryID, tidyBatch)
			folders, err := readRows(rows, err, func(row scanner) (savedFolder, error) {
				var f savedFolder
				err := row.Scan(&f.id, &f.series)
				return f, err
			})

			if err != nil {
				return err
			}

			done = len(folders) < tidyBatch

			for _, folder := range folders {
				after = folder.id
				name, err := folderSeries(ctx, tx, folder.id)

				if err != nil {
					return err
				}

				if name == folder.series {
					continue
				}

				if err := tidyFolder(ctx, tx, folder.id); err != nil {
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

// "caf\xE9.epub" becomes display text, with a replacement character for an invalid byte.
func displayPath(saved string) (string, error) {
	name, err := DecodePath(saved)

	if err != nil {
		return "", errors.New("A saved file name is invalid.")
	}

	return cleanText(name), nil
}
