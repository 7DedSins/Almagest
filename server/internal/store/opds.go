package store

import (
	"context"
	"encoding/json"
)

// filterInitials matches the first character exactly, so "a" and "A" are separate values. nil adds no filter, and an empty list
// matches nothing.
func filterInitials(where string, args []any, column string, initials []string) (string, []any) {
	if initials == nil {
		return where, args
	}

	// "AND 0" is never true.
	if len(initials) == 0 {
		return where + " AND 0", args
	}

	for _, initial := range initials {
		args = append(args, initial)
	}

	return where + " AND substr(" + column + ", 1, 1) IN (" + placeholders(len(initials)) + ")", args
}

// TitleInitials gives the first characters of visible titles in their saved sort form.
func (c *Catalog) TitleInitials(ctx context.Context) ([]string, error) {
	rows, err := c.db.QueryContext(ctx, "SELECT DISTINCT substr(b.sort_title, 1, 1) FROM books b WHERE "+visibleBook)
	return readRows(rows, err, scanInitial)
}

// AuthorInitials gives the first characters of the sort names of authors with visible books.
func (c *Catalog) AuthorInitials(ctx context.Context) ([]string, error) {
	rows, err := c.db.QueryContext(ctx, "SELECT DISTINCT substr(g.sort_name, 1, 1) FROM people g WHERE EXISTS (SELECT 1"+groupBooks(authorGroup, "")+")")
	return readRows(rows, err, scanInitial)
}

// scanInitial reads one saved first character, such as "a".
func scanInitial(row scanner) (string, error) {
	var initial string
	err := row.Scan(&initial)
	return initial, err
}

// BookFile is one downloadable part of an edition, with its size in bytes.
type BookFile struct {
	ID, Format string
	Size       int64
}

// BookFiles gives one copy of each part, with editions in the order they were added.
func (c *Catalog) BookFiles(ctx context.Context, bookIDs []string) (map[string][]BookFile, error) {
	files := make(map[string][]BookFile)

	if len(bookIDs) == 0 {
		return files, nil
	}

	ids, err := json.Marshal(bookIDs)

	if err != nil {
		return nil, err
	}

	// Copy 1 is a present file when there is one. The id breaks ties between copies.
	rows, err := c.db.QueryContext(ctx, `SELECT book_id, file_id, format, size FROM (
        SELECT b.id AS book_id, f.id AS file_id, f.format, f.size, e.added_at, e.id AS edition_id, ef.position,
            row_number() OVER (PARTITION BY e.id, ef.position ORDER BY (f.presence = 'PRESENT') DESC, f.id) AS copy
        FROM books b JOIN editions e ON e.book_id = b.id
        JOIN edition_files ef ON ef.edition_id = e.id JOIN files f ON f.id = ef.file_id
        WHERE b.id IN (SELECT value FROM json_each(?)) AND `+visibleBook+`
    ) WHERE copy = 1 ORDER BY book_id, added_at, edition_id, position`, string(ids))
	_, err = readRows(rows, err, func(row scanner) (struct{}, error) {
		var bookID string
		var file BookFile

		if err := row.Scan(&bookID, &file.ID, &file.Format, &file.Size); err != nil {
			return struct{}{}, err
		}

		files[bookID] = append(files[bookID], file)
		return struct{}{}, nil
	})

	return files, err
}
