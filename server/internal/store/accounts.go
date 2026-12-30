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

// ErrNoSetupCode is the answer for a wrong, used, replaced or old code. The caller cannot tell which, and so cannot tell a stranger.
var ErrNoSetupCode = errors.New("no such setup code")

// User is one account. Its password hash is never in here.
type User struct {
	ID, Username string
	Role         string // "owner" or "reader".
	CreatedAt    time.Time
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

// SaveSetupCode saves the hash of a new code in place of the old one.
func (a *Accounts) SaveSetupCode(ctx context.Context, hash string, createdAt, expiresAt time.Time) error {
	return inTx(ctx, a.db, false, func(tx *sql.Tx) error {
		if err := requireNoOwner(ctx, tx); err != nil {
			return err
		}

		// The row always has the id 1, so REPLACE removes the old code.
		_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO setup_code (id, code_hash, created_at, expires_at) VALUES (1, ?, ?, ?)",
			hash, saveTime(createdAt), saveTime(expiresAt))

		return err
	})
}

// CheckSetupCode gives nil for the code that is valid now. It does not use it up.
func (a *Accounts) CheckSetupCode(ctx context.Context, hash string, now time.Time) error {
	return inTx(ctx, a.db, true, func(tx *sql.Tx) error {
		return checkSetupCode(ctx, tx, hash, now)
	})
}

func checkSetupCode(ctx context.Context, tx *sql.Tx, hash string, now time.Time) error {
	if err := requireNoOwner(ctx, tx); err != nil {
		return err
	}

	var expiresAt catalogTime
	err := tx.QueryRowContext(ctx, "SELECT expires_at FROM setup_code WHERE code_hash = ?", hash).Scan(&expiresAt)

	// A code made at 08:00 works until 08:59:59.999 and not at 09:00.
	if errors.Is(err, sql.ErrNoRows) || err == nil && !now.Before(time.Time(expiresAt)) {
		return ErrNoSetupCode
	}

	return err
}

// CreateOwner makes the owner and removes the code, both or neither.
func (a *Accounts) CreateOwner(ctx context.Context, codeHash string, now time.Time, username, passwordHash string) (User, error) {
	// The database keeps milliseconds. Truncate makes the returned time equal to the saved one.
	user := User{ID: rand.Text(), Username: username, Role: "owner", CreatedAt: now.UTC().Truncate(time.Millisecond)}
	// A writing transaction has its turn from its first line on. Of two requests at once, the second one waits here and then
	// sees the owner of the first.
	err := inTx(ctx, a.db, false, func(tx *sql.Tx) error {
		if err := checkSetupCode(ctx, tx, codeHash, now); err != nil {
			return err
		}

		_, err := tx.ExecContext(ctx, "INSERT INTO users (id, username, password_hash, role, created_at) VALUES (?, ?, ?, ?, ?)",
			user.ID, user.Username, passwordHash, user.Role, saveTime(user.CreatedAt))

		if err != nil {
			return err
		}

		_, err = tx.ExecContext(ctx, "DELETE FROM setup_code")

		return err
	})

	if err != nil {
		return User{}, err
	}

	return user, nil
}
