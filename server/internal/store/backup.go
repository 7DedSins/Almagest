package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const backupStamp = "20060102T150405.000Z"

// ErrBackupRunning means another caller holds the backup lock.
var ErrBackupRunning = errors.New("a backup is already running")

// Backup writes a full database copy and keeps the newest keep copies.
func Backup(ctx context.Context, db *sql.DB, dataDir string, keep int, now time.Time) (string, error) {
	if keep < 1 {
		return "", errors.New("backup keep must be at least 1")
	}

	if err := checkDataDir(dataDir); err != nil {
		return "", err
	}

	// A manual backup and the daily backup share the same temporary files.
	unlock, err := lockFile(ctx, filepath.Join(dataDir, "db", "backup.lock"), ErrBackupRunning)

	if err != nil {
		return "", err
	}

	defer unlock()
	dir := filepath.Join(dataDir, "backups")

	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}

	if _, err := backupFiles(dir, true); err != nil {
		return "", err
	}

	path := filepath.Join(dir, "almagest-"+now.UTC().Format(backupStamp)+".db")

	if err := writeDatabaseCopy(ctx, db, path); err != nil {
		return "", err
	}

	names, err := backupFiles(dir, false)

	if err != nil {
		return path, err
	}

	// ReadDir sorts by name. The first name has the oldest UTC time.
	for i := 0; i < len(names)-keep; i++ {
		if err := os.Remove(filepath.Join(dir, names[i])); err != nil {
			return path, err
		}
	}

	return path, nil
}

type BackupItem struct {
	CreatedAt time.Time `json:"createdAt"`
	Bytes     int64     `json:"bytes"`
}

// ListBackups reads the time and size of each finished backup, newest first.
func ListBackups(dataDir string) ([]BackupItem, error) {
	dir := filepath.Join(dataDir, "backups")
	names, err := backupFiles(dir, false)

	if err != nil {
		return nil, err
	}

	items := make([]BackupItem, 0, len(names))

	for i := len(names) - 1; i >= 0; i-- {
		name := names[i]
		created, err := backupTime(name)

		if err != nil {
			return nil, err
		}

		info, err := os.Lstat(filepath.Join(dir, name))

		// A backup can be removed by retention after ReadDir.
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}

		if err != nil {
			return nil, err
		}

		if info.Mode().IsRegular() {
			items = append(items, BackupItem{CreatedAt: created, Bytes: info.Size()})
		}
	}

	return items, nil
}

// NewestBackup gives the UTC time in the newest backup name, or zero when there are no copies.
func NewestBackup(dataDir string) (time.Time, error) {
	names, err := backupFiles(filepath.Join(dataDir, "backups"), false)

	if err != nil || len(names) == 0 {
		return time.Time{}, err
	}

	return backupTime(names[len(names)-1])
}

// backupTime reads the whole name, such as almagest-20270101T020000.000Z.db.
func backupTime(name string) (time.Time, error) {
	stamp := strings.TrimSuffix(strings.TrimPrefix(name, "almagest-"), ".db")
	t, err := time.Parse(backupStamp, stamp)

	if err != nil || name != "almagest-"+t.Format(backupStamp)+".db" {
		return time.Time{}, fmt.Errorf("invalid backup name %q", name)
	}

	return t, nil
}

// backupFiles lists regular backups in time order and can remove their leftover .part files.
func backupFiles(dir string, removeParts bool) ([]string, error) {
	entries, err := os.ReadDir(dir)

	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var names []string

	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}

		name := entry.Name()

		if _, err := backupTime(name); err == nil {
			names = append(names, name)
			continue
		}

		if base, part := strings.CutSuffix(name, ".part"); part && removeParts {
			if _, err := backupTime(base); err == nil {
				if err := os.Remove(filepath.Join(dir, name)); err != nil {
					return nil, err
				}
			}
		}
	}

	return names, nil
}

