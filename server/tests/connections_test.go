package tests

import (
	"context"
	"database/sql"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/store"
	_ "modernc.org/sqlite"
)

// TestConnectionForeignKeys checks that each pooled connection enforces foreign keys and uses the configured busy timeout.
func TestConnectionForeignKeys(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	db, path, err := store.Open(t.TempDir())

	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()

	if _, err := store.Migrate(db, path, slog.Default()); err != nil {
		t.Fatal(err)
	}

	connections := make([]*sql.Conn, 3)

	for i := range connections {
		connections[i], err = db.Conn(ctx)

		if err != nil {
			t.Fatal(err)
		}

		defer connections[i].Close()
	}

	const insertCredential = `INSERT INTO credentials (id, user_id, kind, secret_hash, label, scopes, created_at)
		VALUES ('credential', ?, 'session', 'hash', 'test', '', '2026-11-16T00:00:00Z')`

	for i, conn := range connections {
		var foreignKeys, busyTimeout int

		if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
			t.Fatal(err)
		}

		if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
			t.Fatal(err)
		}

		if foreignKeys != 1 || busyTimeout != 5000 {
			t.Errorf("connection %d settings = foreign_keys %d, busy_timeout %d", i, foreignKeys, busyTimeout)
		}

		_, err := conn.ExecContext(ctx, insertCredential, "missing")

		if err == nil || !strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
			t.Errorf("connection %d invalid insert error = %v", i, err)
		}

		var count int

		if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM credentials").Scan(&count); err != nil || count != 0 {
			t.Errorf("connection %d child count = %d, error = %v", i, count, err)
		}

		userID := string(rune('a' + i))

		if _, err := conn.ExecContext(ctx, `INSERT INTO users (id, username, password_hash, role, created_at)
			VALUES (?, ?, 'hash', 'reader', '2026-11-16T00:00:00Z')`, userID, userID); err != nil {
			t.Errorf("connection %d parent insert: %v", i, err)
		}

		if _, err := conn.ExecContext(ctx, insertCredential, userID); err != nil {
			t.Errorf("connection %d valid insert: %v", i, err)
		}

		if _, err := conn.ExecContext(ctx, "DELETE FROM credentials"); err != nil {
			t.Errorf("connection %d cleanup: %v", i, err)
		}
	}
}

// TestConnectionWriterWaits checks that a second writer waits for the first to commit.
func TestConnectionWriterWaits(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	db, _, err := store.Open(t.TempDir())

	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()
	db.SetMaxOpenConns(2)

	if _, err := db.ExecContext(ctx, "CREATE TABLE writes (id INTEGER)"); err != nil {
		t.Fatal(err)
	}

	first, err := db.Conn(ctx)

	if err != nil {
		t.Fatal(err)
	}

	defer first.Close()
	second, err := db.Conn(ctx)

	if err != nil {
		t.Fatal(err)
	}

	defer second.Close()
	tx, err := first.BeginTx(ctx, nil)

	if err != nil {
		t.Fatal(err)
	}

	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "INSERT INTO writes VALUES (1)"); err != nil {
		t.Fatal(err)
	}

	result := make(chan error, 1)
	go func() {
		_, err := second.ExecContext(ctx, "INSERT INTO writes VALUES (2)")
		result <- err
	}()

	// 200 ms gives the second writer time to reach SQLite's lock while the first holds it.
	select {
	case err := <-result:
		t.Fatalf("second writer finished before first committed: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("second writer did not finish before the test context expired")
	}
}

// TestConnectionReadThenWrite checks that two transactions can each read and then write.
func TestConnectionReadThenWrite(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	db, _, err := store.Open(t.TempDir())

	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()
	db.SetMaxOpenConns(2)

	if _, err := db.ExecContext(ctx, "CREATE TABLE writes (id INTEGER)"); err != nil {
		t.Fatal(err)
	}

	results := make(chan error, 2)

	for i := 0; i < 2; i++ {
		go func(value int) {
			tx, err := db.BeginTx(ctx, nil)

			if err != nil {
				results <- err
				return
			}

			var count int

			if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM writes").Scan(&count); err == nil {
				// With SQLite's default transactions, both would read here within 50 ms before either writes, and one would then fail.
				// With immediate transactions the second waits.
				time.Sleep(50 * time.Millisecond)
				_, err = tx.ExecContext(ctx, "INSERT INTO writes VALUES (?)", value)
			}

			if err == nil {
				err = tx.Commit()
			} else {
				tx.Rollback()
			}

			results <- err
		}(i)
	}

	for i := 0; i < 2; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Errorf("transaction: %v", err)
			}
		case <-ctx.Done():
			// Both buffered results are still collected before this test returns.
			for remaining := i + 1; remaining < 2; remaining++ {
				<-results
			}

			t.Fatal("transactions did not finish before the test context expired")
		}
	}

	var count int

	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM writes").Scan(&count); err != nil || count != 2 {
		t.Fatalf("row count = %d, error = %v", count, err)
	}
}
