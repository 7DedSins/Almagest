package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/7DedSins/Almagest/server/internal/account"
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
			return errors.New("there is no account yet. Run \"almagest setup\" first")
		}

		if err != nil {
			return err
		}

		fmt.Fprintf(out, "New password: %s\n\nAll devices are signed out. Sign in with your user name and this password, then choose your own.\nThe user name is: %s\n", password, username)
		return nil
	})
}
