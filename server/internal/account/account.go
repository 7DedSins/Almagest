// Package account has the rules for accounts: who may make the first one, and how passwords are saved.
package account

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// These texts are shown to people.
var (
	ErrEmail    = errors.New("This is not an email address")
	ErrUsername = errors.New("A user name has 1 to 64 letters (a to z), digits, or the signs . _ - @")
	ErrPassword = errors.New("A password has at least 8 characters and at most 1024 bytes, and it is not the user name")
)

// Service makes accounts. The server and password reset command use the same database.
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

// CreateOwner makes the first account.
func (s *Service) CreateOwner(ctx context.Context, username, email, password string) (store.User, error) {
	needed, err := s.SetupNeeded(ctx)

	if err != nil {
		return store.User{}, err
	}

	// An existing owner closes setup before the slow password work.
	if !needed {
		return store.User{}, store.ErrOwnerExists
	}

	if !validUsername(username) {
		return store.User{}, ErrUsername
	}

	if !validPassword(username, password) {
		return store.User{}, ErrPassword
	}

	email = strings.TrimSpace(email)

	if !validEmail(email) {
		return store.User{}, ErrEmail
	}

	passwordHash, err := HashPassword(ctx, password)

	if err != nil {
		return store.User{}, err
	}

	return s.accounts.CreateOwner(ctx, s.now(), username, email, passwordHash)
}

// SetEmail saves the caller's address and returns the updated account.
func (s *Service) SetEmail(ctx context.Context, userID, email string) (store.User, error) {
	email = strings.TrimSpace(email)

	if !validEmail(email) {
		return store.User{}, ErrEmail
	}

	return s.accounts.SetEmail(ctx, userID, email)
}

func validEmail(email string) bool {
	if email == "" {
		return true
	}

	// "a@b@c" splits into "a" and "b@c". An @ left in the second part makes it invalid.
	local, domain, found := strings.Cut(email, "@")

	if len(email) > 254 || !found || local == "" || domain == "" || strings.Contains(domain, "@") {
		return false
	}

	for _, char := range email {
		if unicode.IsSpace(char) || !unicode.IsPrint(char) {
			return false
		}
	}

	return true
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
