package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path"
)

// This file follows a file that people renamed or moved. Almagest itself never renames a file. It notices that the same bytes are now at
// another path, and keeps the book, the reading places and the history.

// ErrChanged says that a file was replaced while its fingerprint was calculated. The fingerprint belongs to the old content.
var ErrChanged = errors.New("the file changed in the meantime")

// moveFile is the file at the new path, with the values as the database has them. savedPath is still encoded.
type moveFile struct {
	id, sourceID, libraryID, savedPath, tag, format, presence, lastSeen string
	size                                                                int64
	quickHash                                                           string
	mtime, edition                                                      sql.NullString
}

// SaveHash saves the fingerprint of a file. tag is the change tag that the file had when its bytes were read.
//
// When another file of the library has the same fingerprint and is gone, the file was renamed. Only one of the two rows stays, and
// SaveHash returns its id. It can be another one than fileID.
func (c *Catalog) SaveHash(ctx context.Context, fileID, tag, sha256, koreaderHash string) (id string, err error) {
	id = fileID
	err = c.inTx(ctx, false, func(tx *sql.Tx) error {
		n, err := readMoveFile(ctx, tx, fileID)

		if err != nil {
			return err
		}

		if n.tag != tag {
			return ErrChanged
		}

		if !validSHA256(sha256) {
			return errors.New("sha256 must have 64 lowercase hexadecimal characters")
		}

		_, err = tx.ExecContext(ctx, "UPDATE files SET sha256 = ?, koreader_hash = ? WHERE id = ?", sha256, saveText(koreaderHash), fileID)

		if err != nil {
			return err
		}

		if n.presence != "PRESENT" {
			return nil
		}

		old, err := findMoveFile(ctx, tx, n, sha256)

		if err != nil {
			return err
		}

		if old == nil {
			return nil
		}

		if n.edition.Valid && !old.edition.Valid {
			// Nobody ever put the old file into a book, so nothing hangs on its row. The new row may be in use already:
			// a reading place in an audiobook holds the id of the file.
			var folder sql.NullString

			if err := tx.QueryRowContext(ctx, "DELETE FROM files WHERE id = ? RETURNING folder_id", old.id).Scan(&folder); err != nil {
				return err
			}

			if folder.Valid {
				return tidyFolderListing(ctx, tx, folder.String)
			}

			return nil
		}

		free, err := freeEdition(ctx, tx, n, *old)

		if err != nil || !free {
			return err
		}

		if err := moveFileTo(ctx, tx, n, old.id, koreaderHash); err != nil {
			return err
		}

		id = old.id

		return nil
	})

	if err != nil {
		return "", err
	}

	return id, nil
}

// FollowLost looks for a file that a scan did not find. When a file with the same content appeared in the library since then, the lost row goes to that
// place, with its book and every reading place. to is the row that was there before.
//
// A copy that was there before the file was lost does not count. Somebody may have the same books on two drives, and when one of them has trouble, no book
// may wander to the other one. When somebody uses the book at the new place, nothing moves either: the reading of two people is never mixed.
// alsoLost are files that the catalog still calls present although the scan did not find them.
func (c *Catalog) FollowLost(ctx context.Context, lostID string, alsoLost []string) (to File, moved bool, err error) {
	err = c.inTx(ctx, false, func(tx *sql.Tx) error {
		lost, err := readMoveFile(ctx, tx, lostID)

		if err != nil {
			return err
		}

		// Without a book, there is nothing to save. A file without a fingerprint is not equal to any other: its value is NULL, and in SQL nothing equals NULL.
		if !lost.edition.Valid {
			return nil
		}

		// json_each makes a small table from the text ["A","B"], with one row for A and one for B. nil becomes "null", which has no id in it.
		excluded, err := json.Marshal(alsoLost)

		if err != nil {
			return err
		}

		best, err := bestMoveFile(ctx, tx, lost, sameQuickContent+`
			AND f.presence = 'PRESENT'
			AND f.first_seen_at > ?
			AND NOT EXISTS (SELECT 1 FROM json_each(?) WHERE value = f.id)`,
			lost.quickHash, lost.size, lost.format, lost.lastSeen, string(excluded))

		if err != nil || best == nil {
			return err
		}

		candidate, err := readMoveFile(ctx, tx, best.id)

		if err != nil {
			return err
		}

		to, err = scanFile(tx.QueryRowContext(ctx, "SELECT "+fileColumns+" FROM files f WHERE f.id = ?", best.id))

		if err != nil {
			return err
		}

		free, err := freeEdition(ctx, tx, candidate, moveCandidate{id: lost.id, edition: lost.edition})

		if err != nil || !free {
			return err
		}

		if err := moveFileTo(ctx, tx, candidate, lost.id, ""); err != nil {
			return err
		}

		// The title may come from the old file name. Without a version, the file is opened again, and the title follows the new name.
		_, err = tx.ExecContext(ctx, "UPDATE files SET read_version = NULL WHERE id = ?", lost.id)
		moved = err == nil

		return err
	})

	if err != nil || !moved {
		return File{}, false, err
	}

	return to, true, nil
}

