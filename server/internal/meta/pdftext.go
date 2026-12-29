package meta

import (
	"encoding/binary"
	"encoding/xml"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
)

const (
	xmpDC  = "http://purl.org/dc/elements/1.1/"
	xmpRDF = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	xmpXML = "http://www.w3.org/XML/1998/namespace"
)

// pdfTitlePrefixes guesses which programs and addresses are mistaken for titles. Keep this list short.
var pdfTitlePrefixes = []string{"microsoft word", "microsoft powerpoint", "microsoft excel", "http://", "https://", "www."}

// pdfTitleExtensions guesses which file endings stand for file names. Keep this list short.
var pdfTitleExtensions = []string{
	"pdf", "doc", "docx", "odt", "rtf", "txt", "tex", "dvi", "ps", "eps", "indd", "qxd", "qxp", "pmd", "p65", "fm",
	"pub", "wpd", "ppt", "pptx", "xls", "xlsx", "html", "htm", "cdr", "ai", "tif", "tiff", "jpg",
}

// pdfTitlePlaceholders guesses which titles were filled in by a program. Keep this list short.
var pdfTitlePlaceholders = []string{
	"untitled", "unknown", "title", "no title", "none", "document", "layout", "slide", "scan",
	"unbenannt", "sans titre", "sin titulo", "senza titolo",
}

// pdfAuthorPlaceholders guesses which names stand for accounts or missing authors. Keep this list short.
var pdfAuthorPlaceholders = []string{
	"unknown", "unknown author", "author", "none", "n/a", "admin", "administrator", "user", "owner", "root", "guest",
	"windows user", "default", "microsoft",
}

// pdfDocAccents gives the letters for bytes 0x18 through 0x1f in PDFDocEncoding.
var pdfDocAccents = [...]rune{'\u02d8', '\u02c7', '\u02c6', '\u02d9', '\u02dd', '\u02db', '\u02da', '\u02dc'}

// pdfDocLetters gives the letters for bytes 0x80 through 0xa0 in PDFDocEncoding.
var pdfDocLetters = [...]rune{
	'\u2022', '\u2020', '\u2021', '\u2026', '\u2014', '\u2013', '\u0192', '\u2044',
	'\u2039', '\u203a', '\u2212', '\u2030', '\u201e', '\u201c', '\u201d', '\u2018',
	'\u2019', '\u201a', '\u2122', '\ufb01', '\ufb02', '\u0141', '\u0152', '\u0160',
	'\u0178', '\u017d', '\u0131', '\u0142', '\u0153', '\u0161', '\u017e', '\ufffd',
	'\u20ac',
}

// readText fills the text fields from XMP first. The PDF strings can fill gaps when no trailer has an Encrypt entry.
func (r *pdfReader) readText(root pdfDict, info *Info) {
	text := r.xmp(root["Metadata"])
	info.Title, info.Language, info.People = text.Title, text.Language, text.People

	if !r.encrypted() {
		r.fillPDFStrings(root, info)
	}

	info.SortTitle = cleanLine(sortTitle(info.Title, info.Language), r.limits.Line)
}

// encrypted checks all trailers for Encrypt. An older trailer can carry the entry even when the newest one has no copy.
func (r *pdfReader) encrypted() bool {
	for _, table := range r.tables {
		if _, exists := table.trailer["Encrypt"]; exists {
			return true
		}
	}

	return false
}

// fillPDFStrings reads the newest Info entry for missing title and authors. Lang belongs to the catalog.
func (r *pdfReader) fillPDFStrings(root pdfDict, info *Info) {
	if info.Title == "" || len(info.People) == 0 {
		for _, table := range r.tables {
			value, exists := table.trailer["Info"]

			if !exists {
				continue
			}

			dict, _ := r.resolve(value).(pdfDict)

			if info.Title == "" {
				title := cleanLine(r.pdfText(dict["Title"]), r.limits.Line)

				if goodPDFTitle(title) {
					info.Title = title
				}
			}

			if len(info.People) == 0 {
				info.People = addPDFAuthor(info.People, r.pdfText(dict["Author"]), r.limits)
			}

			break
		}
	}

	if info.Language == "" {
		info.Language = cleanLanguage(r.pdfText(root["Lang"]), r.limits.Line)
	}
}

