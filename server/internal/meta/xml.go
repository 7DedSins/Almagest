// Package meta reads what a book says about itself: title, author, language and more. Strangers made these files, so every text has a limit, and
// everything that comes out is clean text without control codes.
package meta

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
)

// declarationStart matches only an XML declaration at the start, up to its closing ?.
const declarationStart = "^<\\?xml[ \t\r\n][^?]*"

var declaration = regexp.MustCompile(declarationStart + "\\?>")
var declarationHead = regexp.MustCompile(declarationStart)
var encodingName = regexp.MustCompile("[ \t\r\n]encoding[ \t\r\n]*=[ \t\r\n]*(?:\"([^\"]*)\"|'([^']*)')")

// walkXML goes through one XML text and calls visit for each piece: for "<title>Dune</title>" that is a start tag, the text "Dune" and an end tag. All
// names are in small letters, because old books write <dc:Title>. When visit gives false, it has seen enough, and the walk ends without an error.
// part is the name of the text inside the book, for the error.
func walkXML(data []byte, part string, limits bookfile.Limits, visit func(xml.Token) bool) error {
	data, err := xmlUTF8(data, part)

	if err != nil {
		return err
	}

	decoder := xml.NewDecoder(bytes.NewReader(data))
	// Not strict means: a single "&" in "Tom & Jerry" is an ordinary sign and no mistake.
	decoder.Strict = false
	// An entity is a short name for a text, such as &eacute; for "é". This list has the ones from web pages, because many books use them. A document can
	// also define its own, and hostile ones make a gigabyte out of a few lines or name a file of this computer. Go's decoder ignores those definitions.
	decoder.Entity = xml.HTMLEntity
	depth := 0

	for count := 0; ; count++ {
		token, err := decoder.Token()

		if err == io.EOF {
			return nil
		}

		if err != nil {
			return &bookfile.BookError{Kind: bookfile.ErrBroken, Part: part, Detail: "its xml cannot be read"}
		}

		if _, ok := token.(xml.StartElement); ok {
			depth++
		}

		if count >= limits.Tokens || depth > limits.Depth {
			return &bookfile.BookError{Kind: bookfile.ErrLimit, Part: part, Detail: "its xml has too many tags or pieces"}
		}

		switch token := token.(type) {
		case xml.StartElement:
			token.Name.Local = strings.ToLower(token.Name.Local)

			for i := range token.Attr {
				token.Attr[i].Name.Local = strings.ToLower(token.Attr[i].Name.Local)
			}

			if !visit(token) {
				return nil
			}
		case xml.EndElement:
			depth--
			token.Name.Local = strings.ToLower(token.Name.Local)

			if !visit(token) {
				return nil
			}
		case xml.CharData:
			if !visit(token) {
				return nil
			}
		}
	}
}

// xmlUTF8 turns the letters of an XML text into UTF-8, the only ones that Go's decoder reads. It also takes away what the decoder would refuse: the first
// line <?xml version="1.1"?> and control codes.
func xmlUTF8(data []byte, part string) ([]byte, error) {
	switch {
	// UTF-16 has two bytes for each letter. A mark at the start, or the "<" with its empty second byte, shows which of the two comes first.
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}):
		data = decodeUTF16(data[2:], binary.LittleEndian)
	case bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		data = decodeUTF16(data[2:], binary.BigEndian)
	case bytes.HasPrefix(data, []byte{0x3c, 0}):
		data = decodeUTF16(data, binary.LittleEndian)
	case bytes.HasPrefix(data, []byte{0, 0x3c}):
		data = decodeUTF16(data, binary.BigEndian)
	default:
		head := bytes.TrimPrefix(data[:min(200, len(data))], []byte{0xef, 0xbb, 0xbf})
		fields := encodingName.FindSubmatch(declarationHead.Find(head))

		if fields != nil {
			name := string(fields[1]) + string(fields[2])

			switch strings.ToLower(name) {
			case "iso-8859-1", "latin1", "iso-8859-15", "windows-1252", "cp1252":
				data = decode1252(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
			case "utf-8", "us-ascii", "utf-16":
			default:
				return nil, &bookfile.BookError{Kind: bookfile.ErrBroken, Part: part,
					Detail: fmt.Sprintf("it uses the letters of %q, which Almagest cannot read", name)}
			}
		}
	}

	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})

	if span := declaration.FindIndex(data); span != nil {
		data = data[span[1]:]
	}

	// Ranging over bad UTF-8 gives U+FFFD for each bad byte.
	return []byte(strings.Map(func(char rune) rune {
		if char < 0x20 && char != '\t' && char != '\n' && char != '\r' {
			return ' '
		}

		return char
	}, string(data))), nil
}

// decodeUTF16 reads pairs of bytes in their given order. A last byte on its own becomes U+FFFD.
func decodeUTF16(data []byte, order binary.ByteOrder) []byte {
	words := make([]uint16, 0, (len(data)+1)/2)

	for len(data) >= 2 {
		words = append(words, order.Uint16(data))
		data = data[2:]
	}

	if len(data) != 0 {
		words = append(words, 0xfffd)
	}

	return []byte(string(utf16.Decode(words)))
}

// letters1252 has the signs for the bytes 0x80 to 0x9f in the old alphabet of Windows, for example the euro sign for 0x80 and a curved quotation mark for
// 0x93. Five bytes have no sign. They are written as numbers here, so that no editor can damage them.
var letters1252 = [32]rune{
	'\u20ac', '\ufffd', '\u201a', '\u0192', '\u201e', '\u2026', '\u2020', '\u2021',
	'\u02c6', '\u2030', '\u0160', '\u2039', '\u0152', '\ufffd', '\u017d', '\ufffd',
	'\ufffd', '\u2018', '\u2019', '\u201c', '\u201d', '\u2022', '\u2013', '\u2014',
	'\u02dc', '\u2122', '\u0161', '\u203a', '\u0153', '\ufffd', '\u017e', '\u0178',
}

// decode1252 reads the old Western alphabet of Windows. Apart from the 32 signs above, each byte is the number of its letter: 0xe9 is U+00E9, "é".
func decode1252(data []byte) []byte {
	var text strings.Builder

	for _, b := range data {
		char := rune(b)

		if b >= 0x80 && b <= 0x9f {
			char = letters1252[b-0x80]
		}

		text.WriteRune(char)
	}

	return []byte(text.String())
}

// attribute gives the first value with this local name, or an empty string.
func attribute(tag xml.StartElement, name string) string {
	for _, attr := range tag.Attr {
		if attr.Name.Local == name {
			return attr.Value
		}
	}

	return ""
}
