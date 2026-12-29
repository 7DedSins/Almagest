package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ErrScanRunning says that the server or another command is scanning now.
var ErrScanRunning = errors.New("a scan is already running")

// LockScans makes sure that only one scan runs for a data folder, also between two programs. Two at once would look like two scans one after the
// other and could mark books as missing too early. They would also read a slow storage twice at the same time.
//
// The lock is a small SQLite file that stays open in a transaction. The operating system frees it when the program is killed, so
// nobody ever has to delete a forgotten lock.
func LockScans(ctx context.Context, dataDir string) (unlock func() error, err error) {
	dir := filepath.Join(dataDir, "db")
	name := filepath.Join(dir, "scan.lock")
	// A relative path such as data/db/scan.lock is relative to the caller's working folder.
	path, err := filepath.Abs(name)

	if err != nil {
		return nil, scanLockError(name, err)
	}

	// Like Open, create only the db folder, for example /data/db inside /data.
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, scanLockError(path, err)
	}

	// D:\data\db\scan.lock becomes /D:/data/db/scan.lock for the file URL.
	urlPath := filepath.ToSlash(path)

	if !strings.HasPrefix(urlPath, "/") {
		urlPath = "/" + urlPath
	}

	// In /data%3F/db/scan.lock, %3F is part of the folder name. A timeout of 0 gives up at once.
	address := url.URL{Scheme: "file", Path: urlPath, RawQuery: "_pragma=busy_timeout%280%29"}
	db, err := sql.Open("sqlite", address.String())

	if err != nil {
		return nil, scanLockError(path, err)
	}

	// The transaction stays on this connection, even after the caller's context is cancelled.
	conn, err := db.Conn(ctx)

	if err != nil {
		db.Close()

		return nil, scanLockError(path, err)
	}

	// A second caller gets SQLITE_BUSY while this connection holds its transaction open.
	if _, err := conn.ExecContext(ctx, "BEGIN EXCLUSIVE"); err != nil {
		conn.Close()
		db.Close()

		return nil, scanLockError(path, err)
	}

	// Two calls to unlock share the result of the first rollback and close.
	return sync.OnceValue(func() error {
		// A cancelled scan still needs to roll back its transaction.
		_, rollbackErr := conn.ExecContext(context.Background(), "ROLLBACK")
		closeErr := errors.Join(rollbackErr, conn.Close(), db.Close())

		if closeErr != nil {
			return fmt.Errorf("unlock %s: %w", path, closeErr)
		}

		return nil
	}), nil
}

func scanLockError(path string, err error) error {
	var sqliteErr interface{ Code() int }

	// SQLite puts the primary code in the low byte. Both 5 and 261 mean SQLITE_BUSY here.
	if errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == 5 {
		return ErrScanRunning
	}

	return fmt.Errorf("lock %s: %w", path, err)
}
