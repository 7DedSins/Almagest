package account

import (
	"context"
	"crypto/rand"
	"math/big"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// NewAppPassword saves the hash and gives the app password in four groups of four.
func (s *Service) NewAppPassword(ctx context.Context, user store.User, label string) (password string, c store.Credential, err error) {
	if !store.ValidName(label) {
		return "", c, ErrLabel
	}

	_, hash, err := s.accounts.UserByName(ctx, user.Username)

	if err != nil {
		return "", c, err
	}

	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	bound := big.NewInt(int64(len(alphabet)))
	var letters [16]byte

	for i := range letters {
		// rand.Int picks each index with the same chance.
		index, err := rand.Int(rand.Reader, bound)

		if err != nil {
			return "", c, err
		}

		letters[i] = alphabet[index.Int64()]
	}

	raw := string(letters[:])
	c = store.Credential{UserID: user.ID, Kind: store.KindAppPassword, Label: label, CreatedAt: s.now()}
	c, err = s.accounts.AddCredential(ctx, c, hashText(raw), hash)

	if err != nil {
		return "", c, err
	}

	return raw[:4] + "-" + raw[4:8] + "-" + raw[8:12] + "-" + raw[12:], c, nil
}

// UseAppPassword accepts spaces, dashes and capitals in the password from an app.
func (s *Service) UseAppPassword(ctx context.Context, username, password string) (store.User, store.Credential, error) {
	raw := strings.NewReplacer("-", "", " ", "").Replace(strings.ToLower(password))
	user, c, err := s.Use(ctx, raw)

	if err != nil {
		return store.User{}, store.Credential{}, err
	}

	if c.Kind != store.KindAppPassword || UsernameKey(user.Username) != UsernameKey(username) {
		return store.User{}, store.Credential{}, store.ErrNoCredential
	}

	return user, c, nil
}
