package main

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/store"
)

const restoreUsage = "usage: almagest restore <file>"

// restoreCommand replaces the database with the named backup while the server is stopped.
func restoreCommand(args []string, out, errOut io.Writer) int {
	if len(args) != 1 || args[0] == "" {
		fmt.Fprintln(errOut, restoreUsage)
		return 2
	}

	cfg, err := config.Load()

	if err != nil {
		fmt.Fprintf(errOut, "restore: %s\n", library.TerminalText(err.Error()))
		return 1
	}

	ctx, stop := commandContext()
	defer stop()
	kept, err := store.Restore(ctx, cfg.DataDir, args[0], time.Now())

	switch {
	case errors.Is(err, store.ErrServerRunning):
		fmt.Fprintln(errOut, "restore: stop the server first")
		return 1
	case err != nil:
		fmt.Fprintf(errOut, "restore: %s\n", library.TerminalText(err.Error()))
		return 1
	}

	fmt.Fprintf(out, "Restored database from %s\n", library.TerminalText(args[0]))

	if kept != "" {
		fmt.Fprintf(out, "Previous database kept at %s\n", library.TerminalText(kept))
	}

	fmt.Fprintln(out, "All sign-ins and app passwords have ended. Readers that you blocked after this backup can sign in again.")
	fmt.Fprintln(out, "A newer program upgrades the database at the next start.")
	return 0
}
