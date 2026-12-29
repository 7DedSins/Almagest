package meta

import (
	"bytes"
	"strconv"
	"strings"
)

// This file reads the values of a PDF. They look a little like JSON:
//
//	<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /Title (Dune) >>
//
// << >> is a dictionary, [ ] a list, /Type a name, (Dune) a string, and 3 0 R means "look at piece 3".
// A value in Go is nil, bool, int64, float64, []any or one of the types below.

// pdfName is a name such as /Pages, with the slash left out.
type pdfName string

// pdfString holds the bytes of a string before any character decoding.
type pdfString string

// pdfDict is a dictionary. When a name is there twice, the first one counts.
type pdfDict map[string]any

// pdfRef names another piece, for example 12 0 R.
type pdfRef struct {
	number, generation int64
}

// pdfParser reads the values of a PDF one after the other: "<< /Count 12 >>" is a dictionary with one name and one number.
type pdfParser struct {
	data    []byte // What is not read yet.
	end     int64  // The place in the file where data ends.
	nesting int    // How many lists may still be opened inside each other. Without this, a million "[" would use up the memory.
}

// place is the place in the file where the parser is now. With 10 bytes left before place 500, that is 490.
func (p *pdfParser) place() int64 {
	return p.end - int64(len(p.data))
}

// pdfSpace is the set of six bytes that PDF treats as space.
func pdfSpace(b byte) bool {
	return b == 0 || b == '\t' || b == '\n' || b == '\f' || b == '\r' || b == ' '
}

// pdfEnd tells where a word or name stops. A delimiter belongs to the next token.
func pdfEnd(b byte) bool {
	return pdfSpace(b) || strings.IndexByte("()<>[]{}/%", b) >= 0
}

// skip leaves the next token at the front, skipping spaces and comments.
func (p *pdfParser) skip() {
	for len(p.data) > 0 {
		switch {
		case pdfSpace(p.data[0]):
			p.data = p.data[1:]
		case p.data[0] == '%':
			end := bytes.IndexAny(p.data, "\r\n")

			if end < 0 {
				end = len(p.data)
			}

			p.data = p.data[end:]
		default:
			return
		}
	}
}

// word reads letters and digits up to the next space or bracket: "obj" from "obj<<". It gives "" when there is a bracket at once.
func (p *pdfParser) word() string {
	p.skip()
	end := 0

	for end < len(p.data) && !pdfEnd(p.data[end]) {
		end++
	}

	word := string(p.data[:end])
	p.data = p.data[end:]
	return word
}

// integer reads a signed decimal integer, without looking for a reference.
func (p *pdfParser) integer() (int64, bool) {
	n, err := strconv.ParseInt(p.word(), 10, 64)
	return n, err == nil
}

// value reads one value. ok is false when it is wrong or when the data ends in the middle.
func (p *pdfParser) value() (any, bool) {
	p.skip()

	if len(p.data) == 0 {
		return nil, false
	}

	switch p.data[0] {
	case '/':
		p.data = p.data[1:]
		end := 0

		for end < len(p.data) && !pdfEnd(p.data[end]) {
			end++
		}

		name := p.data[:end]
		p.data = p.data[end:]
		return decodePDFName(name), true
	case '(':
		return p.literal()
	case '<':
		if !bytes.HasPrefix(p.data, []byte("<<")) {
			return p.hexString()
		}

		return p.container(true)
	case '[':
		return p.container(false)
	}

	word := p.word()

	switch word {
	case "null":
		return nil, true
	case "true", "false":
		return word == "true", true
	}

	if number, err := strconv.ParseInt(word, 10, 64); err == nil {
		// "12 0 R" is a reference, and "12 0 7" are three numbers. A copy of the parser looks ahead. When there is no R, the parser itself still stands
		// behind the 12.
		next := *p

		if generation, ok := next.integer(); ok && next.word() == "R" {
			*p = next
			return pdfRef{number, generation}, true
		}

		return number, true
	}

	// ParseFloat also accepts exponents and other forms that PDF does not use.
	if strings.Trim(strings.TrimLeft(word, "+-"), "0123456789") != "." {
		return nil, false
	}

	number, err := strconv.ParseFloat(word, 64)
	return number, err == nil
}

