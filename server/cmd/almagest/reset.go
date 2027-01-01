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

const resetUsage = "usage: almagest reset-password"

// resetCommand is "almagest reset-password". The new password is printed once, to the person running it.
func resetCommand(args []string, out, errOut io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(errOut, resetUsage)
		return 2
	}

	return accountCommand("reset-password", errOut, func(ctx context.Context, accounts *account.Service) error {
		username, password, err := accounts.ResetPassword(ctx)

		if errors.Is(err, store.ErrNotFound) {
			return errors.New("There is no account yet. Open Almagest from your own network and make the first account.")
		}

		if err != nil {
			return err
		}

		fmt.Fprintf(out, "New password: %s\n\nAll devices are signed out. Sign in with your user name and this password, then choose your own.\nThe user name is: %s\n", password, username)
		return nil
	})
}

// accountCommand opens a ready database for reset-password. Only serve can upgrade it.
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