// SaveQuickHash saves the fingerprint of a file that was opened only to compare it.
func (c *Catalog) SaveQuickHash(ctx context.Context, fileID, tag, hash string) error {
	return c.inTx(ctx, false, func(tx *sql.Tx) error {
		var savedTag string
		err := tx.QueryRowContext(ctx, "SELECT change_tag FROM files WHERE id = ?", fileID).Scan(&savedTag)

		if err != nil {
			return mustExist(err, "file", fileID)
		}

		if savedTag != tag {
			return ErrChanged
		}

		_, err = tx.ExecContext(ctx, "UPDATE files SET quick_hash = ? WHERE id = ?", saveText(hash), fileID)

		return err
	})
}

func validSHA256(hash string) bool {
	if len(hash) != 64 {
		return false
	}

	// "a" and "3" are allowed. "A" and "g" are outside both ranges.
	for _, digit := range hash {
		if (digit < '0' || digit > '9') && (digit < 'a' || digit > 'f') {
			return false
		}
	}

	return true
}

func readMoveFile(ctx context.Context, tx *sql.Tx, id string) (moveFile, error) {
	n := moveFile{id: id}
	// The left join gives a NULL edition for a file that has no book yet.
	err := tx.QueryRowContext(ctx, `SELECT f.source_id, s.library_id, f.path, f.size, f.mtime,
		f.change_tag, f.format, f.presence, f.last_seen_at, ef.edition_id, COALESCE(f.quick_hash, '')
		FROM files f JOIN sources s ON s.id = f.source_id LEFT JOIN edition_files ef ON ef.file_id = f.id
		WHERE f.id = ?`, id).Scan(&n.sourceID, &n.libraryID, &n.savedPath, &n.size, &n.mtime,
		&n.tag, &n.format, &n.presence, &n.lastSeen, &n.edition, &n.quickHash)

	return n, mustExist(err, "file", id)
}

// moveCandidate is another file with the same fingerprint.
type moveCandidate struct {
	id, sourceID, path string
	edition            sql.NullString
}

// findMoveFile gives the file that was most likely renamed, or nil. Many silent parts of an audiobook can have the same bytes.
func findMoveFile(ctx context.Context, tx *sql.Tx, n moveFile, sha256 string) (*moveCandidate, error) {
	return bestMoveFile(ctx, tx, n, "f.sha256 = ? AND f.presence IN ('ABSENT_ONCE', 'MISSING')", sha256)
}

// sameQuickContent is the condition for "the same content" as long as nobody knows the SHA-256.
const sameQuickContent = "f.quick_hash = ? AND f.size = ? AND f.format = ?"

// bestMoveFile gives the best fitting file in the library of n, or nil. conditions is a fixed text from our own code, never input, and args are its values.
func bestMoveFile(ctx context.Context, tx *sql.Tx, n moveFile, conditions string, args ...any) (*moveCandidate, error) {
	name, err := DecodePath(n.savedPath)

	if err != nil {
		return nil, err
	}

	rows, err := tx.QueryContext(ctx, `SELECT f.id, f.source_id, f.path, ef.edition_id
		FROM files f JOIN sources s ON s.id = f.source_id LEFT JOIN edition_files ef ON ef.file_id = f.id
		WHERE s.library_id = ? AND f.id <> ? AND `+conditions,
		append([]any{n.libraryID, n.id}, args...)...)
	candidates, err := readRows(rows, err, readMoveCandidate)

	if err != nil {
		return nil, err
	}

	base := path.Base(name)
	var best *moveCandidate

	for i := range candidates {
		candidate := &candidates[i]

		if best == nil || betterMoveFile(*candidate, *best, base, n.sourceID) {
			best = candidate
		}
	}

	return best, nil
}

func readMoveCandidate(row scanner) (moveCandidate, error) {
	var candidate moveCandidate
	var savedPath string

	if err := row.Scan(&candidate.id, &candidate.sourceID, &savedPath, &candidate.edition); err != nil {
		return moveCandidate{}, err
	}

	// "caf\xE9.epub" is compared using the real byte E9 in its name.
	name, err := DecodePath(savedPath)
	candidate.path = name

	return candidate, err
}

