package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// Found is the books, authors and series that match a reader's search.
type Found struct {
	Books           []Summary
	Authors, Series []Group
}

// saveSearch brings the text for the search up to date with the saved book. It reads the book again, so a field that the owner locked is right too.
func saveSearch(ctx context.Context, tx *sql.Tx, bookID string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO search_docs(kind, item_id, title, subtitle, people, series)
		SELECT 'BOOK', b.id, b.title, COALESCE(b.subtitle, ''),
			COALESCE((SELECT group_concat(name, ' ') FROM (
				SELECT p.name FROM book_people bp JOIN people p ON p.id = bp.person_id
				WHERE bp.book_id = b.id ORDER BY bp.position, bp.rowid)), ''),
			COALESCE((SELECT group_concat(name, ' ') FROM (
				SELECT s.name FROM book_series bs JOIN series s ON s.id = bs.series_id
				WHERE bs.book_id = b.id ORDER BY bs.rowid)), '')
		FROM books b WHERE b.id = ?
		ON CONFLICT (kind, item_id) DO UPDATE SET title = excluded.title, subtitle = excluded.subtitle,
			people = excluded.people, series = excluded.series
		WHERE search_docs.title <> excluded.title OR search_docs.subtitle <> excluded.subtitle
			OR search_docs.people <> excluded.people OR search_docs.series <> excluded.series`, bookID)
	return err
}

// searchTerms splits what somebody typed. "her dun" becomes the FTS5 question "her"* AND "dun"*, which finds the beginnings of words. In quotation marks,
// words such as OR and signs such as * are ordinary text. Languages without spaces between words, for example Japanese, need another way: parts holds their words, and they
// may stand anywhere.
func searchTerms(text string) (fts string, parts []string) {
	var quoted []string

	for _, word := range strings.FieldsFunc(text, func(r rune) bool { return r == 0 || unicode.IsSpace(r) }) {
		var hasWord, literal bool

		for _, r := range word {
			hasWord = hasWord || unicode.IsLetter(r) || unicode.IsDigit(r)
			literal = literal || unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana,
				unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
		}

		if !hasWord {
			continue
		}

		if literal {
			parts = append(parts, word)
		} else {
			quoted = append(quoted, `"`+strings.ReplaceAll(word, `"`, `""`)+`"*`)
		}

		// Nobody types more on purpose, and each word costs time.
		if len(quoted)+len(parts) == 20 {
			break
		}
	}

	return strings.Join(quoted, " AND "), parts
}

// Search finds up to limit items of each kind, using the same catalog state for all three lists.
func (c *Catalog) Search(ctx context.Context, text, libraryID string, limit int) (found Found, err error) {
	if limit < 1 {
		return Found{}, errors.New("a search limit must be at least 1")
	}

	fts, parts := searchTerms(text)
	found = Found{Books: []Summary{}, Authors: []Group{}, Series: []Group{}}
	err = c.inTx(ctx, true, func(tx *sql.Tx) error {
		if libraryID != "" {
			if err := requireID(ctx, tx, "libraries", "library", libraryID); err != nil {
				return err
			}
		}

		if fts == "" && len(parts) == 0 {
			return nil
		}

		join := " JOIN search_docs d ON d.kind = ? AND d.item_id = "
		where := ""
		var words []any

		if fts != "" {
			where += " AND book_search MATCH ?"
			words = append(words, fts)
		}

		for _, word := range parts {
			where += ` AND (instr(lower(d.title), lower(?)) > 0 OR instr(lower(d.subtitle), lower(?)) > 0
				OR instr(lower(d.people), lower(?)) > 0 OR instr(lower(d.series), lower(?)) > 0)`
			words = append(words, word, word, word, word)
		}

		match := ""
		order := titleOrder

		if fts != "" {
			match = " JOIN book_search ON book_search.rowid = d.id"
			// bm25 gives the best match the smallest number. A word in the title counts 10, one in the subtitle 4, and one in a name 5.
			order = "bm25(book_search, 10, 4, 5, 5), " + order
		}

		bookWhere := " WHERE " + visibleBook + where
		args := append([]any{"BOOK"}, words...)

		if libraryID != "" {
			bookWhere += " AND b.library_id = ?"
			args = append(args, libraryID)
		}

		rows, err := tx.QueryContext(ctx, "SELECT "+summaryColumns+" FROM books b"+join+"b.id"+match+bookWhere+
			" ORDER BY "+order+" LIMIT ?", append(args, limit)...)
		found.Books, err = readRows(rows, err, scanSummary)

		if err != nil {
			return err
		}

		if err := fillSummaries(ctx, tx, found.Books); err != nil {
			return err
		}

		for _, group := range []struct {
			kind groupKind
			dest *[]Group
		}{
			{authorGroup, &found.Authors},
			{seriesGroup, &found.Series},
		} {
			var args []any

			if libraryID != "" {
				args = append(args, libraryID)
			}

			args = append(args, group.kind.kind)

			if libraryID != "" {
				args = append(args, libraryID)
			}

			args = append(args, words...)
			linked := groupBooks(group.kind, libraryID)
			rows, err := tx.QueryContext(ctx, "SELECT g.id, g.name, (SELECT count(*)"+linked+") FROM "+
				group.kind.table+" g"+join+"g.id"+match+" WHERE EXISTS (SELECT 1"+linked+")"+where+
				" ORDER BY g.name COLLATE NOCASE, g.id LIMIT ?", append(args, limit)...)
			*group.dest, err = readRows(rows, err, scanGroup)

			if err != nil {
				return err
			}
		}

		return nil
	})

	// An error of SQLite can repeat the words that somebody searched for, and errors go to the log. Its number is enough to find the reason.
	var sqliteErr interface{ Code() int }

	if errors.As(err, &sqliteErr) {
		return Found{}, fmt.Errorf("the search failed with SQLite error %d", sqliteErr.Code())
	}

	return found, err
}
