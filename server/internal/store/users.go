package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"time"
)

var (
	// ErrUsernameUsed is also for the name of a blocked account, and for "ANNA" when there is an "Anna".
	ErrUsernameUsed = errors.New("the user name is already used")
	// ErrNotReader keeps every change here away from the owner, who could otherwise lock the door from inside.
	ErrNotReader = errors.New("the account is not a reader")
	// ErrNotBlocked makes deleting a second decision, after the blocking.
	ErrNotBlocked = errors.New("the reader is not blocked")
)

// Account is a user as the owner sees it in the list of accounts.
type Account struct {
	User
	Blocked bool
}

const accountColumns = "id, username, email, role, created_at, disabled_at IS NOT NULL"

// selectReader also finds owners so the caller can tell them apart from missing accounts.
const selectReader = "SELECT " + accountColumns + " FROM users WHERE id = ?"

// scanAccount reads the columns above in order and turns the saved time into a Go time.
func scanAccount(row scanner) (Account, error) {
	var user Account
	err := row.Scan(&user.ID, &user.Username, &user.Email, &user.Role, (*catalogTime)(&user.CreatedAt), &user.Blocked)

	return user, err
}

// Users gives all accounts, including blocked ones.
func (a *Accounts) Users(ctx context.Context) ([]Account, error) {
	// Owners come first. The name column ignores capitals, as it does at sign-in.
	rows, err := a.db.QueryContext(ctx, "SELECT "+accountColumns+" FROM users ORDER BY role <> 'owner', username")

	return readRows(rows, err, scanAccount)
}

// AddReader gives a new reader account. A blocked account still holds its name.
func (a *Accounts) AddReader(ctx context.Context, now time.Time, username, passwordHash string) (Account, error) {
	// The database keeps milliseconds. Return the same time that a later list will show.
	user := Account{User: User{ID: rand.Text(), Username: username, Role: "reader", CreatedAt: now.UTC().Truncate(time.Millisecond)}}
	err := inTx(ctx, a.db, false, func(tx *sql.Tx) error {
		var used bool
		// A second writer waits until this one is done. It then sees the new name, even with other capitals.
		err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE username = ?)", username).Scan(&used)

		if err != nil {
			return err
		}

		if used {
			return ErrUsernameUsed
		}

		// A new reader can sign in right away, so disabled_at starts out empty.
		_, err = tx.ExecContext(ctx, "INSERT INTO users (id, username, password_hash, role, created_at) VALUES (?, ?, ?, ?, ?)",
			user.ID, user.Username, passwordHash, user.Role, saveTime(user.CreatedAt))

		return err
	})

	if err != nil {
		return Account{}, err
	}

	return user, nil
}

// CheckReader checks the role before slow password work begins.
func (a *Accounts) CheckReader(ctx context.Context, id string) error {
	_, err := readReader(a.db.QueryRowContext(ctx, selectReader, id))

	return err
}

// readReader gives the same errors for the first check and for the check inside a write.
func readReader(row scanner) (Account, error) {
	user, err := scanAccount(row)

	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}

	if err != nil {
		return Account{}, err
	}

	if user.Role != "reader" {
		return Account{}, ErrNotReader
	}

	return user, nil
}

// SetReaderPassword changes the password and ends every sign-in together.
func (a *Accounts) SetReaderPassword(ctx context.Context, id, passwordHash string) (user Account, err error) {
	err = inTx(ctx, a.db, false, func(tx *sql.Tx) error {
		// The reader could have been deleted while the password hash was being made.
		user, err = readReader(tx.QueryRowContext(ctx, selectReader, id))

		if err != nil {
			return err
		}

		// Change only the hash so a blocked reader stays blocked.
		if _, err := tx.ExecContext(ctx, "UPDATE users SET password_hash = ? WHERE id = ?", passwordHash, id); err != nil {
			return err
		}

		return endReaderCredentials(ctx, tx, id)
	})

	if err != nil {
		return Account{}, err
	}

	return user, nil
}

// SetBlocked closes or opens sign-in for a reader. Their saved places stay.
func (a *Accounts) SetBlocked(ctx context.Context, id string, now time.Time, blocked bool) (user Account, err error) {
	err = inTx(ctx, a.db, false, func(tx *sql.Tx) error {
		user, err = readReader(tx.QueryRowContext(ctx, selectReader, id))

		if err != nil {
			return err
		}

		if blocked {
			// Keep the first block time if this request is sent twice.
			if _, err := tx.ExecContext(ctx, "UPDATE users SET disabled_at = COALESCE(disabled_at, ?) WHERE id = ?", now.UTC().Format(catalogTimeLayout), id); err != nil {
				return err
			}

			return endReaderCredentials(ctx, tx, id)
		}

		// Opening sign-in again leaves the old credentials gone.
		_, err := tx.ExecContext(ctx, "UPDATE users SET disabled_at = NULL WHERE id = ?", id)

		return err
	})

	if err != nil {
		return Account{}, err
	}

	user.Blocked = blocked

	return user, nil
}

// endReaderCredentials removes browser sessions and every kind of token for this reader.
func endReaderCredentials(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM credentials WHERE user_id = ?", id)

	return err
}

// DeleteReader needs a block first so the owner can stop access without losing places by accident.
func (a *Accounts) DeleteReader(ctx context.Context, id string) error {
	return inTx(ctx, a.db, false, func(tx *sql.Tx) error {
		user, err := readReader(tx.QueryRowContext(ctx, selectReader, id))

		if err != nil {
			return err
		}

		if !user.Blocked {
			return ErrNotBlocked
		}

		// SQLite also deletes this reader's credentials, progress and book state.
		_, err = tx.ExecContext(ctx, "DELETE FROM users WHERE id = ?", id)

		return err
	})
}