// container reads a list up to ] or a dictionary up to >>. The values inside can be lists again, so this function and value call each other.
func (p *pdfParser) container(dict bool) (any, bool) {
	if p.nesting == 0 {
		return nil, false
	}

	p.nesting--
	defer func() { p.nesting++ }()
	var list []any
	var entries pdfDict
	end := "]"

	if dict {
		entries = make(pdfDict)
		end = ">>"
	}

	p.data = p.data[len(end):]

	for {
		p.skip()

		if bytes.HasPrefix(p.data, []byte(end)) {
			p.data = p.data[len(end):]

			if dict {
				return entries, true
			}

			return list, true
		}

		var key pdfName

		if dict {
			if len(p.data) == 0 || p.data[0] != '/' {
				return nil, false
			}

			name, _ := p.value()
			key = name.(pdfName)
		}

		value, ok := p.value()

		if !ok {
			return nil, false
		}

		if !dict {
			list = append(list, value)
		} else if _, exists := entries[string(key)]; !exists {
			entries[string(key)] = value
		}
	}
}

// pdfHex gives 7 for '7', 10 for 'a' or 'A', and -1 for a byte that is no digit.
// lower is the small letter: in ASCII, 'A' and 'a' differ only in the bit 0x20.
func pdfHex(b byte) int {
	lower := b | 0x20

	switch {
	case '0' <= b && b <= '9':
		return int(b - '0')
	case 'a' <= lower && lower <= 'f':
		return int(lower-'a') + 10
	}

	return -1
}

// decodePDFName turns #50 into P and copies a bad escape as it stands.
func decodePDFName(data []byte) pdfName {
	var name strings.Builder

	for i := 0; i < len(data); i++ {
		b := data[i]

		if b == '#' && i+2 < len(data) {
			hi, lo := pdfHex(data[i+1]), pdfHex(data[i+2])

			if hi >= 0 && lo >= 0 {
				b = byte(hi*16 + lo)
				i += 2
			}
		}

		name.WriteByte(b)
	}

	return pdfName(name.String())
}

// hexString reads two hex digits per byte. A last digit such as C gives 0xc0.
func (p *pdfParser) hexString() (any, bool) {
	var out strings.Builder
	hi := -1
	p.data = p.data[1:]

	for i, b := range p.data {
		switch {
		case b == '>':
			if hi >= 0 {
				out.WriteByte(byte(hi * 16))
			}

			p.data = p.data[i+1:]
			return pdfString(out.String()), true
		case pdfSpace(b):
			continue
		}

		digit := pdfHex(b)

		if digit < 0 {
			return nil, false
		}

		if hi < 0 {
			hi = digit
		} else {
			out.WriteByte(byte(hi*16 + digit))
			hi = -1
		}
	}

	p.data = nil
	return nil, false
}

// literal reads a string such as (Dune). Brackets may stand inside when they come in pairs: (Dune (1965)) is one string.
func (p *pdfParser) literal() (any, bool) {
	var out strings.Builder
	depth := 1
	p.data = p.data[1:]

	for len(p.data) > 0 {
		b := p.data[0]
		p.data = p.data[1:]

		switch b {
		case '(':
			depth++
		case ')':
			depth--

			if depth == 0 {
				return pdfString(out.String()), true
			}
		case '\\':
			if len(p.data) == 0 {
				return nil, false
			}

			escaped, keep := p.escape()

			if keep {
				out.WriteByte(escaped)
			}

			continue
		}

		out.WriteByte(b)
	}

	return nil, false
}

// escape reads what stands behind a backslash: \) is a bracket that does not end the string, and \101 is the letter with the octal number 101, "A".
// keep is false for a backslash at the end of a line, which only joins two lines.
func (p *pdfParser) escape() (letter byte, keep bool) {
	b := p.data[0]
	p.data = p.data[1:]

	switch b {
	case '\r', '\n':
		if b == '\r' && len(p.data) > 0 && p.data[0] == '\n' {
			p.data = p.data[1:]
		}

		return 0, false
	case 'n':
		return '\n', true
	case 'r':
		return '\r', true
	case 't':
		return '\t', true
	case 'b':
		return '\b', true
	case 'f':
		return '\f', true
	}

	if '0' <= b && b <= '7' {
		b -= '0'

		for i := 0; i < 2 && len(p.data) > 0 && '0' <= p.data[0] && p.data[0] <= '7'; i++ {
			b = b*8 + (p.data[0] - '0')
			p.data = p.data[1:]
		}
	}

	return b, true
}
