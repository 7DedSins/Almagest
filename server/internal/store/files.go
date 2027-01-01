package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"time"

	"github.com/7DedSins/Almagest/server/internal/format"
)

// FoundFile is what a scan knows about a file from the folder listing, without reading the file.
type FoundFile struct {
	Path    string    // "Herbert/Dune.epub", the real name on disk.
	Size    int64     // In bytes.
	ModTime time.Time // Zero when the storage has no time.
	Tag     string    // source.Entry.Tag. Another tag means that the content changed.
	Format  string    // "EPUB", a name from the package format.
}

// SaveResult counts what SaveFiles did: 100 files can be 3 new, 1 changed and 96 the same.
type SaveResult struct{ New, Changed, Same int }

// File is one file as the catalog knows it.
type File struct {
	ID                      string
	SourceID                string
	Path                    string // The real name again, also when it is not valid UTF-8.
	Size                    int64
	ModTime                 time.Time
	Tag, Format             string
	SHA256, KOReaderHash    string  // Empty until the whole file was read.
	DurationSeconds         float64 // 0 when not known.
	Presence                string  // "PRESENT", "ABSENT_ONCE" or "MISSING".
	FirstSeenAt, LastSeenAt time.Time
	MetaError               string // Why title and author could not be read.
	ReadVersion             int    // The number of the reader that opened it. 0 when it waits to be opened.
	QuickHash               string // The fingerprint from bookfile.QuickHash. Empty when it is not known.
}

// SaveFiles saves one page of files that a scan found: all of them, or none when one is wrong.
//
// A file that is new gets a row. A file that was missing is present again, in its old row, so its book and everybody's
// place in it are as before. SaveFiles never marks a file as missing. It sees one page and cannot know whether the
// scan was complete.
func (c *Catalog) SaveFiles(ctx context.Context, sourceID string, found []FoundFile) (SaveResult, error) {
	var result SaveResult
	err := c.inTx(ctx, false, func(tx *sql.Tx) error {
		if err := requireID(ctx, tx, "sources", "source", sourceID); err != nil {
			return err
		}

		now := saveTime(time.Now())
		changedFolders := make(map[string]bool)

		for _, f := range found {
			_, known := format.Get(f.Format)

			if f.Path == "" || f.Tag == "" || f.Size < 0 || !known {
				return errors.New("A file needs a path, a change tag, a nonnegative size and a known format.")
			}

			path, mtime := EncodePath(f.Path), saveTime(f.ModTime)
			folder, err := fileFolder(ctx, tx, sourceID, path)

			if err != nil {
				return err
			}

			var id, tag, formatName string
			var oldFolder sql.NullString
			err = tx.QueryRowContext(ctx, "SELECT id, change_tag, format, folder_id FROM files WHERE source_id = ? AND path = ?",
				sourceID, path).Scan(&id, &tag, &formatName, &oldFolder)

			switch {
			case err == sql.ErrNoRows:
				_, err = tx.ExecContext(ctx, `INSERT INTO files
					(id, source_id, path, size, mtime, change_tag, format, presence, first_seen_at, last_seen_at, folder_id)
							VALUES (?, ?, ?, ?, ?, ?, ?, 'PRESENT', ?, ?, ?)`,
					rand.Text(), sourceID, path, f.Size, mtime, f.Tag, f.Format, now, now, folder)
				result.New++
			case err != nil:
				return err
			case tag == f.Tag && formatName == f.Format:
				// The content did not change, so the hashes and the length stay.
				_, err = tx.ExecContext(ctx, `UPDATE files SET size = ?, mtime = ?, last_seen_at = ?,
					presence = 'PRESENT', folder_id = ? WHERE id = ?`, f.Size, mtime, now, folder, id)
				result.Same++
			default:
				// The content changed. What was read from the old content is wrong now and is read again later.
				_, err = tx.ExecContext(ctx, `UPDATE files SET size = ?, mtime = ?, last_seen_at = ?,
					presence = 'PRESENT', change_tag = ?, format = ?, sha256 = NULL, koreader_hash = NULL,
					duration_seconds = NULL, meta_error = NULL, read_version = NULL, quick_hash = NULL, folder_id = ? WHERE id = ?`, f.Size, mtime, now, f.Tag, f.Format, folder, id)

				if err != nil {
					return err
				}

				// The chapters came from the old content too.
				_, err = tx.ExecContext(ctx, "DELETE FROM chapters WHERE file_id = ?", id)
				result.Changed++
			}

			if err != nil {
				return err
			}

			if folder.Valid && oldFolder != folder {
				changedFolders[folder.String] = true
			}
		}

		for id := range changedFolders {
			if err := tidyFolderListing(ctx, tx, id); err != nil {
				return err
			}
		}

		return nil
	})

	if err != nil {
		return SaveResult{}, err
	}

	return result, nil
}

// COALESCE gives the first value that is not NULL. A hash that is not known becomes "" and an unknown length becomes 0.
const fileColumns = `f.id, f.source_id, f.path, f.size, f.mtime, f.change_tag, f.format,
	COALESCE(f.sha256, ''), COALESCE(f.koreader_hash, ''), COALESCE(f.duration_seconds, 0),
	f.presence, f.first_seen_at, f.last_seen_at, COALESCE(f.meta_error, ''),
	COALESCE(f.read_version, 0), COALESCE(f.quick_hash, '')`

// scanFile reads the columns above, in the same order. extra is for columns that a query adds behind them.
func scanFile(row scanner, extra ...any) (File, error) {
	var f File
	columns := []any{&f.ID, &f.SourceID, &f.Path, &f.Size, (*catalogTime)(&f.ModTime), &f.Tag,
		&f.Format, &f.SHA256, &f.KOReaderHash, &f.DurationSeconds, &f.Presence,
		(*catalogTime)(&f.FirstSeenAt), (*catalogTime)(&f.LastSeenAt), &f.MetaError, &f.ReadVersion, &f.QuickHash}

	if err := row.Scan(append(columns, extra...)...); err != nil {
		return File{}, err
	}

	// `caf\xE9.epub` becomes the real name with the byte E9, which opens the file.
	path, err := DecodePath(f.Path)
	f.Path = path
	return f, err
}

// Files gives all files of a source, also the missing ones. A scan compares them with what it finds.
func (c *Catalog) Files(ctx context.Context, sourceID string) ([]File, error) {
	return readFor(ctx, c, "sources", "source", sourceID, "SELECT "+fileColumns+" FROM files f WHERE f.source_id = ? ORDER BY f.path",
		func(row scanner) (File, error) {
			return scanFile(row)
		})
}
