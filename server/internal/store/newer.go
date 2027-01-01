package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// ErrNewerDatabase says that a newer Almagest has upgraded the database.
var ErrNewerDatabase = errors.New("the database was upgraded by a newer Almagest")

// unknownMigrations returns versions in schema_migrations that have no matching SQL file.
func unknownMigrations(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, names []string) ([]string, error) {
	known := make(map[string]bool, len(names))

	for _, name := range names {
		// "0007_y.sql" only matches the recorded version "0007_y".
		known[strings.TrimSuffix(name, ".sql")] = true
	}

	rows, err := db.QueryContext(ctx, "SELECT version FROM schema_migrations")

	if err != nil {
		return nil, err
	}

	defer rows.Close()
	var unknown []string

	for rows.Next() {
		var version string

		if err := rows.Scan(&version); err != nil {
			return nil, err
		}

		if !known[version] {
			unknown = append(unknown, version)
		}
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return unknown, nil
}
