package store

import (
	"context"
	"database/sql"
)

// DownloadFile is a file of a visible book, with what its download name needs.
type DownloadFile struct {
	File
	Title, Author string // Author is the first person with the role "author" of the book, or "".
}

// DownloadFile finds a file of a visible book, even if the source no longer has it.
func (c *Catalog) DownloadFile(ctx context.Context, fileID string) (DownloadFile, error) {
	var file DownloadFile
	row := c.db.QueryRowContext(ctx, `SELECT `+fileColumns+`, b.title,
		COALESCE((SELECT p.name FROM book_people bp JOIN people p ON p.id = bp.person_id
			WHERE bp.book_id = b.id AND bp.role = 'author' ORDER BY bp.position, bp.rowid LIMIT 1), '')
		FROM files f
		JOIN edition_files ef ON ef.file_id = f.id
		JOIN editions e ON e.id = ef.edition_id
		JOIN books b ON b.id = e.book_id
		WHERE f.id = ? AND `+visibleBook, fileID)
	found, err := scanFile(row, &file.Title, &file.Author)

	if err == sql.ErrNoRows {
		return DownloadFile{}, ErrNotFound
	}

	if err != nil {
		return DownloadFile{}, err
	}

	file.File = found
	return file, nil
}
