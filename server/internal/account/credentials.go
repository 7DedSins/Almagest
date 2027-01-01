package account

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/7DedSins/Almagest/server/internal/store"
)

var (
	// ErrWrongPassword is the same for an unknown name and for a wrong password. Nobody can find out who has an account.
	ErrWrongPassword = errors.New("The user name or the password is wrong")
	// ErrLabel is about the name of a device, for example "Galaxy S23".
	ErrLabel = errors.New("A name has 1 to 100 characters")
)

// secretPrefix begins every secret. People and programs that look for forgotten passwords can then see what they found.
var secretPrefix = map[string]string{store.KindSession: "alm_web_", store.KindAppToken: "alm_app_", store.KindScanToken: "alm_scan_"}

// nobodysHash has today's numbers, and no password fits. Checking it takes as long as for a real account.
var nobodysHash = passwordText(make([]byte, saltSize), make([]byte, hashSize))

// SignIn checks the password and makes a session or an app token. The secret is given out only here.
func (s *Service) SignIn(ctx context.Context, username, password, kind, label string) (secret string, user store.User, c store.Credential, err error) {
	// The web page has no name for a browser.
	if kind == store.KindSession && label == "" {
		label = "Browser"
	}

	if !store.ValidName(label) {
		return "", user, c, ErrLabel
	}

	user, hash, err := s.accounts.UserByName(ctx, username)
	unknown := errors.Is(err, store.ErrNotFound)

	if unknown {
		// Without this work, a quick answer would tell that the name does not exist.
		hash = nobodysHash
	} else if err != nil {
		return "", user, c, err
	}

	right, err := CheckPassword(ctx, password, hash)

	if err != nil {
		return "", user, c, err
	}

	if unknown || !right {
		return "", user, c, ErrWrongPassword
	}

	secret, c, err = s.addCredential(ctx, user.ID, kind, label, hash)

	return secret, user, c, err
}

// NewScanToken makes a token that can start scans and do nothing else.
func (s *Service) NewScanToken(ctx context.Context, user store.User, label string) (secret string, c store.Credential, err error) {
	if !store.ValidName(label) {
		return "", c, ErrLabel
	}

	_, hash, err := s.accounts.UserByName(ctx, user.Username)

	if err != nil {
		return "", c, err
	}

	return s.addCredential(ctx, user.ID, store.KindScanToken, label, hash)
}

// addCredential makes a secret such as "alm_app_" and 26 random characters, and saves its hash.
func (s *Service) addCredential(ctx context.Context, userID, kind, label, passwordHash string) (string, store.Credential, error) {
	c := store.Credential{UserID: userID, Kind: kind, Label: label, CreatedAt: s.now()}

	if kind == store.KindSession {
		c.ExpiresAt = c.CreatedAt.Add(store.SessionMax)
	}

	secret := secretPrefix[kind] + rand.Text()
	c, err := s.accounts.AddCredential(ctx, c, hashText(secret), passwordHash)

	if errors.Is(err, store.ErrNoCredential) {
		// The password was changed in the last second.
		return "", c, ErrWrongPassword
	}

	if err != nil {
		return "", c, err
	}

	return secret, c, nil
}

// Use finds out who has this secret. The error is store.ErrNoCredential when nobody has it, or not any more.
func (s *Service) Use(ctx context.Context, secret string) (store.User, store.Credential, error) {
	return s.accounts.UseCredential(ctx, hashText(secret), s.now())
}

// Credentials gives working sign-ins and expired API keys of one user.
func (s *Service) Credentials(ctx context.Context, userID string) ([]store.Credential, error) {
	return s.accounts.Credentials(ctx, userID, s.now())
}

// End ends one sign-in of a user.
func (s *Service) End(ctx context.Context, userID, id string) error {
	return s.accounts.EndCredential(ctx, userID, id)
}

// ChangePassword also ends all other browsers of the user. keepID is the sign-in that asked for it. Apps stay signed in.
func (s *Service) ChangePassword(ctx context.Context, user store.User, keepID, oldPassword, newPassword string) error {
	_, oldHash, err := s.accounts.UserByName(ctx, user.Username)

	if err != nil {
		return err
	}

	right, err := CheckPassword(ctx, oldPassword, oldHash)

	if err != nil {
		return err
	}

	if !right {
		return ErrWrongPassword
	}

	if !validPassword(user.Username, newPassword) {
		return ErrPassword
	}

	newHash, err := HashPassword(ctx, newPassword)

	if err != nil {
		return err
	}

	err = s.accounts.ChangePassword(ctx, user.ID, oldHash, newHash, keepID)

	if errors.Is(err, store.ErrNoCredential) {
		// Somebody else changed it in the last second.
		return ErrWrongPassword
	}

	return err
}

// ResetPassword gives the owner a new random password and ends all sign-ins of the owner. Without an owner the error is store.ErrNotFound.
func (s *Service) ResetPassword(ctx context.Context) (username, password string, err error) {
	// A password like "K7QMX-2RVTA-PLN4C-WZ3HD" is easy to copy by hand.
	password = newCode()
	hash, err := HashPassword(ctx, password)

	if err != nil {
		return "", "", err
	}

	username, err = s.accounts.ResetOwnerPassword(ctx, hash)

	if err != nil {
		return "", "", err
	}

	return username, password, nil
}

// NewAPIKey saves a scoped app token and gives its secret once.
func (s *Service) NewAPIKey(ctx context.Context, user store.User, label, scopes string, days int) (string, store.Credential, error) {
	if !store.ValidName(label) {
		return "", store.Credential{}, ErrLabel
	}

	_, hash, err := s.accounts.UserByName(ctx, user.Username)

	if err != nil {
		return "", store.Credential{}, err
	}

	c := store.Credential{UserID: user.ID, Kind: store.KindAppToken, Label: label, Scopes: scopes, CreatedAt: s.now()}

	if days != 0 {
		c.ExpiresAt = c.CreatedAt.Add(time.Duration(days) * 24 * time.Hour)
	}

	secret := "alm_key_" + rand.Text()
	c, err = s.accounts.AddCredential(ctx, c, hashText(secret), hash)

	return secret, c, err
}

func (s *Service) RenewAPIKey(ctx context.Context, userID, id string) (string, store.Credential, error) {
	secret := "alm_key_" + rand.Text()
	c, err := s.accounts.RenewAPIKey(ctx, userID, id, hashText(secret), s.now())

	return secret, c, err
}

func (s *Service) SecurityCounts(ctx context.Context) (signIns, apiKeys, apiKeysWithoutEnd int, err error) {
	return s.accounts.SecurityCounts(ctx, s.now())
}
