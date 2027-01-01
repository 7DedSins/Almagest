package tests

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/store"
	_ "modernc.org/sqlite"
)

func TestMigrate0001Keeps0000(t *testing.T) {
	dir := testDir(t)
	path := filepath.Join(dir, "almagest.db")
	db, err := sql.Open("sqlite", path)

	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()

	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		t.Fatal(err)
	}

	if _, err := db.Exec("CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}

	// This row is a database from before migration 0001. applied_at is the text "2026-11-16T00:00:00Z".
	if _, err := db.Exec("INSERT INTO schema_migrations (version, applied_at) VALUES ('0000_empty', '2026-11-16T00:00:00Z')"); err != nil {
		t.Fatal(err)
	}

	logger, _ := snapshotLogger()
	applied, err := store.Migrate(db, path, logger)

	if err != nil {
		t.Fatal(err)
	}

	// 0000_empty was already recorded, so applied is []string{"0001_init", "0002_catalog", "0003_reading", "0004_accounts", "0005_browse", "0006_library_origin", "0007_account_email", "0008_folders"}.
	if !slices.Equal(applied, []string{"0001_init", "0002_catalog", "0003_reading", "0004_accounts", "0005_browse", "0006_library_origin", "0007_account_email", "0008_folders"}) {
		t.Fatalf("applied = %v", applied)
	}

	var n int

	if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE version = '0000_empty'").Scan(&n); err != nil {
		t.Fatal(err)
	}

	if n != 1 {
		t.Fatalf("0000_empty rows = %d", n)
	}

	// page_count is INTEGER on editions. cover_thumbhash stays on books.
	var pageType string

	if err := db.QueryRow("SELECT type FROM pragma_table_info('editions') WHERE name = 'page_count'").Scan(&pageType); err != nil {
		t.Fatal(err)
	}

	if pageType != "INTEGER" {
		t.Fatalf("page_count type = %s", pageType)
	}

	if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('books') WHERE name = 'page_count'").Scan(&n); err != nil {
		t.Fatal(err)
	}

	if n != 0 {
		t.Fatalf("books.page_count columns = %d, want 0", n)
	}

	if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('books') WHERE name = 'cover_thumbhash'").Scan(&n); err != nil {
		t.Fatal(err)
	}

	if n != 1 {
		t.Fatalf("cover_thumbhash columns = %d", n)
	}

	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'shelves'").Scan(&n); err != nil {
		t.Fatal(err)
	}

	if n != 1 {
		t.Fatalf("shelves table count = %d", n)
	}

	if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('book_subjects') WHERE name = 'book_id'").Scan(&n); err != nil {
		t.Fatal(err)
	}

	if n != 1 {
		t.Fatalf("book_subjects.book_id count = %d", n)
	}

	expectSnapshot(t, path, "0001_init")
}
