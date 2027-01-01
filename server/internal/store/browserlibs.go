package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/7DedSins/Almagest/server/internal/format"
)

// ValidName is the rule for names that people give, such as "Novels" or "Galaxy S23": 1 to 100 characters. What cannot be seen, for example a line end or
// a sign without width, could hide in a list, so it is refused.
func ValidName(name string) bool {
	return validText(name, 100)
}

// validText is true for a text with 1 to most characters that can all be seen. A line break, or a sign that turns the direction of writing, is not one.
func validText(text string, most int) bool {
	invisible := strings.ContainsFunc(text, func(char rune) bool { return !unicode.IsPrint(char) })

	return !invisible && strings.TrimSpace(text) != "" && utf8.RuneCountInString(text) <= most
}

// FolderSettings is the JSON in sources.settings for a folder that was added in the browser, for example {"root":"/library/cloud","slow":true,"type":"fuse.rclone"}.
type FolderSettings struct {
	Root      string `json:"root"`
	Slow      bool   `json:"slow,omitempty"`      // A cloud or network drive.
	Type      string `json:"type,omitempty"`      // The kind of storage that must be there. "" accepts every kind.
	TextFiles bool   `json:"textFiles,omitempty"` // Also list .txt, .md and .html.
}

// BrowserLibrary is a library that was made in the browser. It has one folder.
type BrowserLibrary struct {
	Library
	SourceID string
	Folder   FolderSettings
}

// AddBrowserLibrary saves a new library with its folder. When a removed library of the same kind had exactly this folder, that one comes back instead, with its
// ids, its books and everybody's places in them.
func (c *Catalog) AddBrowserLibrary(ctx context.Context, name string, kind format.Kind, folder FolderSettings) (BrowserLibrary, error) {
	settings, err := json.Marshal(folder)

	if err != nil {
		return BrowserLibrary{}, err
	}

	b := BrowserLibrary{Folder: folder}
	b.Name, b.Kind, b.ManagedBy, b.SortBy = name, kind, "BROWSER", "FOLDERS"
	err = c.inTx(ctx, false, func(tx *sql.Tx) error {
		// ->> takes one value out of a JSON text, here the root. A library from the file with several folders does not count: only a part of it would come back.
		err := tx.QueryRowContext(ctx, `SELECT l.id, l.created_at, s.id, l.sort_by FROM libraries l JOIN sources s ON s.library_id = l.id
			WHERE l.kind = ? AND l.removed_at IS NOT NULL AND s.settings ->> 'root' = ?
			AND (SELECT COUNT(*) FROM sources WHERE library_id = l.id) = 1
			ORDER BY l.removed_at DESC LIMIT 1`, kind, folder.Root).Scan(&b.ID, (*catalogTime)(&b.CreatedAt), &b.SourceID, &b.SortBy)

		if err == nil {
			_, err := tx.ExecContext(ctx, `UPDATE libraries SET name = ?, managed_by = 'BROWSER', removed_at = NULL WHERE id = ?`, name, b.ID)

			if err != nil {
				return err
			}

			_, err = tx.ExecContext(ctx, "UPDATE sources SET display_name = ?, settings = ? WHERE id = ?", folder.Root, string(settings), b.SourceID)

			return err
		}

		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		b.ID, b.SourceID, b.CreatedAt = rand.Text(), rand.Text(), time.Now().UTC().Truncate(time.Millisecond)
		_, err = tx.ExecContext(ctx, "INSERT INTO libraries (id, name, kind, created_at, managed_by) VALUES (?, ?, ?, ?, 'BROWSER')",
			b.ID, name, kind, saveTime(b.CreatedAt))

		if err != nil {
			return err
		}

		_, err = tx.ExecContext(ctx, `INSERT INTO sources (id, library_id, driver, display_name, settings, state)
			VALUES (?, ?, 'fs', ?, ?, 'NEVER_SCANNED')`, b.SourceID, b.ID, folder.Root, string(settings))

		return err
	})

	if err != nil {
		return BrowserLibrary{}, err
	}

	return b, nil
}

// BrowserLibraries gives the libraries that were made in the browser and not removed.
func (c *Catalog) BrowserLibraries(ctx context.Context) ([]BrowserLibrary, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT l.id, l.name, l.kind, l.created_at, l.managed_by, l.sort_by, s.id, s.settings
		FROM libraries l JOIN sources s ON s.library_id = l.id
		WHERE l.managed_by = 'BROWSER' AND l.removed_at IS NULL ORDER BY l.name, l.id`)

	return readRows(rows, err, func(row scanner) (BrowserLibrary, error) {
		var b BrowserLibrary
		var settings string

		if err := row.Scan(&b.ID, &b.Name, &b.Kind, (*catalogTime)(&b.CreatedAt), &b.ManagedBy, &b.SortBy, &b.SourceID, &settings); err != nil {
			return BrowserLibrary{}, err
		}

		return b, json.Unmarshal([]byte(settings), &b.Folder)
	})
}

// RenameLibrary gives a library another name.
func (c *Catalog) RenameLibrary(ctx context.Context, id, name string) error {
	result, err := c.db.ExecContext(ctx, "UPDATE libraries SET name = ? WHERE id = ? AND removed_at IS NULL", name, id)

	return mustAffect(result, err, "library", id)
}

// UpdateBrowserLibrary applies the supplied fields. A sort change finishes its tidy batches in this request.
func (c *Catalog) UpdateBrowserLibrary(ctx context.Context, id string, name, sortBy *string) error {
	err := c.inTx(ctx, false, func(tx *sql.Tx) error {
		var previous string
		err := tx.QueryRowContext(ctx, `SELECT sort_by FROM libraries
				WHERE id = ? AND managed_by = 'BROWSER' AND removed_at IS NULL`, id).Scan(&previous)

		if err != nil {
			return mustExist(err, "library", id)
		}

		sorting := previous

		if sortBy != nil {
			sorting = strings.ToUpper(*sortBy)
		}

		if _, err := tx.ExecContext(ctx, "UPDATE libraries SET name = COALESCE(?, name), sort_by = ? WHERE id = ?",
			name, sorting, id); err != nil {
			return err
		}

		if sorting != previous {
			return markSortChange(ctx, tx, id, sorting)
		}

		return nil
	})

	if err != nil {
		return err
	}

	return c.finishSortChange(ctx, id)
}

// RemoveLibrary hides a library. It deletes nothing.
func (c *Catalog) RemoveLibrary(ctx context.Context, id string, at time.Time) error {
	result, err := c.db.ExecContext(ctx, "UPDATE libraries SET removed_at = ? WHERE id = ? AND removed_at IS NULL", saveTime(at), id)

	return mustAffect(result, err, "library", id)
}
