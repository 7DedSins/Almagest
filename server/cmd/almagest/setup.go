package main

import (
	"context"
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

	return accountCommand("setup", errOut, func(ctx context.Context, accounts *account.Service) error {
		code, err := accounts.NewSetupCode(ctx)

		if errors.Is(err, store.ErrOwnerExists) {
			return errors.New("this server already has an account")
		}

		if err != nil {
			return err
		}

		fmt.Fprintf(out, "Setup code: %s\n\nIt is valid for 1 hour and makes one account. Running this command again ends it.\n", code)
		return nil
	})
}

// accountCommand opens a ready database for setup or reset-password. Only serve can upgrade it.
func accountCommand(name string, errOut io.Writer, run func(context.Context, *account.Service) error) int {
	report := func(err error) int {
		fmt.Fprintf(errOut, "%s: %s\n", name, library.TerminalText(err.Error()))
		return 1
	}

	cfg, err := config.Load()

	if err != nil {
		return report(err)
	}

	ctx, stop := commandContext()
	defer stop()
	db, _, err := store.Open(cfg.DataDir)

	if err != nil {
		return report(err)
	}

	defer db.Close()

	// Only the server upgrades the database. Two programs doing it at the same moment could disturb each other.
	if err := store.Ready(db); err != nil {
		return databaseReadyError(errOut, name, err)
	}

	if err := run(ctx, account.New(store.NewAccounts(db), nil)); err != nil {
		return report(err)
	}

	return 0
}

// databaseReadyError prints the readiness problem with a prefix such as "setup: " and returns 1.
func databaseReadyError(w io.Writer, name string, err error) int {
	message := `the database is not ready for this version. Start the server once with "almagest serve", then try again`

	if errors.Is(err, store.ErrNewerDatabase) {
		message = err.Error()
	}

	fmt.Fprintf(w, "%s: %s\n", name, message)
	return 1
}
