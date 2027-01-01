package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
)

// problemKinds is also the order in which the page shows them. problemReasons has the sentence for each, at the same place in the list.
var problemKinds = []string{"damaged", "locked", "too-large", "unsupported", "waiting", "missing", "no-cover", "no-author"}
var problemReasons = []string{
	"The file could not be read.",
	"The book is locked.",
	"The book or one of its parts is too large.",
	"Almagest cannot read the way this file was packed.",
	"The file is waiting to be read.",
	"The file is missing from its folder.",
	"The book has no saved cover.",
	"The book has no saved author.",
}

type ProblemBook struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type CatalogProblem struct {
	ID     string       `json:"id"`
	Kind   string       `json:"kind"`
	Book   *ProblemBook `json:"book"`
	Format string       `json:"format"`
	Path   string       `json:"path"`
	Reason string       `json:"reason"`
}

type ProblemsPage struct {
	Counts map[string]int   `json:"counts"`
	Items  []CatalogProblem `json:"items"`
	Next   *string          `json:"next"`
}

// ?1 maps saved error prefixes to kinds. ?2 is the reader map from CountUnread.
// ?3 lists the kinds in display order. Its array indices are the sort ranks.
// In a saved error such as part "heading": protected, the kind starts after the quoted part.
// Remove escaped backslashes and escaped quotes before looking for the end of that part.
const problemRows = `
WITH files_here AS (
		SELECT f.* FROM files f JOIN sources s ON s.id = f.source_id
		JOIN libraries l ON l.id = s.library_id AND l.removed_at IS NULL
), book_rows AS (
		SELECT b.id, b.title, b.cover_key,
			NOT EXISTS (SELECT 1 FROM book_people bp WHERE bp.book_id = b.id AND bp.role = 'author') AS no_author,
			(SELECT f.id FROM editions e JOIN edition_files ef ON ef.edition_id = e.id
				JOIN files f ON f.id = ef.file_id WHERE e.book_id = b.id ORDER BY f.path, f.id LIMIT 1) AS file_id
		FROM books b WHERE ` + visibleBook + `
), file_errors AS (
		SELECT id, CASE WHEN substr(meta_error, 1, 6) = 'part "'
			THEN replace(replace(meta_error, '\\', ''), '\"', '')
			ELSE meta_error END AS saved
		FROM files_here WHERE COALESCE(meta_error, '') <> ''
), file_kinds AS (
		SELECT f.id, COALESCE((SELECT value FROM json_each(?1)
			WHERE substr(f.saved, CASE WHEN substr(f.saved, 1, 6) = 'part "' THEN instr(f.saved, '": ') + 3 ELSE 1 END, length(key)) = key
			LIMIT 1), 'damaged') AS kind FROM file_errors f UNION ALL
		SELECT f.id, 'waiting' FROM files_here f` + unreadJoin + unreadWhere + `
		UNION ALL
		SELECT id, 'missing' FROM files_here WHERE presence = 'MISSING'
), book_kinds AS (
		SELECT id, title, file_id, 'no-cover' AS kind FROM book_rows WHERE COALESCE(cover_key, '') = ''
		UNION ALL
		SELECT id, title, file_id, 'no-author' FROM book_rows WHERE no_author
), problems AS (
		SELECT fk.id, fk.kind, f.path, f.format, b.id AS book_id, b.title
		FROM file_kinds fk JOIN files f ON f.id = fk.id
		LEFT JOIN edition_files ef ON ef.file_id = f.id
		LEFT JOIN editions e ON e.id = ef.edition_id
		LEFT JOIN books b ON b.id = e.book_id AND ` + visibleBook + `
		UNION ALL
		SELECT bk.id, bk.kind, COALESCE(f.path, ''), COALESCE(f.format, ''), bk.id, bk.title
		FROM book_kinds bk LEFT JOIN files f ON f.id = bk.file_id
), ordered AS (
		SELECT p.*, kinds.key AS rank FROM problems p JOIN json_each(?3) kinds ON kinds.value = p.kind
) `

// Problems gives one page of problems and the numbers of all kinds. kind "" means all. after is for example "locked:abc", so no name or path is in an address.
func (c *Catalog) Problems(ctx context.Context, versions map[string]int, kind, after string, limit int) (ProblemsPage, error) {
	page := ProblemsPage{Counts: make(map[string]int), Items: make([]CatalogProblem, 0)}

	if kind != "" && !slices.Contains(problemKinds, kind) {
		return page, ErrOrder
	}

	cursorKind, cursorID, valid := strings.Cut(after, ":")

	if after != "" && (!valid || cursorID == "" || !slices.Contains(problemKinds, cursorKind) || (kind != "" && kind != cursorKind)) {
		return page, ErrCursor
	}

	prefixes, _ := json.Marshal(bookfile.MetadataProblemPrefixes())
	readers, _ := json.Marshal(versions)
	kinds, _ := json.Marshal(problemKinds)
	err := c.inTx(ctx, true, func(tx *sql.Tx) error {
		counts, err := tx.QueryContext(ctx, problemRows+"SELECT kind, COUNT(*) FROM ordered GROUP BY kind", string(prefixes), string(readers), string(kinds))

		if err != nil {
			return err
		}

		defer counts.Close()

		for counts.Next() {
			var name string
			var count int

			if err := counts.Scan(&name, &count); err != nil {
				return err
			}

			page.Counts[name] = count
		}

		if err := counts.Err(); err != nil {
			return err
		}

		// The path for sorting stays in SQLite. Only kind and id go into the cursor.
		var cursorPath string
		rank := -1

		if after != "" {
			err := tx.QueryRowContext(ctx, problemRows+"SELECT rank, path FROM ordered WHERE kind = ?4 AND id = ?5",
				string(prefixes), string(readers), string(kinds), cursorKind, cursorID).Scan(&rank, &cursorPath)

			if errors.Is(err, sql.ErrNoRows) {
				return ErrCursor
			}

			if err != nil {
				return err
			}
		}

		rows, err := tx.QueryContext(ctx, problemRows+`
				SELECT id, kind, path, format, book_id, title FROM ordered
				WHERE (?4 = '' OR kind = ?4) AND (rank, path, id) > (?5, ?6, ?7)
				ORDER BY rank, path, id LIMIT ?8`, string(prefixes), string(readers), string(kinds), kind, rank, cursorPath, cursorID, limit+1)

		if err != nil {
			return err
		}

		defer rows.Close()

		for rows.Next() {
			if len(page.Items) == limit {
				last := page.Items[limit-1]
				next := last.Kind + ":" + last.ID
				page.Next = &next
				break
			}

			var item CatalogProblem
			var bookID, title sql.NullString

			if err := rows.Scan(&item.ID, &item.Kind, &item.Path, &item.Format, &bookID, &title); err != nil {
				return err
			}

			if bookID.Valid {
				item.Book = &ProblemBook{ID: bookID.String, Title: title.String}
			}

			item.Reason = problemReasons[slices.Index(problemKinds, item.Kind)]
			page.Items = append(page.Items, item)
		}

		return rows.Err()
	})

	return page, err
}
