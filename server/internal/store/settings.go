package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/7DedSins/Almagest/server/internal/format"
)

// LibrarySetting is a library as the settings file describes it.
type LibrarySetting struct {
	ID, Name string
	Kind     format.Kind
	Sources  []SourceSetting
}

// SourceSetting is one folder of a library, for example ID "listening/cloud" and Path "/library/pikpak/Audio".
type SourceSetting struct {
	ID, Path string
}

// ApplySettings brings the libraries from the settings file into the catalog, all of them or none. It adds and updates. A library that is not
// in the list any more stays as it is: a line that somebody deleted by mistake must not cost books or reading places.
func (c *Catalog) ApplySettings(ctx context.Context, libraries []LibrarySetting) error {
	return c.inTx(ctx, false, func(tx *sql.Tx) error {
		for _, library := range libraries {
			if err := applyLibrarySetting(ctx, tx, library); err != nil {
				return err
			}

			for _, source := range library.Sources {
				if err := applySourceSetting(ctx, tx, library.ID, source); err != nil {
					return err
				}
			}
		}

		return nil
	})
}

func applyLibrarySetting(ctx context.Context, tx *sql.Tx, library LibrarySetting) error {
	if library.ID == "" || library.Name == "" || (library.Kind != format.Ebook && library.Kind != format.Audiobook) {
		return errors.New("a library needs an id, a name and kind EBOOK or AUDIOBOOK")
	}

	var oldKind format.Kind
	err := tx.QueryRowContext(ctx, "SELECT kind FROM libraries WHERE id = ?", library.ID).Scan(&oldKind)

	if err == sql.ErrNoRows {
		_, err := tx.ExecContext(ctx, "INSERT INTO libraries (id, name, kind, created_at) VALUES (?, ?, ?, ?)",
			library.ID, library.Name, library.Kind, saveTime(time.Now()))

		return err
	}

	if err != nil {
		return err
	}

	if oldKind != library.Kind {
		var hasFiles bool
		// An ebook library with ebooks cannot become an audiobook library. Without files, a wrong word can still be repaired.
		// A file counts also when it is MISSING.
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM files JOIN sources ON sources.id = files.source_id WHERE sources.library_id = ?
		)`, library.ID).Scan(&hasFiles)

		if err != nil {
			return err
		}

		if hasFiles {
			return fmt.Errorf("library %q already has files, so its kind cannot change", library.ID)
		}
	}

	_, err = tx.ExecContext(ctx, "UPDATE libraries SET name = ?, kind = ?, managed_by = 'FILE', removed_at = NULL WHERE id = ?", library.Name, library.Kind, library.ID)

	return err
}

func applySourceSetting(ctx context.Context, tx *sql.Tx, libraryID string, source SourceSetting) error {
	if source.ID == "" || source.Path == "" {
		return errors.New("a folder needs an id and a path")
	}

	// A path such as /library/Novels becomes {"root":"/library/Novels"}.
	settings, err := json.Marshal(map[string]string{"root": source.Path})

	if err != nil {
		return err
	}

	// owner is the library that has this folder now. Only the path and the name can change. The files and the state hang on the id and stay.
	var owner string
	err = tx.QueryRowContext(ctx, "SELECT library_id FROM sources WHERE id = ?", source.ID).Scan(&owner)

	switch {
	case err == sql.ErrNoRows:
		// Convert JSON bytes to string so SQLite saves TEXT in the settings column.
		_, err = tx.ExecContext(ctx, `INSERT INTO sources (id, library_id, driver, display_name, settings, state)
			VALUES (?, ?, 'fs', ?, ?, 'NEVER_SCANNED')`, source.ID, libraryID, source.Path, string(settings))
	case err != nil:
		return err
	case owner != libraryID:
		return fmt.Errorf("folder %q already belongs to library %q", source.ID, owner)
	default:
		_, err = tx.ExecContext(ctx, "UPDATE sources SET display_name = ?, settings = ? WHERE id = ?",
			source.Path, string(settings), source.ID)
	}

	return err
}