// pdfText decodes a PDF string. The first two bytes say when it is UTF-16. Many programs write UTF-8, with or without a mark, and cleanLine takes that
// mark away.
func (r *pdfReader) pdfText(value any) string {
	raw, _ := r.resolve(value).(pdfString)
	text := string(raw)

	switch {
	case strings.HasPrefix(text, "\xfe\xff"):
		return string(decodeUTF16([]byte(text[2:]), binary.BigEndian))
	case strings.HasPrefix(text, "\xff\xfe"):
		return string(decodeUTF16([]byte(text[2:]), binary.LittleEndian))
	case utf8.ValidString(text):
		return text
	}

	var decoded strings.Builder

	// Reading the string by index gives bytes. Ranging over it would try to decode UTF-8 again.
	for i := range len(text) {
		b := text[i]
		char := rune(b)

		switch {
		case b >= 0x18 && b <= 0x1f:
			char = pdfDocAccents[b-0x18]
		case b >= 0x80 && b <= 0xa0:
			char = pdfDocLetters[b-0x80]
		}

		decoded.WriteRune(char)
	}

	return decoded.String()
}

// goodPDFTitle accepts a title like "1984" and rejects common placeholders, file names and long numbers.
func goodPDFTitle(title string) bool {
	lower := strings.ToLower(title)

	for _, prefix := range pdfTitlePrefixes {
		if strings.HasPrefix(lower, prefix) {
			return false
		}
	}

	if len(lower) >= 3 && lower[0] >= 'a' && lower[0] <= 'z' && lower[1:3] == ":\\" {
		return false
	}

	if dot := strings.LastIndexByte(lower, '.'); dot >= 0 && slices.Contains(pdfTitleExtensions, lower[dot+1:]) {
		return false
	}

	// A number and its separator can turn "Untitled" into "Untitled-1".
	stem := strings.TrimRightFunc(lower, unicode.IsDigit)

	if stem != lower {
		stem = strings.TrimRightFunc(stem, func(char rune) bool {
			return unicode.IsSpace(char) || unicode.IsPunct(char)
		})
	}

	return !slices.Contains(pdfTitlePlaceholders, stem) && hasPDFTitleText(title)
}

// hasPDFTitleText wants a letter, or 1 to 4 digits: "1984" is a book, and "978014118" is a number of the shop. This is a guess too. It also refuses
// "11/22/63", and that book keeps the name of its file.
func hasPDFTitleText(title string) bool {
	digits := 0

	for _, char := range title {
		if unicode.IsLetter(char) {
			return true
		}

		if unicode.IsDigit(char) {
			digits++
		}
	}

	return digits > 0 && digits < 5
}

// addPDFAuthor adds one clean name at most once, until the item limit. "A. Smith and B. Jones" stays one name.
func addPDFAuthor(people []Person, text string, limits bookfile.Limits) []Person {
	name := cleanLine(text, limits.Line)

	if len(people) >= limits.Items || !strings.ContainsFunc(name, unicode.IsLetter) ||
		strings.Contains(name, "@") || slices.Contains(pdfAuthorPlaceholders, strings.ToLower(name)) {
		return people
	}

	for _, person := range people {
		if person.Name == name {
			return people
		}
	}

	return append(people, Person{Name: name, Role: "author"})
}

// xmp reads the catalog's Metadata stream. A stream has its own place in the file, even when the catalog is in a pack.
func (r *pdfReader) xmp(value any) Info {
	ref, ok := value.(pdfRef)

	if !ok {
		return Info{}
	}

	place, packed, ok := r.piecePlace(ref.number)

	if !ok || packed {
		return Info{}
	}

	value, end, ok := r.pieceAt(place, ref.number)
	dict, isDict := value.(pdfDict)

	if !ok || !isDict {
		return Info{}
	}

	data, ok := r.stream(dict, end, r.limits.XML)

	if !ok {
		return Info{}
	}

	return readXMP(data, r.limits)
}

