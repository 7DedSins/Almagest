package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/store"
)

const backupUsage = "usage: almagest backup"

// backupCommand writes one backup and prints its path.
func backupCommand(args []string, out, errOut io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(errOut, backupUsage)
		return 2
	}

	cfg, err := config.Load()

	if err != nil {
		return backupError(errOut, err)
	}

	ctx, stop := commandContext()
	defer stop()
	db, _, err := store.Open(cfg.DataDir)

	if err != nil {
		return backupError(errOut, err)
	}

	defer db.Close()

	if err := store.Ready(db); err != nil {
		return databaseReadyError(errOut, "backup", err)
	}

	keep := cfg.BackupKeep

	if keep == 0 {
		keep = config.DefaultBackupKeep
	}

	path, err := store.Backup(ctx, db, cfg.DataDir, keep, time.Now())

	if err != nil {
		return backupError(errOut, err)
	}

	fmt.Fprintln(out, path)
	return 0
}

// backupError prints a problem and returns exit code 1.
func backupError(w io.Writer, err error) int {
	fmt.Fprintf(w, "backup: %s\n", library.TerminalText(err.Error()))
	return 1
}

// runBackups checks at startup and every hour until the server stops.
func runBackups(ctx context.Context, db *sql.DB, dataDir string, keep int, logger *slog.Logger) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()

	// A backup that failed leaves the newest one old, so the next hour tries again.
	for ctx.Err() == nil {
		if err := writeDailyBackup(ctx, db, dataDir, keep, logger); err != nil && ctx.Err() == nil {
			logger.Warn("database backup failed", "error", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// writeDailyBackup writes a copy when the last one is at least 24 hours old.
func writeDailyBackup(ctx context.Context, db *sql.DB, dataDir string, keep int, logger *slog.Logger) error {
	newest, err := store.NewestBackup(dataDir)

	if err != nil {
		return err
	}

	now := time.Now()

	// A backup of 2 hours ago is new enough. This one fact also keeps restarts from making many copies.
	if !newest.IsZero() && now.Sub(newest) < 24*time.Hour {
		return nil
	}

	path, err := store.Backup(ctx, db, dataDir, keep, now)

	if path != "" {
		logger.Info("database backup written", "path", path)
	}

	return err
}

// databaseReadyError prints the readiness problem with the command name and returns 1.
func databaseReadyError(w io.Writer, name string, err error) int {
	message := `the database is not ready for this version. Start the server once with "almagest serve", then try again`

	if errors.Is(err, store.ErrNewerDatabase) {
		message = err.Error()
	}

	fmt.Fprintf(w, "%s: %s\n", name, message)
	return 1
}
