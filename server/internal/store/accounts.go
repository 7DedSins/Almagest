package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"time"
)

// ErrOwnerExists says that the setup is finished for good.
var ErrOwnerExists = errors.New("an owner account already exists")

// User is one account. Its password hash is never in here.
type User struct {
	ID, Username, Email string
	Role                string // "owner" or "reader".
	CreatedAt           time.Time
}

// Accounts is the only place with SQL for accounts, like Catalog for books.
type Accounts struct{ db *sql.DB }

// NewAccounts wants a database that is open and upgraded.
func NewAccounts(db *sql.DB) *Accounts {
	return &Accounts{db: db}
}

// A disabled owner counts too. Otherwise disabling the owner would open the setup for a stranger.
const selectHasOwner = "SELECT EXISTS (SELECT 1 FROM users WHERE role = 'owner')"

// HasOwner says whether the first account was made.
func (a *Accounts) HasOwner(ctx context.Context) (exists bool, err error) {
	err = a.db.QueryRowContext(ctx, selectHasOwner).Scan(&exists)

	return exists, err
}

func requireNoOwner(ctx context.Context, tx *sql.Tx) error {
	var exists bool

	if err := tx.QueryRowContext(ctx, selectHasOwner).Scan(&exists); err != nil {
		return err
	}

	if exists {
		return ErrOwnerExists
	}

	return nil
}

// CreateOwner makes the owner if there is still none.
func (a *Accounts) CreateOwner(ctx context.Context, now time.Time, username, email, passwordHash string) (User, error) {
	// The database keeps milliseconds. Truncate makes the returned time equal to the saved one.
	user := User{ID: rand.Text(), Username: username, Email: email, Role: "owner", CreatedAt: now.UTC().Truncate(time.Millisecond)}
	// A writing transaction has its turn from its first line on. Of two requests at once, the second one waits here and then
	// sees the owner of the first.
	err := inTx(ctx, a.db, false, func(tx *sql.Tx) error {
		if err := requireNoOwner(ctx, tx); err != nil {
			return err
		}

		_, err := tx.ExecContext(ctx, "INSERT INTO users (id, username, email, password_hash, role, created_at) VALUES (?, ?, ?, ?, ?, ?)",
			user.ID, user.Username, user.Email, passwordHash, user.Role, saveTime(user.CreatedAt))

		return err
	})

	if err != nil {
		return User{}, err
	}

	return user, nil
}

func (a *Accounts) SetEmail(ctx context.Context, userID, email string) (user User, err error) {
	// RETURNING gives the account as it stood when this write saved the email.
	err = a.db.QueryRowContext(ctx, "UPDATE users SET email = ? WHERE id = ? AND disabled_at IS NULL RETURNING id, username, email, role, created_at",
		email, userID).Scan(&user.ID, &user.Username, &user.Email, &user.Role, (*catalogTime)(&user.CreatedAt))

	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}

	return user, err
}
