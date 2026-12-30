package main

import (
	"errors"
	"fmt"
	"io"

	"github.com/7DedSins/Almagest/server/internal/account"
	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/store"
)

const setupUsage = "usage: almagest setup"

// setupCommand is "almagest setup". Like "scan", it is a second program beside the server and uses the same database.
// Only somebody who can run programs on this computer gets a code. That is how the server knows its owner.
func setupCommand(args []string, out, errOut io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(errOut, setupUsage)

		return 2
	}

	cfg, err := config.Load()

	if err != nil {
		return setupError(errOut, err)
	}

	ctx, stop := commandContext()
	defer stop()
	db, _, err := store.Open(cfg.DataDir)

	if err != nil {
		return setupError(errOut, err)
	}

	defer db.Close()

	// Only the server upgrades the database. Two programs doing it at the same moment could disturb each other.
	if err := store.Ready(db); err != nil {
		fmt.Fprintln(errOut, "setup: the database is not ready for this version. Start the server once with \"almagest serve\", then try again")

		return 1
	}

	code, err := account.New(store.NewAccounts(db), nil).NewSetupCode(ctx)

	if errors.Is(err, store.ErrOwnerExists) {
		fmt.Fprintln(errOut, "setup: this server already has an account")

		return 1
	}

	if err != nil {
		return setupError(errOut, err)
	}

	fmt.Fprintf(out, "Setup code: %s\n\nIt is valid for 1 hour and makes one account. Running this command again ends it.\n", code)

	return 0
}

// setupError prints an error and gives the exit code for it.
func setupError(w io.Writer, err error) int {
	fmt.Fprintf(w, "setup: %s\n", library.TerminalText(err.Error()))

	return 1
}