// betterMoveFile compares two candidates: first the name, then the source, then the path.
func betterMoveFile(a, b moveCandidate, base, sourceID string) bool {
	// "old/Dune.epub" beats "old/Copy.epub" for a new file "new/Dune.epub".
	aName, bName := path.Base(a.path) == base, path.Base(b.path) == base

	if aName != bName {
		return aName
	}

	aSource, bSource := a.sourceID == sourceID, b.sourceID == sourceID

	if aSource != bSource {
		return aSource
	}

	// Two sources can have the same "old/Dune.epub". The id breaks that tie.
	if a.path == b.path {
		return a.id < b.id
	}

	return a.path < b.path
}

// freeEdition tells whether the new row can go away. If a scan already made a book for it that nobody uses, that book is removed.
func freeEdition(ctx context.Context, tx *sql.Tx, n moveFile, old moveCandidate) (bool, error) {
	if !n.edition.Valid {
		return true, nil
	}

	if n.edition == old.edition {
		// Two copies of one part. instr looks for the id of the new row inside the saved places. It gives 0 when it is not there.
		var used bool
		err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM progress WHERE edition_id = ? AND instr(locator, ?) > 0)",
			n.edition.String, n.id).Scan(&used)
		return !used, err
	}

	return removeUnusedEdition(ctx, tx, n)
}

// removeUnusedEdition removes the edition of the new row, and its book when it has no other edition. It gives false and changes nothing
// when somebody uses them: the work of two people is never mixed by a program.
func removeUnusedEdition(ctx context.Context, tx *sql.Tx, n moveFile) (bool, error) {
	var bookID string
	var protected bool
	err := tx.QueryRowContext(ctx, `SELECT b.id,
		EXISTS (SELECT 1 FROM edition_files WHERE edition_id = e.id AND file_id <> ?)
		OR EXISTS (SELECT 1 FROM progress WHERE edition_id = e.id)
		OR EXISTS (SELECT 1 FROM book_state WHERE book_id = b.id)
		OR b.locked_fields <> '' OR b.hidden_at IS NOT NULL
		FROM editions e JOIN books b ON b.id = e.book_id WHERE e.id = ?`, n.id, n.edition.String).Scan(&bookID, &protected)

	if err != nil || protected {
		return false, err
	}

	// Deleting the edition also removes its link to N.
	if _, err := tx.ExecContext(ctx, "DELETE FROM editions WHERE id = ?", n.edition.String); err != nil {
		return false, err
	}

	// With a PDF edition left, the book stays.
	_, err = tx.ExecContext(ctx, `DELETE FROM books WHERE id = ?
		AND NOT EXISTS (SELECT 1 FROM editions WHERE book_id = books.id)`, bookID)

	return err == nil, err
}

// moveFileTo puts the old row at the new path. Its id, chapters, length and place in the book stay.
func moveFileTo(ctx context.Context, tx *sql.Tx, n moveFile, oldID, koreaderHash string) error {
	var oldFolder, previous sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT f.folder_id,
		(SELECT chosen.folder_id FROM files chosen WHERE chosen.id = `+bookFileID+`)
		FROM files f LEFT JOIN edition_files ef ON ef.file_id = f.id LEFT JOIN editions e ON e.id = ef.edition_id
		LEFT JOIN books b ON b.id = e.book_id WHERE f.id = ?`, oldID).Scan(&oldFolder, &previous)

	if err != nil {
		return err
	}

	folder, err := fileFolder(ctx, tx, n.sourceID, n.savedPath)

	if err != nil {
		return err
	}

	// Two rows cannot have the same source and path, so the new row goes first.
	if _, err := tx.ExecContext(ctx, "DELETE FROM files WHERE id = ?", n.id); err != nil {
		return err
	}

	// COALESCE gives the first value that is not NULL. Without a new KOReader fingerprint, the old one stays.
	result, err := tx.ExecContext(ctx, `UPDATE files SET source_id = ?, path = ?, size = ?, mtime = ?,
		change_tag = ?, format = ?, koreader_hash = COALESCE(?, koreader_hash), last_seen_at = ?,
		presence = 'PRESENT', folder_id = ? WHERE id = ?`, n.sourceID, n.savedPath, n.size, n.mtime, n.tag, n.format,
		saveText(koreaderHash), n.lastSeen, folder, oldID)

	if err := mustAffect(result, err, "file", oldID); err != nil {
		return err
	}

	if err := tidyLinkedFile(ctx, tx, oldID); err != nil {
		return err
	}

	if previous.Valid && previous != folder && previous != oldFolder {
		if err := tidyFolder(ctx, tx, previous.String); err != nil {
			return err
		}
	}

	if oldFolder.Valid && oldFolder != folder {
		if err := tidyFolderListing(ctx, tx, oldFolder.String); err != nil {
			return err
		}
	}

	if folder.Valid {
		return tidyFolderListing(ctx, tx, folder.String)
	}

	return nil
}
