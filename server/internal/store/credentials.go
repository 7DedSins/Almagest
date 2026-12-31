package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"time"
)

const (
	// KindSession is "session", the sign-in stored in a browser cookie.
	KindSession = "session"
	// KindAppToken is "app_token", a sign-in for an app.
	KindAppToken = "app_token"
	// KindScanToken is "scan_token", a sign-in for scan addresses only.
	KindScanToken = "scan_token"
	// KindAppPassword is "app_password", for the OPDS catalog.
	KindAppPassword = "app_password"
	// A browser is signed out after 30 days without a visit, and after one year in any case. Tokens have no end.
	SessionIdle = 30 * 24 * time.Hour
	SessionMax  = 365 * 24 * time.Hour
)

// ErrNoCredential is the answer for a secret that is wrong, was ended or is too old. The caller cannot tell which.
var ErrNoCredential = errors.New("no such sign-in")

// Credential is one sign-in: a browser, an app or a program. Its secret is never in here. LastUsedAt and ExpiresAt can be zero.
type Credential struct {
	ID, UserID, Kind, Label          string
	CreatedAt, LastUsedAt, ExpiresAt time.Time
}

// UserByName gives an account and its password hash. Anna is also found as "ANNA", because the column ignores capitals. A disabled account is ErrNotFound.
func (a *Accounts) UserByName(ctx context.Context, username string) (user User, passwordHash string, err error) {
	err = a.db.QueryRowContext(ctx, "SELECT id, username, role, created_at, password_hash FROM users WHERE username = ? AND disabled_at IS NULL", username).
		Scan(&user.ID, &user.Username, &user.Role, (*catalogTime)(&user.CreatedAt), &passwordHash)

	if errors.Is(err, sql.ErrNoRows) {
		return User{}, "", ErrNotFound
	}

	return user, passwordHash, err
}

// liveCredential is true for a sign-in that works. The first ? is the time now, the second one is 30 days ago. Saved times are texts of equal length, so
// "later" is the same as "greater". Tokens have no end.
const liveCredential = `u.disabled_at IS NULL
	AND (c.kind <> 'session' OR (c.expires_at > ? AND COALESCE(c.last_used_at, c.created_at) > ?))`

const credentialColumns = "c.id, c.user_id, c.kind, c.label, c.created_at, c.last_used_at, c.expires_at"

// credentialFields are the places for the columns above, in the same order.
func credentialFields(c *Credential) []any {
	return []any{&c.ID, &c.UserID, &c.Kind, &c.Label, (*catalogTime)(&c.CreatedAt), (*catalogTime)(&c.LastUsedAt), (*catalogTime)(&c.ExpiresAt)}
}

// AddCredential saves a new sign-in. passwordHash is the one that was checked. When the password has changed since then, nothing is saved and the error is
// ErrNoCredential. Otherwise a sign-in with the old password could slip in just after a reset.
func (a *Accounts) AddCredential(ctx context.Context, c Credential, secretHash, passwordHash string) (Credential, error) {
	// The database keeps milliseconds. Truncate makes the returned times equal to the saved ones. A zero time stays zero.
	c.ID, c.CreatedAt, c.ExpiresAt = rand.Text(), c.CreatedAt.UTC().Truncate(time.Millisecond), c.ExpiresAt.UTC().Truncate(time.Millisecond)
	err := inTx(ctx, a.db, false, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `INSERT INTO credentials (id, user_id, kind, secret_hash, label, created_at, expires_at)
			SELECT ?, id, ?, ?, ?, ?, ? FROM users WHERE id = ? AND disabled_at IS NULL AND password_hash = ?`,
			c.ID, c.Kind, secretHash, c.Label, saveTime(c.CreatedAt), saveTime(c.ExpiresAt), c.UserID, passwordHash)

		if err := mustAffect(result, err, "user", c.UserID); err != nil {
			return err
		}

		// Sessions that ended by themselves would stay for ever. This is a good moment to remove them.
		_, err = tx.ExecContext(ctx, `DELETE FROM credentials WHERE kind = 'session' AND id NOT IN (
			SELECT c.id FROM credentials c JOIN users u ON u.id = c.user_id WHERE `+liveCredential+`)`,
			saveTime(c.CreatedAt), saveTime(c.CreatedAt.Add(-SessionIdle)))

		return err
	})

	if errors.Is(err, ErrNotFound) {
		return Credential{}, ErrNoCredential
	}

	return c, err
}

