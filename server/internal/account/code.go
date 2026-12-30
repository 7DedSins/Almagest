package account

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// typedCode removes what people type between the groups of a code.
var typedCode = strings.NewReplacer("-", "", " ", "", "\t", "", "\r", "", "\n", "")

// newCode gives four groups of five characters, for example "K7QMX-2RVTA-PLN4C-WZ3HD".
func newCode() string {
	// rand.Text uses 32 characters: A to Z and 2 to 7. Twenty of them have 32 x 32 x ... x 32 possibilities, too many to guess.
	code := rand.Text()[:20]

	return code[:5] + "-" + code[5:10] + "-" + code[10:15] + "-" + code[15:]
}

// hashCode gives the SHA-256 of a code. " k7qmx 2rvta-pln4c-wz3hd" has the same one as the code above.
func hashCode(typed string) string {
	return hashText(strings.ToUpper(typedCode.Replace(typed)))
}

// hashText gives the SHA-256 of a random secret as text. A plain hash is enough for those. The slow Argon2 is for passwords, because people choose words that can be guessed.
func hashText(text string) string {
	sum := sha256.Sum256([]byte(text))

	return hex.EncodeToString(sum[:])
}
