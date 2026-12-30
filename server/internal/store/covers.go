package store

import (
	"context"
	"database/sql"
	"strings"
)

// Cover describes the saved copies and the display information for one picture.
type Cover struct {
	Key, Palette, ThumbHash string
	Ratio                   float64
}

// coverUnlocked selects books whose owner has not locked the cover field.
const coverUnlocked = "instr(' ' || b.locked_fields || ' ', ' cover ') = 0"

// coverFolder takes away all characters at the end that are not slashes, leaving "Herbert/Dune/" or "".
const coverFolder = "rtrim(f.path, replace(f.path, '/', ''))"

// coverFiles connects a book to its files through its editions.
const coverFiles = `FROM files f JOIN edition_files ef ON ef.file_id = f.id
	JOIN editions e ON e.id = ef.edition_id`

// saveBookCover sets an unlocked book cover, or clears its old embedded cover when the reader found none.
func saveBookCover(ctx context.Context, tx *sql.Tx, bookID string, cover Cover) error {
	var from any

	if cover.Key != "" {
		from = "BOOK"
	}

	_, err := tx.ExecContext(ctx, `UPDATE books AS b
		SET cover_key = ?1, cover_palette = ?2, cover_thumbhash = ?3, cover_ratio = ?4, cover_from = ?5
		WHERE b.id = ?6 AND `+coverUnlocked+` AND (?1 IS NOT NULL OR b.cover_from = 'BOOK')`,
		saveText(cover.Key), saveText(cover.Palette), saveText(cover.ThumbHash), coverRatio(cover), from, bookID)

	return err
}

// coverRatio represents the missing ratio as NULL in the catalog.
func coverRatio(cover Cover) any {
	if cover.Key == "" || cover.Ratio == 0 {
		return nil
	}

	return cover.Ratio
}

// FolderCover names one image beside the books, with paths as they are on the storage.
type FolderCover struct {
	Folder, Name, Tag string
}

// savedFolder encodes the directory and leaves a trailing slash, except at the root.
func savedFolder(folder string) string {
	if folder == "." {
		return ""
	}

	return EncodePath(folder) + "/"
}

// scanFolderCover reads the three stored values. Its caller can decode the names when it needs to open the file.
func scanFolderCover(row scanner) (FolderCover, error) {
	var found FolderCover
	err := row.Scan(&found.Folder, &found.Name, &found.Tag)
	return found, err
}

// SaveFolderCovers reconciles the list of pictures in folders that were completely listed.
func (c *Catalog) SaveFolderCovers(ctx context.Context, sourceID string, folders []string, covers []FolderCover) error {
	return c.inTx(ctx, false, func(tx *sql.Tx) error {
		if err := requireID(ctx, tx, "sources", "source", sourceID); err != nil {
			return err
		}

		rows, err := tx.QueryContext(ctx, "SELECT folder, name, change_tag FROM folder_covers WHERE source_id = ?", sourceID)
		saved, err := readRows(rows, err, scanFolderCover)

		if err != nil {
			return err
		}

		before := make(map[string]FolderCover, len(saved))
		after := make(map[string]FolderCover, len(covers))

		for _, found := range saved {
			before[found.Folder] = found
		}

		for _, found := range covers {
			found.Folder, found.Name = savedFolder(found.Folder), EncodePath(found.Name)
			after[found.Folder] = found
		}

		for _, folder := range folders {
			key := savedFolder(folder)
			old, next := before[key], after[key]

			switch {
			case old == next:
				continue
			case next.Name == "":
				_, err = tx.ExecContext(ctx, "DELETE FROM folder_covers WHERE source_id = ? AND folder = ?", sourceID, key)
			default:
				_, err = tx.ExecContext(ctx, `INSERT INTO folder_covers (source_id, folder, name, change_tag)
					VALUES (?, ?, ?, ?) ON CONFLICT (source_id, folder) DO UPDATE SET
					name = excluded.name, change_tag = excluded.change_tag, read_version = NULL,
					cover_key = NULL, cover_palette = NULL, cover_thumbhash = NULL, cover_ratio = NULL`,
					sourceID, key, next.Name, next.Tag)
			}

			if err != nil {
				return err
			}
		}

		return nil
	})
}

