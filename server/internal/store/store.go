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

	entries, err := files.ReadDir("migrations")

	if err != nil {
		return nil, err
	}

	names := make([]string, 0, len(entries))

	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)

	var applied []string
	for _, name := range names {
		version := strings.TrimSuffix(name, ".sql")
		var n int

		if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE version = ?", version).Scan(&n); err != nil {
			return nil, err
		}

		if n == 1 {
			continue
		}

		// Consistent copy beside the database, before this version changes anything.
		snap := path + "." + version + ".snap"
		quoted := strings.ReplaceAll(filepath.ToSlash(snap), "'", "''")

		if _, err := db.Exec("VACUUM INTO '" + quoted + "'"); err != nil {
			return nil, err
		}

		body, err := files.ReadFile("migrations/" + name)

		if err != nil {
			return nil, err
		}

		tx, err := db.Begin()

		if err != nil {
			return nil, err
		}

		// 0000_empty.sql trims to nothing, so only the version row is written.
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

		version := strings.TrimSuffix(entry.Name(), ".sql")
		var n int
		// Scan writes the COUNT into n. The & is n's address; Scan() with no arguments fails.
		if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE version = ?", version).Scan(&n); err != nil {
			return err
		}

		if n != 1 {
			return fmt.Errorf("migration %s is not applied", version)
		}
	}
	return nil
}
