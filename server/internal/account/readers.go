package account

import (
	"context"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// Users gives all accounts, the owner first.
func (s *Service) Users(ctx context.Context) ([]store.Account, error) {
	return s.accounts.Users(ctx)
}

// AddReader gives the new password once. Only its hash is saved.
func (s *Service) AddReader(ctx context.Context, username string) (store.Account, string, error) {
	if !validUsername(username) {
		return store.Account{}, "", ErrUsername
	}

	password := newCode()
	hash, err := HashPassword(ctx, password)

	if err != nil {
		return store.Account{}, "", err
	}

	user, err := s.accounts.AddReader(ctx, s.now(), username, hash)

	if err != nil {
		return store.Account{}, "", err
	}

	return user, password, nil
}

// NewReaderPassword gives a new password and ends every sign-in of this reader.
func (s *Service) NewReaderPassword(ctx context.Context, id string) (store.Account, string, error) {
	// A missing account or an owner needs no slow password work.
	if err := s.accounts.CheckReader(ctx, id); err != nil {
		return store.Account{}, "", err
	}

	password := newCode()
	hash, err := HashPassword(ctx, password)

	if err != nil {
		return store.Account{}, "", err
	}

	user, err := s.accounts.SetReaderPassword(ctx, id, hash)

	if err != nil {
		return store.Account{}, "", err
	}

	return user, password, nil
}

// SetBlocked shuts a reader out, or lets the reader in again. The places in the books stay in both cases.
func (s *Service) SetBlocked(ctx context.Context, id string, blocked bool) (store.Account, error) {
	return s.accounts.SetBlocked(ctx, id, s.now(), blocked)
}

// DeleteReader deletes a blocked reader for ever, with all places.
func (s *Service) DeleteReader(ctx context.Context, id string) error {
	return s.accounts.DeleteReader(ctx, id)
}