// UnreadFolderCovers gives the images that a present book can use and this reader has yet to try.
func (c *Catalog) UnreadFolderCovers(ctx context.Context, sourceID string, version int) ([]FolderCover, error) {
	// CROSS JOIN tells SQLite to begin with the files and to look up one folder for each. The other way round, it would go through all files for each
	// folder: with 10,000 books in 10,000 folders that is 100 million times. DISTINCT, because many books of a folder give the same image.
	return readFor(ctx, c, "sources", "source", sourceID, `SELECT DISTINCT fc.folder, fc.name, fc.change_tag
		`+coverFiles+` JOIN books b ON b.id = e.book_id
		CROSS JOIN folder_covers fc ON fc.source_id = f.source_id AND fc.folder = `+coverFolder+`
		WHERE f.source_id = ? AND f.presence = 'PRESENT' AND b.cover_from IS NOT 'BOOK' AND `+coverUnlocked+`
			AND COALESCE(fc.read_version, 0) < ?
		ORDER BY fc.folder`, decodeFolderCover, version)
}

// decodeFolderCover gives the real names, including "." for the library folder.
func decodeFolderCover(row scanner) (FolderCover, error) {
	found, err := scanFolderCover(row)

	if err != nil {
		return FolderCover{}, err
	}

	if found.Folder == "" {
		found.Folder = "."
	}

	found.Folder, err = DecodePath(strings.TrimSuffix(found.Folder, "/"))

	if err != nil {
		return FolderCover{}, err
	}

	found.Name, err = DecodePath(found.Name)
	return found, err
}

// SaveFolderCover records the reader's result only if the image is still the one it opened.
func (c *Catalog) SaveFolderCover(ctx context.Context, sourceID string, found FolderCover, version int, cover Cover) error {
	return c.inTx(ctx, false, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE folder_covers
			SET read_version = ?, cover_key = ?, cover_palette = ?, cover_thumbhash = ?, cover_ratio = ?
			WHERE source_id = ? AND folder = ? AND name = ? AND change_tag = ?`,
			version, saveText(cover.Key), saveText(cover.Palette), saveText(cover.ThumbHash), coverRatio(cover),
			sourceID, savedFolder(found.Folder), EncodePath(found.Name), found.Tag)

		if err != nil {
			return err
		}

		count, err := result.RowsAffected()

		if err == nil && count == 0 {
			return ErrChanged
		}

		return err
	})
}

// ApplyFolderCovers sets one folder cover per book, using the first present file of this source.
func (c *Catalog) ApplyFolderCovers(ctx context.Context, sourceID string) error {
	return c.inTx(ctx, false, func(tx *sql.Tx) error {
		// A left join keeps the first file in the order even when its folder has no usable picture.
		_, err := tx.ExecContext(ctx, `WITH choices AS (
			SELECT e.book_id, fc.cover_key, fc.cover_palette, fc.cover_thumbhash, fc.cover_ratio,
				CASE WHEN fc.cover_key IS NOT NULL THEN 'FOLDER' END AS cover_from,
				row_number() OVER (PARTITION BY e.book_id ORDER BY ef.position, f.path) AS choice
			`+coverFiles+`
			JOIN books b ON b.id = e.book_id
			LEFT JOIN folder_covers fc ON fc.source_id = f.source_id AND fc.folder = `+coverFolder+`
				AND fc.cover_key IS NOT NULL
			WHERE f.source_id = ? AND f.presence = 'PRESENT'
				AND b.cover_from IS NOT 'BOOK' AND `+coverUnlocked+`
		)
		UPDATE books AS b SET cover_key = c.cover_key, cover_palette = c.cover_palette,
			cover_thumbhash = c.cover_thumbhash, cover_ratio = c.cover_ratio, cover_from = c.cover_from
		FROM choices c WHERE b.id = c.book_id AND c.choice = 1
			AND (b.cover_key IS NOT c.cover_key OR b.cover_palette IS NOT c.cover_palette
				OR b.cover_thumbhash IS NOT c.cover_thumbhash OR b.cover_ratio IS NOT c.cover_ratio
				OR b.cover_from IS NOT c.cover_from)`, sourceID)

		return err
	})
}

// ForgetCovers clears the descriptions of missing copies and queues the original pictures for reading again.
func (c *Catalog) ForgetCovers(ctx context.Context) error {
	return c.inTx(ctx, false, func(tx *sql.Tx) error {
		for _, query := range []string{
			`UPDATE files SET read_version = NULL WHERE id IN (SELECT f.id ` + coverFiles +
				` JOIN books b ON b.id = e.book_id WHERE b.cover_from = 'BOOK')`,
			`UPDATE folder_covers SET read_version = NULL, cover_key = NULL, cover_palette = NULL, cover_thumbhash = NULL, cover_ratio = NULL`,
			`UPDATE books SET cover_key = NULL, cover_palette = NULL, cover_thumbhash = NULL, cover_ratio = NULL, cover_from = NULL`,
		} {
			if _, err := tx.ExecContext(ctx, query); err != nil {
				return err
			}
		}

		return nil
	})
}