// UseCredential finds the sign-in with this secret, and remembers that it was used.
func (a *Accounts) UseCredential(ctx context.Context, secretHash string, now time.Time) (user User, c Credential, err error) {
	fields := append([]any{&user.ID, &user.Username, &user.Role, (*catalogTime)(&user.CreatedAt)}, credentialFields(&c)...)
	err = a.db.QueryRowContext(ctx, "SELECT u.id, u.username, u.role, u.created_at, "+credentialColumns+`
		FROM credentials c JOIN users u ON u.id = c.user_id WHERE c.secret_hash = ? AND `+liveCredential,
		secretHash, saveTime(now), saveTime(now.Add(-SessionIdle))).Scan(fields...)

	if errors.Is(err, sql.ErrNoRows) {
		return User{}, Credential{}, ErrNoCredential
	}

	// A page with 50 covers makes 50 requests. Writing each time would be slow, so five minutes count as one use.
	if err != nil || now.Sub(c.LastUsedAt) < 5*time.Minute {
		return user, c, err
	}

	c.LastUsedAt = now.UTC().Truncate(time.Millisecond)
	result, err := a.db.ExecContext(ctx, "UPDATE credentials SET last_used_at = ? WHERE id = ?", saveTime(c.LastUsedAt), c.ID)

	// No row means that somebody ended this sign-in between the two questions.
	if err = mustAffect(result, err, "sign-in", c.ID); errors.Is(err, ErrNotFound) {
		return User{}, Credential{}, ErrNoCredential
	}

	return user, c, err
}

// Credentials gives the sign-ins of a user that work now, the newest first.
func (a *Accounts) Credentials(ctx context.Context, userID string, now time.Time) ([]Credential, error) {
	rows, err := a.db.QueryContext(ctx, `SELECT `+credentialColumns+`
		FROM credentials c JOIN users u ON u.id = c.user_id
		WHERE c.user_id = ? AND `+liveCredential+` ORDER BY c.created_at DESC, c.id DESC`,
		userID, saveTime(now), saveTime(now.Add(-SessionIdle)))

	return readRows(rows, err, func(row scanner) (Credential, error) {
		var c Credential
		err := row.Scan(credentialFields(&c)...)

		return c, err
	})
}

// EndCredential deletes one sign-in. The id of somebody else is ErrNotFound. The column revoked_at stays unused: a list of old devices helps nobody.
func (a *Accounts) EndCredential(ctx context.Context, userID, id string) error {
	result, err := a.db.ExecContext(ctx, "DELETE FROM credentials WHERE user_id = ? AND id = ?", userID, id)

	return mustAffect(result, err, "sign-in", id)
}

// ChangePassword saves the new hash and ends all browsers of the user but the one with keepID. When the password is not oldHash any more, the error is
// ErrNoCredential.
func (a *Accounts) ChangePassword(ctx context.Context, userID, oldHash, newHash, keepID string) error {
	err := inTx(ctx, a.db, false, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, "UPDATE users SET password_hash = ? WHERE id = ? AND password_hash = ?", newHash, userID, oldHash)

		if err := mustAffect(result, err, "user", userID); err != nil {
			return err
		}

		_, err = tx.ExecContext(ctx, "DELETE FROM credentials WHERE user_id = ? AND kind = 'session' AND id <> ?", userID, keepID)

		return err
	})

	if errors.Is(err, ErrNotFound) {
		return ErrNoCredential
	}

	return err
}

// ResetOwnerPassword saves the new hash, lets a disabled owner in again, and ends every sign-in of the owner. It gives the user name, because people forget that too.
func (a *Accounts) ResetOwnerPassword(ctx context.Context, newHash string) (username string, err error) {
	err = inTx(ctx, a.db, false, func(tx *sql.Tx) error {
		var id string
		// There is only one owner today. LIMIT 1 keeps the answer clear if there are ever two.
		err := tx.QueryRowContext(ctx, `UPDATE users SET password_hash = ?, disabled_at = NULL
			WHERE id = (SELECT id FROM users WHERE role = 'owner' ORDER BY created_at, id LIMIT 1)
			RETURNING id, username`, newHash).Scan(&id, &username)

		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}

		if err != nil {
			return err
		}

		_, err = tx.ExecContext(ctx, "DELETE FROM credentials WHERE user_id = ?", id)

		return err
	})

	return username, err
}
