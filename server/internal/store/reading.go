package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/7DedSins/Almagest/server/internal/names"
)

// This file knows which files were opened already. A file that nobody has opened yet, or that changed since then, is called unread. So a scan can stop
// at any moment, and the next one goes on with the files that are left.

// ?2 is a JSON text such as {"EPUB":1,"PDF":1}. ?1 is the source or library filter.
// json_each makes a small table from it, here with the two rows EPUB 1 and PDF 1. A format that is not in it has no reader, so its files are left out.
// COALESCE gives 0 for a file that was never opened, and 0 is smaller than every number of a reader.
const unreadJoin = ` JOIN json_each(?2) AS reader ON reader.key = f.format`
const unreadVersion = `COALESCE(f.read_version, 0) < reader.value`
const unreadWhere = ` WHERE f.presence = 'PRESENT' AND ` + unreadVersion

// CountUnread counts the files that wait to be opened.
// versions gives the number of the newest reader for each format, for example {"EPUB": 1, "PDF": 1}.
func (c *Catalog) CountUnread(ctx context.Context, sourceID string, versions map[string]int) (int, error) {
	data, err := json.Marshal(versions)

	if err != nil {
		return 0, err
	}

	var count int
	err = c.inTx(ctx, true, func(tx *sql.Tx) error {
		if err := requireID(ctx, tx, "sources", "source", sourceID); err != nil {
			return err
		}

		return tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM files f"+unreadJoin+unreadWhere+" AND f.source_id = ?1", sourceID, string(data)).Scan(&count)
	})

	return count, err
}

// Unread gives the next files that wait to be opened, at most limit. after is the path of the last file of the page before, and "" asks for the first page.
func (c *Catalog) Unread(ctx context.Context, sourceID string, versions map[string]int, after string, limit int) ([]File, error) {
	if limit < 1 {
		return nil, errors.New("an unread file page limit must be at least 1")
	}

	data, err := json.Marshal(versions)

	if err != nil {
		return nil, err
	}

	return readFor(ctx, c, "sources", "source", sourceID,
		"SELECT "+fileColumns+" FROM files f"+unreadJoin+unreadWhere+" AND f.source_id = ?1 AND f.path > ?3 ORDER BY f.path LIMIT ?4",
		func(row scanner) (File, error) {
			return scanFile(row)
		}, string(data), EncodePath(after), limit)
}

// LibraryUnread counts the same unread files as the scanner, grouped by library.
func (c *Catalog) LibraryUnread(ctx context.Context, libraryID string, versions map[string]int) (map[string]int, error) {
	progress, err := c.LibraryReadProgress(ctx, libraryID, versions)
	result := make(map[string]int, len(progress))

	for id, files := range progress {
		if files.Unread > 0 {
			result[id] = files.Unread
		}
	}

	return result, err
}

type ReadProgress struct {
	Unread int
	Total  int
}

// LibraryReadProgress counts present files with a reader and the subset that still needs reading.
func (c *Catalog) LibraryReadProgress(ctx context.Context, libraryID string, versions map[string]int) (map[string]ReadProgress, error) {
	data, err := json.Marshal(versions)

	if err != nil {
		return nil, err
	}

	rows, err := c.db.QueryContext(ctx, `SELECT s.library_id, SUM(`+unreadVersion+`), COUNT(*)
		FROM files f JOIN sources s ON s.id = f.source_id`+unreadJoin+`
		WHERE f.presence = 'PRESENT' AND (?1 = '' OR s.library_id = ?1)
		GROUP BY s.library_id`, libraryID, string(data))
	type count struct {
		id string
		ReadProgress
	}

	counts, err := readRows(rows, err, func(row scanner) (count, error) {
		var item count
		err := row.Scan(&item.id, &item.Unread, &item.Total)
		return item, err
	})

	if err != nil {
		return nil, err
	}

	result := make(map[string]ReadProgress, len(counts))

	for _, item := range counts {
		result[item.id] = item.ReadProgress
	}

	return result, nil
}

// FileContent is what a reader found in a file.
type FileContent struct {
	Version   int    // The number of the reader, at least 1.
	Problem   string // Why the file cannot be read, for people. "" when it is fine.
	Book      Book   // What the reader found. Only the descriptive fields are used. An empty title is kept as empty in the file metadata.
	BookRead  bool   // The reader learned something about the book itself, although there is a Problem. A protected book has a readable title.
	QuickHash string // From bookfile.QuickHash. "" when there is none.
	PageCount int    // 0 when not known.
}

// SaveContent saves what a reader found, and that the file is done, all together or nothing. tag is the change tag that the file had when it was
// opened. With another one in the catalog, the content belongs to an old file, and the answer is ErrChanged.
func (c *Catalog) SaveContent(ctx context.Context, fileID, tag string, content FileContent) error {
	if content.Version < 1 {
		return errors.New("a reader version must be at least 1")
	}

	return c.inTx(ctx, false, func(tx *sql.Tx) error {
		file, err := readMoveFile(ctx, tx, fileID)

		if err != nil {
			return err
		}

		if file.tag != tag {
			return ErrChanged
		}

		if !file.edition.Valid {
			// Before a new book is made: perhaps this is a file that is gone from another folder of the library.
			old, err := bestMoveFile(ctx, tx, file, sameQuickContent+`
				AND f.presence IN ('ABSENT_ONCE', 'MISSING') AND ef.edition_id IS NOT NULL`,
				content.QuickHash, file.size, file.format)

			if err != nil {
				return err
			}

			if old != nil {
				if err := moveFileTo(ctx, tx, file, old.id, ""); err != nil {
					return err
				}

				// From here on, this is the old file at its new place. It has a book, so no new one is made.
				file.id, file.edition = old.id, old.edition
			}
		}

		display := content.Book

		if display.Title == "" {
			fileName, err := displayPath(file.savedPath)

			if err != nil {
				return err
			}

			display.Title = names.Title("", fileName)

			if display.Title == "" {
				display.Title = fileName
			}
		}

		values, err := bookValues(display)

		if err != nil {
			return err
		}

		switch {
		case !file.edition.Valid:
			// One file is one book, also when the file is bad. Otherwise nobody would see that it is there.
			book, err := addBook(ctx, tx, file.libraryID, values, content.Book)

			if err != nil {
				return err
			}

			edition, err := addEdition(ctx, tx, book.ID, file.format, content.PageCount)

			if err != nil {
				return err
			}

			if err := linkEditionFile(ctx, tx, edition.ID, fileID, 1); err != nil {
				return err
			}
		case content.Problem == "" || content.BookRead:
			// The book keeps its id, so everybody keeps their place in it.
			// After a problem this case needs BookRead: the reader learned something new about the book.
			var bookID string
			err := tx.QueryRowContext(ctx, "SELECT book_id FROM editions WHERE id = ?", file.edition.String).Scan(&bookID)

			if err != nil {
				return err
			}

			if err := updateBook(ctx, tx, bookID, values, content.Book); err != nil {
				return err
			}

			if _, err := tx.ExecContext(ctx, "UPDATE editions SET page_count = NULLIF(?, 0) WHERE id = ?",
				content.PageCount, file.edition.String); err != nil {
				return err
			}
		}

		_, err = tx.ExecContext(ctx, "UPDATE files SET read_version = ?, meta_error = ?, quick_hash = ? WHERE id = ?",
			content.Version, saveText(cleanText(content.Problem)), saveText(content.QuickHash), file.id)

		if err != nil {
			return err
		}

		return tidyLinkedFile(ctx, tx, file.id)
	})
}