// xmpItem holds the text of one list item and tells whether its language marks it as the default title.
type xmpItem struct {
	text      string
	isDefault bool
}

// xmpField holds one Dublin Core field while its tags are open. The depth of the field is zero between fields.
type xmpField struct {
	depth, listDepth, itemDepth int
	kind                        string
	text, item                  strings.Builder
	hasList, itemDefault        bool
	items                       []xmpItem
}

// readXMP gathers Dublin Core fields directly inside RDF descriptions. When the text is damaged or cut off, the fields in front of that place count.
func readXMP(data []byte, limits bookfile.Limits) Info {
	var info Info
	var field xmpField
	var stack []xml.Name

	// An error only says that the rest cannot be read. A text that is scrambled by a password has no field at all.
	_ = walkXML(data, "XMP", limits, func(token xml.Token) bool {
		switch token := token.(type) {
		case xml.StartElement:
			stack = append(stack, token.Name)
			field.start(token, stack)
		case xml.CharData:
			switch len(stack) {
			case field.itemDepth:
				if field.itemDepth > 0 {
					field.item.Write(token)
				}
			case field.depth:
				if field.depth > 0 {
					field.text.Write(token)
				}
			}
		case xml.EndElement:
			switch len(stack) {
			case field.itemDepth:
				field.items = append(field.items, xmpItem{field.item.String(), field.itemDefault})
				field.item.Reset()
				field.itemDepth = 0
			case field.listDepth:
				field.listDepth = 0
			case field.depth:
				field.addTo(&info, limits)
				field = xmpField{}
			}

			stack = stack[:len(stack)-1]
		}

		return true
	})

	return info
}

// start recognizes a field, its list, and the list's items at their own depths. A tag with the same name in another namespace does not count.
func (f *xmpField) start(tag xml.StartElement, stack []xml.Name) {
	depth := len(stack)

	switch {
	case f.depth == 0 && depth > 1 && tag.Name.Space == xmpDC &&
		stack[depth-2] == (xml.Name{Space: xmpRDF, Local: "description"}):
		switch tag.Name.Local {
		case "title", "creator", "language":
			f.depth, f.kind = depth, tag.Name.Local
		}
	case f.depth > 0 && depth == f.depth+1 && tag.Name.Space == xmpRDF:
		if tag.Name.Local == "alt" || (f.kind != "title" && (tag.Name.Local == "seq" || tag.Name.Local == "bag")) {
			f.hasList, f.listDepth = true, depth
		}
	case f.listDepth > 0 && depth == f.listDepth+1 && tag.Name == (xml.Name{Space: xmpRDF, Local: "li"}):
		f.itemDepth = depth
		f.itemDefault = false

		for _, attr := range tag.Attr {
			if attr.Name.Local == "lang" && (attr.Name.Space == xmpXML || attr.Name.Space == "") && attr.Value == "x-default" {
				f.itemDefault = true
				break
			}
		}
	}
}

// addTo uses the field's list or its direct text. Each field can fill a gap, and creator fields can add more authors in order.
func (f *xmpField) addTo(info *Info, limits bookfile.Limits) {
	items := f.items

	if !f.hasList {
		items = []xmpItem{{text: f.text.String()}}
	}

	switch f.kind {
	case "title":
		if info.Title == "" && len(items) > 0 {
			title := cleanLine(xmpTitle(items), limits.Line)

			if goodPDFTitle(title) {
				info.Title = title
			}
		}
	case "creator":
		for _, item := range items {
			info.People = addPDFAuthor(info.People, item.text, limits)
		}
	case "language":
		for _, item := range items {
			if info.Language != "" {
				break
			}

			info.Language = cleanLanguage(item.text, limits.Line)
		}
	}
}

// xmpTitle takes the first x-default title. When no item has that mark, the first item wins.
func xmpTitle(items []xmpItem) string {
	for _, item := range items {
		if item.isDefault {
			return item.text
		}
	}

	return items[0].text
}
