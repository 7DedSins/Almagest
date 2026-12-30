// Package account has the rules for accounts: who may make the first one, and how passwords are saved.
package account

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// CodeTime is how long a setup code is valid.
const CodeTime = time.Hour

// These two texts are shown to people, so they are full sentences.
var (
	ErrUsername = errors.New("A user name has 1 to 64 letters (a to z), digits, or the signs . _ - @")
	ErrPassword = errors.New("A password has at least 8 characters and at most 1024 bytes, and it is not the user name")
)

// Service makes accounts. The server and the command "almagest setup" each have one, on the same database.
type Service struct {
	accounts *store.Accounts
	now      func() time.Time
}

// New wants a database that is open and upgraded. now is nil, except in tests that need their own clock.
func New(accounts *store.Accounts, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}

	return &Service{accounts: accounts, now: now}
}

// SetupNeeded is true until the owner account exists.
func (s *Service) SetupNeeded(ctx context.Context) (bool, error) {
	hasOwner, err := s.accounts.HasOwner(ctx)

	return !hasOwner, err
}

// NewSetupCode gives a code such as "K7QMX-2RVTA-PLN4C-WZ3HD". Only its hash is saved, so nobody can show it a second time.
// A new code ends the one before. With an account, the error is store.ErrOwnerExists.
func (s *Service) NewSetupCode(ctx context.Context) (string, error) {
	code := newCode()
	now := s.now()

	if err := s.accounts.SaveSetupCode(ctx, hashCode(code), now, now.Add(CodeTime)); err != nil {
		return "", err
	}

	return code, nil
}

// CreateOwner makes the first account and uses up the code. A bad name or password does not use it up.
func (s *Service) CreateOwner(ctx context.Context, code, username, password string) (store.User, error) {
	codeHash := hashCode(code)

	// The code comes first. Without a good one, nobody can keep the server busy with slow password work.
	if err := s.accounts.CheckSetupCode(ctx, codeHash, s.now()); err != nil {
		return store.User{}, err
	}

	if !validUsername(username) {
		return store.User{}, ErrUsername
	}

	if !validPassword(username, password) {
		return store.User{}, ErrPassword
	}

	passwordHash, err := HashPassword(ctx, password)

	if err != nil {
		return store.User{}, err
	}

	// The clock is read again: the code can end while the password waits for its turn.
	return s.accounts.CreateOwner(ctx, codeHash, s.now(), username, passwordHash)
}

// validPassword is the rule for new passwords. Old ones are never checked against it.
func validPassword(username, password string) bool {
	// len counts bytes and RuneCountInString counts characters. For the letter a with two dots, they give 2 and 1.
	// EqualFold treats "Anna" and "anna" as equal.
	return len(password) <= 1024 && utf8.RuneCountInString(password) >= 8 && !strings.EqualFold(password, username)
}

// UsernameKey gives "anna" for "Anna" and "" for every invalid name.
func UsernameKey(username string) string {
	if !validUsername(username) {
		return ""
	}

	return strings.ToLower(username)
}

func validUsername(username string) bool {
	const allowed = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-@"

	// Trim removes allowed characters from both ends until it meets another one. "anna" becomes "", and "an na" becomes " ".
	return len(username) >= 1 && len(username) <= 64 && strings.Trim(username, allowed) == ""
}
