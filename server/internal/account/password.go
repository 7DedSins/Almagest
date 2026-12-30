package account

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// The cost of one password. Whoever steals the database must pay it for every guess.
// These numbers are saved with each hash, so they can grow later and old passwords still work.
const (
	passwordMemory  = 64 * 1024 // In KiB, so this is 64 MB.
	passwordRounds  = 3
	passwordThreads = 1
	saltSize        = 16
	hashSize        = 32
)

var errPasswordHash = errors.New("the saved password hash is damaged")

// passwordSlot has room for one value, so there is one calculation at a time in the whole program.
// Ten at once would take 640 MB, and the strict compose file gives 512 MB.
var passwordSlot = make(chan struct{}, 1)

// HashPassword gives the text to save: "$argon2id$v=19$m=65536,t=3,p=1$" with the salt, another "$" and the hash behind it.
func HashPassword(ctx context.Context, password string) (string, error) {
	// The salt is random, so two people with the same password get different texts. rand.Read never gives an error.
	salt := make([]byte, saltSize)
	rand.Read(salt)
	hash, err := passwordKey(ctx, password, salt, passwordMemory, passwordRounds, passwordThreads, hashSize)

	if err != nil {
		return "", err
	}

	return passwordText(salt, hash), nil
}

// passwordText writes a hash with today's numbers in front.
func passwordText(salt, hash []byte) string {
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", passwordMemory, passwordRounds, passwordThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(hash))
}

// CheckPassword says whether this is the password behind a saved text. A damaged text is an error and not a wrong password.
func CheckPassword(ctx context.Context, password, saved string) (bool, error) {
	// parts is ["", "argon2id", "v=19", "m=65536,t=3,p=1", salt, hash]. The first one is empty because the text begins with "$".
	parts := strings.Split(saved, "$")

	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != "v=19" {
		return false, errPasswordHash
	}

	var memory, rounds uint32
	var threads uint8
	_, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &rounds, &threads)

	// Sscanf ignores what follows, as in "m=8,t=1,p=1,x=1". Writing the numbers again and comparing finds that.
	// The limits keep a damaged text from asking for hours of work, or for numbers that stop the program.
	if err != nil || parts[3] != fmt.Sprintf("m=%d,t=%d,p=%d", memory, rounds, threads) ||
		memory < 8 || memory > 1024*1024 || rounds < 1 || rounds > 100 || threads < 1 || threads > 16 {
		return false, errPasswordHash
	}

	salt, err := decodePart(parts[4], 8)

	if err != nil {
		return false, err
	}

	want, err := decodePart(parts[5], 16)

	if err != nil {
		return false, err
	}

	got, err := passwordKey(ctx, password, salt, memory, rounds, threads, uint32(len(want)))

	if err != nil {
		return false, err
	}

	// This comparison always takes the same time, so its speed does not tell how many bytes were right.
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// decodePart reads the salt or the hash, which have at most 64 bytes.
func decodePart(text string, minSize int) ([]byte, error) {
	data, err := base64.RawStdEncoding.DecodeString(text)

	// DecodeString skips line ends. Writing the bytes again and comparing finds them.
	if err != nil || len(data) < minSize || len(data) > 64 || base64.RawStdEncoding.EncodeToString(data) != text {
		return nil, errPasswordHash
	}

	return data, nil
}

// passwordKey does the slow calculation. It waits for its turn, but not longer than ctx.
func passwordKey(ctx context.Context, password string, salt []byte, memory, rounds uint32, threads uint8, size uint32) ([]byte, error) {
	select {
	case passwordSlot <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	defer func() { <-passwordSlot }()

	// When the slot is free and ctx has ended, select takes one of the two by chance.
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return argon2.IDKey([]byte(password), salt, rounds, memory, threads, size), nil
}
