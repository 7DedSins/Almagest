package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"
)

// Packed into the binary at compile time.
// The //go:embed line stays in the comment group directly above the variable.
//
//go:embed migrations/*.sql
var files embed.FS

const selectMigration = "SELECT COUNT(*) FROM schema_migrations WHERE version = ?"

// Migrate runs the migration files packed into the program.
func Migrate(db *sql.DB, path string, logger *slog.Logger) ([]string, error) {
	migrations, err := fs.Sub(files, "migrations")

	if err != nil {
		return nil, err
	}

	return MigrateFrom(db, path, migrations, logger)
}

// MigrateFrom applies all pending files in one transaction or applies none.
// It takes one snapshot first unless the database is new. Tests pass their own small files.
// It returns the versions applied in order, such as []string{"0000_empty", "0001_init", "0002_catalog"}.
// It returns nil when no files run.
func MigrateFrom(db *sql.DB, path string, migrations fs.FS, logger *slog.Logger) ([]string, error) {
	// entries is the root directory listing. The embedded files are 0000_empty.sql, 0001_init.sql and 0002_catalog.sql.
	entries, err := fs.ReadDir(migrations, ".")

	if err != nil {
		return nil, err
	}

	// names starts empty. The loop appends the SQL filenames in directory listing order.
	names := make([]string, 0, len(entries))

	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			names = append(names, entry.Name())
		}
	}

	// Lexical order, so "0000_empty.sql" stays ahead of "0001_init.sql" and "0002_catalog.sql".
	sort.Strings(names)
	ctx := context.Background()
	conn, err := db.Conn(ctx)

	if err != nil {
		return nil, err
	}

	discard := false
	defer func() {
		// ErrBadConn closes the connection with foreign_keys=0. Close then returns ErrConnDone.
		if discard {
			conn.Raw(func(any) error { return driver.ErrBadConn })
		}

		conn.Close()
	}()

	// A new database gives false for both values. The first check counts any schema object.
	var hasSchema, hasHistory bool

	if err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master),
		EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'schema_migrations')`).
		Scan(&hasSchema, &hasHistory); err != nil {
		return nil, err
	}

	var pending []string

	for _, name := range names {
		// "0000_empty.sql" becomes "0000_empty". TrimSuffix removes ".sql" from the end only.
		version := strings.TrimSuffix(name, ".sql")

		if hasHistory {
			recorded, err := migrationRecorded(conn.QueryRowContext(ctx, selectMigration, version))

			if err != nil {
				return nil, fmt.Errorf("migration %s: %w", version, err)
			}

			if recorded {
				continue
			}
		}

		pending = append(pending, name)
	}

	if len(pending) == 0 {
		return nil, nil
	}

	first := strings.TrimSuffix(pending[0], ".sql")
	var snap string

	if hasSchema {
		tidySnapshots(path, "", logger)
		snap, err = makeSnapshot(ctx, conn, path, first)

		if err != nil {
			return nil, fmt.Errorf("migration %s: upgrade was not started: %w", first, err)
		}
	}

	keepSnap := false
	// After a confirmed rollback the snapshot matches the unchanged database.
	// A container that restarts in a loop could fill the disk with these copies.
	// Keep the copy after a successful upgrade or if rollback or commit fails.
	defer func() {
		if snap != "" && !keepSnap {
			removeSnapshot(snap, logger)
		}
	}()

	// With checks on, dropping a parent table can delete all its child rows.
	// Set foreign_keys to 0 before BeginTx because SQLite ignores this change inside a transaction.
	discard = true
	err = disableForeignKeys(ctx, conn)

	if err != nil {
		return nil, fmt.Errorf("migration %s: upgrade was not started: %w", first, err)
	}

	tx, err := conn.BeginTx(ctx, nil)

	if err != nil {
		return nil, fmt.Errorf("migration %s: upgrade was not started: %w", first, err)
	}

	applied, err := applyMigrations(ctx, tx, migrations, pending)

	if err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			keepSnap = true
			return nil, addSnapshotPath(fmt.Errorf("%w; rollback failed: %w", err, rollbackErr), snap)
		}

		return nil, fmt.Errorf("%w; database was not changed", err)
	}

	if err := tx.Commit(); err != nil {
		keepSnap = true
		return nil, addSnapshotPath(fmt.Errorf("migration %s: commit: %w", first, err), snap)
	}

	if snap != "" && len(applied) != 0 {
		keepSnap = true
		tidySnapshots(path, snap, logger)
		logger.Info("snapshot", "path", snap)
	}

	return applied, nil
}

// disableForeignKeys sets foreign_keys to 0 on this connection and checks the result.
func disableForeignKeys(ctx context.Context, conn *sql.Conn) error {
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return err
	}

	var enabled int

	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil {
		return err
	}

	if enabled != 0 {
		return fmt.Errorf("foreign_keys is %d, want 0", enabled)
	}

	return nil
}

// addSnapshotPath includes the saved snapshot's path in the error when there is a snapshot.
func addSnapshotPath(err error, snap string) error {
	if snap == "" {
		return err
	}

	return fmt.Errorf("%w; snapshot kept at %s", err, snap)
}

func migrationRecorded(row *sql.Row) (bool, error) {
	// n is 0 until Scan. It becomes 1 if this version row already exists.
	var n int
	err := row.Scan(&n)
	return n == 1, err
}

// applyMigrations runs and records pending files in the transaction, then checks foreign keys.
// The deferred function adds the name of the current migration to any error.
func applyMigrations(ctx context.Context, tx *sql.Tx, migrations fs.FS, names []string) (applied []string, err error) {
	version := strings.TrimSuffix(names[0], ".sql")
	defer func() {
		if err != nil {
			err = fmt.Errorf("migration %s: %w", version, err)
		}
	}()

	// schema_migrations records versions such as "0000_empty". It is the runner's record of applied files.
	if _, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)"); err != nil {
		return nil, err
	}

	// applied stays nil when nothing new runs. A nil slice is what slog prints as null.
	for _, name := range names {
		version = strings.TrimSuffix(name, ".sql")
		// Another process can record "0001_init" while this transaction waits to begin.
		recorded, err := migrationRecorded(tx.QueryRowContext(ctx, selectMigration, version))

		if err != nil {
			return nil, err
		}

		if recorded {
			continue
		}

		// body holds the file contents. 0000_empty.sql is empty. The other two hold the tables.
		body, err := fs.ReadFile(migrations, name)

		if err != nil {
			return nil, err
		}

		// 0000_empty.sql trims to "". The other files keep their CREATE statements.
		text := strings.TrimSpace(string(body))

		if text != "" {
			if _, err := tx.ExecContext(ctx, text); err != nil {
				return nil, err
			}
		}

		// The version row and its schema changes become visible together at Commit.
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations (version, applied_at) VALUES (?, datetime('now'))", version); err != nil {
			return nil, err
		}

		// The first success makes applied []string{"0000_empty"}. The next passes append "0001_init" and "0002_catalog".
		applied = append(applied, version)
	}

	if len(applied) == 0 {
		return nil, nil
	}

	version = applied[len(applied)-1]
	// A child row that points to a missing parent gives one row here. No rows means the links are valid.
	var child, parent string
	err = tx.QueryRowContext(ctx, `SELECT "table", parent FROM pragma_foreign_key_check LIMIT 1`).Scan(&child, &parent)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		return applied, nil
	case err != nil:
		return nil, err
	default:
		return nil, fmt.Errorf("foreign key check: child table %q refers to missing data in parent table %q", child, parent)
	}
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

		// entry.Name() is "0000_empty.sql", then "0001_init.sql" and so on. TrimSuffix removes ".sql" from the end only.
		// version is "0000_empty", then "0001_init" and so on, the same strings Migrate stored.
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