// writeDatabaseCopy gives the copy its final name only after it has been synced.
func writeDatabaseCopy(ctx context.Context, db *sql.DB, path string) error {
	info, err := os.Lstat(path)

	if err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}

	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	part := path + ".part"

	if err := copyDatabase(ctx, db, part); err != nil {
		return err
	}

	defer os.Remove(part)

	if err := syncDatabaseCopy(part); err != nil {
		return err
	}

	return os.Rename(part, path)
}

// copyDatabase copies committed rows, including rows still in the WAL, to a new 0600 file.
func copyDatabase(ctx context.Context, db *sql.DB, part string) (err error) {
	file, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)

	if err != nil {
		return err
	}

	// SQLite accepts an existing empty file as the destination.
	defer func() {
		if err != nil {
			os.Remove(part)
		}
	}()

	if err := file.Close(); err != nil {
		return err
	}

	return vacuumInto(ctx, db, part)
}

// Restore replaces almagest.db with a checked copy while the server and scans are stopped.
func Restore(ctx context.Context, dataDir, file string, now time.Time) (string, error) {
	if err := checkDataDir(dataDir); err != nil {
		return "", err
	}

	unlockServer, err := LockServer(ctx, dataDir)

	if err != nil {
		return "", err
	}

	defer unlockServer()
	unlockScans, err := LockScans(ctx, dataDir)

	if err != nil {
		return "", err
	}

	defer unlockScans()
	path := filepath.Join(dataDir, "db", "almagest.db")
	part := path + ".restore.part"

	if err := stageRestore(ctx, file, path, part); err != nil {
		return "", fmt.Errorf("prepare restore from %s: %w", file, err)
	}

	defer os.Remove(part)

	if err := ctx.Err(); err != nil {
		return "", err
	}

	return installRestore(ctx, path, part, now)
}

// stageRestore checks the source and prepares a separate database with no sign-ins.
func stageRestore(ctx context.Context, file, path, part string) (err error) {
	source, err := filepath.Abs(file)

	if err != nil {
		return err
	}

	info, err := os.Lstat(source)

	if err != nil {
		return err
	}

	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", file)
	}

	// Replacing almagest.db would also replace the source if it was given as the backup.
	for _, target := range []string{path, part} {
		existing, err := os.Stat(target)

		if err == nil && os.SameFile(info, existing) {
			return fmt.Errorf("the backup file is also %s", target)
		}

		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}

	db, err := openRestoreDB(source, "ro")

	if err != nil {
		return err
	}

	defer db.Close()

	if err := checkRestore(ctx, db); err != nil {
		return err
	}

	if err := copyDatabase(ctx, db, part); err != nil {
		return err
	}

	defer func() {
		if err != nil {
			os.Remove(part)
		}
	}()

	if err := clearRestoreSignIns(ctx, part); err != nil {
		return err
	}

	return syncDatabaseCopy(part)
}

// openRestoreDB opens an existing file. Mode ro reads it and mode rw allows edits.
func openRestoreDB(path, mode string) (*sql.DB, error) {
	address := sqliteURL(path)
	address.RawQuery = "mode=" + mode

	return sql.Open("sqlite", address.String())
}

// checkRestore verifies the SQLite file and checks its migration names against the embedded SQL files.
func checkRestore(ctx context.Context, db *sql.DB) error {
	var result string

	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return err
	}

	if result != "ok" {
		return fmt.Errorf("database integrity check: %s", result)
	}

	var history bool

	if err := db.QueryRowContext(ctx, "SELECT "+migrationHistoryExists).Scan(&history); err != nil {
		return err
	}

	if !history {
		return errors.New("backup has no schema_migrations table")
	}

	entries, err := files.ReadDir("migrations")

	if err != nil {
		return err
	}

	unknown, err := unknownMigrations(ctx, db, migrationNames(entries))

	if err != nil {
		return err
	}

	if len(unknown) != 0 {
		return fmt.Errorf("backup has unknown migration %q: %w", unknown[0], ErrNewerDatabase)
	}

	return nil
}

