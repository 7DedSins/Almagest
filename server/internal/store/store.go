package store

import (
	"database/sql"
	"embed"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Packed into the binary at compile time.
// The //go:embed line stays in the comment group directly above the variable.
//
//go:embed migrations/*.sql
var files embed.FS

func Migrate(db *sql.DB, path string) ([]string, error) {
	// VACUUM INTO refuses to run while a second connection holds the database.
	db.SetMaxOpenConns(1)

	// The runner's own memory of which filenames have been applied. Not a book table.
	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)"); err != nil {
		return nil, err
	}

	// entries is the packed directory listing. Today it holds one file, 0000_empty.sql.
	entries, err := files.ReadDir("migrations")

	if err != nil {
		return nil, err
	}

	// names starts empty. The loop appends filenames, so it becomes []string{"0000_empty.sql"}.
	names := make([]string, 0, len(entries))

	for _, entry := range entries {

		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			names = append(names, entry.Name())
		}
	}
	// Lexical order, so "0000_empty.sql" stays ahead of a later "0001_init.sql".
	sort.Strings(names)

	// applied stays nil when nothing new runs. A nil slice is what slog prints as null.
	var applied []string

	for _, name := range names {
		// name is "0000_empty.sql". TrimSuffix removes ".sql" from the end only.
		// version is then "0000_empty". A ".sql" in the middle of the name would stay.
		version := strings.TrimSuffix(name, ".sql")
		// n is 0 until Scan. It becomes the COUNT: 1 if this version row already exists.
		var n int

		if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE version = ?", version).Scan(&n); err != nil {
			return nil, err
		}

		if n == 1 {
			continue
		}

		// path "almagest.db" plus version "0000_empty" is "almagest.db.0000_empty.snap".
		snap := path + "." + version + ".snap"
		// quoted is that same path, with quotes doubled so it can sit inside SQL quotes.
		quoted := strings.ReplaceAll(filepath.ToSlash(snap), "'", "''")

		if _, err := db.Exec("VACUUM INTO '" + quoted + "'"); err != nil {
			return nil, err
		}

		// body is the packed file contents. For 0000_empty.sql those contents are empty.
		body, err := files.ReadFile("migrations/" + name)

		if err != nil {
			return nil, err
		}

		// tx is one transaction. The insert is visible only after Commit.
		tx, err := db.Begin()

		if err != nil {
			return nil, err
		}

		// body is the raw file bytes. 0000_empty.sql is empty, so text is "".
		text := strings.TrimSpace(string(body))

		if text != "" {
			if _, err := tx.Exec(text); err != nil {
				tx.Rollback()
				return nil, err
			}
		}

		if _, err := tx.Exec("INSERT INTO schema_migrations (version, applied_at) VALUES (?, datetime('now'))", version); err != nil {
			tx.Rollback()
			return nil, err
		}

		if err := tx.Commit(); err != nil {
			return nil, err
		}

		// The first success makes applied []string{"0000_empty"}.
		applied = append(applied, version)
	}
	return applied, nil
}

// Ready checks the recorded migrations. It does not apply any.
func Ready(db *sql.DB) error {
	entries, err := files.ReadDir("migrations")

	if err != nil {
		return err
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}

		// entry.Name() is "0000_empty.sql". TrimSuffix removes ".sql" from the end only.
		// version is then "0000_empty", the same string Migrate stored.
		version := strings.TrimSuffix(entry.Name(), ".sql")
		// n is 0 until Scan writes the COUNT into it. 1 means the row is there.
		// The & is n's address. Scan() with no argument returns an error and leaves n at 0.
		var n int

		if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE version = ?", version).Scan(&n); err != nil {
			return err
		}

		if n != 1 {
			return fmt.Errorf("migration %s is not applied", version)
		}
	}
	return nil
}
