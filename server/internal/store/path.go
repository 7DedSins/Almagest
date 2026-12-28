package store

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// EncodePath turns the name of a file into text that is always valid UTF-8, for the path columns.
// Linux allows names with any bytes. "caf\xe9.epub", with the single byte E9, is not valid UTF-8,
// so it is saved as the readable text caf\xE9.epub: a backslash, an x and two digits.
// "Herbert/100% Cotton.epub" and other ordinary names stay as they are.
func EncodePath(name string) string {
	const hex = "0123456789ABCDEF"
	var saved strings.Builder

	for len(name) > 0 {
		// For a name that starts with "é", r is that letter and size is 2, because it takes two bytes.
		r, size := utf8.DecodeRuneInString(name)

		switch {
		case r == '\\':
			// A real backslash becomes two, so it cannot be confused with the start of \xE9.
			saved.WriteString("\\\\")
		case r == utf8.RuneError && size == 1:
			// This is how Go reports a byte that is not valid UTF-8. A real "\uFFFD" in a name has size 3.
			// b is 0xE9. b>>4 is 14, the "E", and b&15 is 9, the "9".
			b := name[0]
			saved.WriteString("\\x")
			saved.WriteByte(hex[b>>4])
			saved.WriteByte(hex[b&15])
		default:
			saved.WriteString(name[:size])
		}

		name = name[size:]
	}

	return saved.String()
}

// DecodePath gives back the exact name, for opening the file: caf\xE9.epub becomes "caf\xe9.epub" with the byte E9.
// It returns an error for text that EncodePath does not write, for example one with a single backslash.
func DecodePath(saved string) (string, error) {
	var name strings.Builder
	// i is the place in saved. After the loop it is len(saved), or less when the text was wrong.
	i := 0

	for i < len(saved) {
		switch {
		case saved[i] != '\\':
			name.WriteByte(saved[i])
			i++
			continue
		case i+1 < len(saved) && saved[i+1] == '\\':
			name.WriteByte('\\')
			i += 2
			continue
		}

		if len(saved)-i < 4 || saved[i+1] != 'x' {
			break
		}

		// "E9" read as a base 16 number is 233, the byte 0xE9.
		value, err := strconv.ParseUint(saved[i+2:i+4], 16, 8)

		if err != nil {
			break
		}

		name.WriteByte(byte(value))
		i += 4
	}

	result := name.String()

	// \xe9 with a small e gives the same byte. One name must have one spelling, or the same file could be saved twice.
	if i == len(saved) && EncodePath(result) == saved {
		return result, nil
	}

	return "", fmt.Errorf("saved path %q is not one that Almagest writes", saved)
}