// clearRestoreSignIns removes credentials and setup codes from the copy in DELETE journal mode.
func clearRestoreSignIns(ctx context.Context, part string) (err error) {
	db, err := openRestoreDB(part, "rw")

	if err != nil {
		return err
	}

	defer func() { err = errors.Join(err, db.Close()) }()
	var mode string

	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode=DELETE").Scan(&mode); err != nil {
		return err
	}

	if mode != "delete" {
		return fmt.Errorf("restore copy has journal mode %q, want delete", mode)
	}

	for _, table := range []string{"credentials", "setup_code"} {
		// Older backups can predate setup_code.
		var exists bool

		if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)", table).Scan(&exists); err != nil {
			return err
		}

		if exists {
			if _, err := db.ExecContext(ctx, "DELETE FROM "+table); err != nil {
				return err
			}
		}
	}

	return nil
}

// installRestore keeps the current database before replacing it with the staged copy.
func installRestore(ctx context.Context, path, part string, now time.Time) (string, error) {
	info, err := os.Lstat(path)
	kept := ""
	var broken bool

	switch {
	case err == nil:
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("%s is not a regular file", path)
		}

		kept = path + "." + now.UTC().Format(backupStamp) + ".before-restore"
		broken, err = keepRestoreDatabase(ctx, path, kept)

		if err != nil {
			return "", err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return "", err
	}

	// Move the WAL and SHM aside so a failed rename can put them back.
	prefix := part
	suffixes := []string{"-wal", "-shm"}

	if broken {
		prefix = kept
		suffixes = append(suffixes, "")
	}

	var moved []string

	for _, suffix := range suffixes {
		movedFile, err := moveRestoreFile(path+suffix, prefix+suffix)

		if err != nil {
			return "", undoRestoreMoves(path, prefix, moved, err)
		}

		if movedFile {
			moved = append(moved, suffix)
		}
	}

	if err := os.Rename(part, path); err != nil {
		return "", undoRestoreMoves(path, prefix, moved, err)
	}

	if !broken {
		for _, suffix := range moved {
			os.Remove(prefix + suffix)
		}
	}

	return kept, nil
}

// keepRestoreDatabase makes a full copy, or reports that SQLite cannot read a broken database.
func keepRestoreDatabase(ctx context.Context, path, kept string) (bool, error) {
	if _, err := os.Lstat(kept); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			err = fmt.Errorf("%s already exists", kept)
		}

		return false, err
	}

	// "rw" lets SQLite finish what a killed program left in the write-ahead log. A read-only open cannot always do that.
	db, err := openRestoreDB(path, "rw")

	if err != nil {
		return false, err
	}

	copyErr := writeDatabaseCopy(ctx, db, kept)
	closeErr := db.Close()
	var sqliteErr interface{ Code() int }

	// 11 is SQLITE_CORRUPT. 26 is SQLITE_NOTADB.
	if closeErr == nil && errors.As(copyErr, &sqliteErr) {
		code := sqliteErr.Code() & 0xff

		if code == 11 || code == 26 {
			return true, nil
		}
	}

	return false, errors.Join(copyErr, closeErr)
}

// moveRestoreFile moves one existing file without replacing an older saved file.
func moveRestoreFile(from, to string) (bool, error) {
	info, err := os.Lstat(from)

	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("%s is not a regular file", from)
	}

	if _, err := os.Lstat(to); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			return false, fmt.Errorf("%s already exists", to)
		}

		return false, err
	}

	err = os.Rename(from, to)
	return err == nil, err
}

// undoRestoreMoves puts files back in reverse order when the replacement fails.
func undoRestoreMoves(path, prefix string, moved []string, err error) error {
	for i := len(moved) - 1; i >= 0; i-- {
		suffix := moved[i]
		err = errors.Join(err, os.Rename(prefix+suffix, path+suffix))
	}

	return err
}
