package meta

import (
	"encoding/xml"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
)

// Info is what a reader found inside a book. Everything may be empty.
type Info struct {
	Title, SortTitle, Subtitle string
	Description                string            // Plain text. Paragraphs are separated by "\n".
	Language                   string            // "en" or "pt-BR".
	Publisher, Published       string            // Published is "1965", "1965-08" or "1965-08-01".
	Identifiers                map[string]string // "isbn": "9780441172719". nil when there is none.
	People                     []Person
	Series                     []Series
	Subjects                   []string
	Pages                      int    // The number of pages of a PDF. 0 when it is not known.
	Cover                      []byte // The picture file of the cover as it is in the book. nil when there is none.
}

// Person is a name and its role: author, translator, editor, illustrator, narrator or contributor.
type Person struct{ Name, SortName, Role string }

// Series is a named collection. Number is "2" or "1.5", or "" when not known.
type Series struct{ Name, Number string }

// EPUB reads an EPUB. It is a ZIP file, and one text in it, the package document, has the title and everything else.
// A *bookfile.BookError says what is wrong with the book. Info may still have a title then: the shops lock the chapters and not the title.
// Any other error comes from the storage, and nobody knows anything about the book.
func EPUB(file *bookfile.File) (Info, error) {
	z, err := file.Zip()

	if err != nil {
		return Info{}, err
	}

	limits := file.Limits()
	part, err := packagePart(z, limits)

	if err != nil {
		return Info{}, err
	}

	data, err := z.Read(part, limits.XML)

	if err != nil {
		return Info{}, err
	}

	elements, err := readMetadata(data, part, limits)
	info := elements.info(limits)

	// A document that is damaged behind the title is good enough. Real books have such mistakes.
	if err != nil && !(errors.Is(err, bookfile.ErrBroken) && info.Title != "") {
		return info, err
	}

	err = CheckProtection(z, limits)
	var bad *bookfile.BookError

	if err != nil && !errors.As(err, &bad) {
		return Info{}, err
	}

	// err may say that a shop has locked the book, so the cover needs its own error. Some of these shops leave the cover readable.
	picture, coverErr := epubCover(z, data, part, limits)

	if coverErr != nil {
		return Info{}, coverErr
	}

	info.Cover = picture

	return info, err
}

// packagePart finds the package document. META-INF/container.xml is the signpost and says for example "OEBPS/content.opf". When it is missing or wrong,
// the only file that ends with ".opf" is taken.
func packagePart(z *bookfile.Zip, limits bookfile.Limits) (string, error) {
	if container, ok := z.Find("META-INF/container.xml"); ok {
		path, err := rootfilePath(z, container, limits)

		if err == nil {
			if part, ok := z.Find(path); ok {
				return part, nil
			}

			if unescaped, err := url.PathUnescape(path); err == nil {
				if part, ok := z.Find(unescaped); ok {
					return part, nil
				}
			}
		} else {
			var bad *bookfile.BookError

			if !errors.As(err, &bad) {
				return "", err
			}
		}
	}

	var match string

	for _, name := range z.Names() {
		if strings.HasSuffix(strings.ToLower(name), ".opf") {
			if match != "" {
				match = ""
				break
			}

			match = name
		}
	}

	if match != "" {
		return match, nil
	}

	return "", &bookfile.BookError{Kind: bookfile.ErrBroken, Detail: "the package document is missing"}
}

// rootfilePath reads the path of the first rootfile that names an EPUB package.
func rootfilePath(z *bookfile.Zip, part string, limits bookfile.Limits) (string, error) {
	data, err := z.Read(part, limits.XML)

	if err != nil {
		return "", err
	}

	var path string
	found := false
	err = walkXML(data, part, limits, func(token xml.Token) bool {
		tag, ok := token.(xml.StartElement)

		if !ok || found || tag.Name.Local != "rootfile" {
			return true
		}

		for _, attr := range tag.Attr {
			if attr.Name.Local == "media-type" && attr.Value != "application/oebps-package+xml" {
				return true
			}
		}

		path = attribute(tag, "full-path")
		found = true
		return true
	})

	return path, err
}

// CheckProtection gives an error when a shop has locked the book (DRM). Almagest does not open such books and never removes a lock.
// encryption.xml lists everything that is encrypted. Many good books have one too, because they scramble their fonts, and that is no lock.
func CheckProtection(z *bookfile.Zip, limits bookfile.Limits) error {
	protected := &bookfile.BookError{Kind: bookfile.ErrProtected, Detail: "only an app of the shop can open it"}

	if _, ok := z.Find("META-INF/sinf.xml"); ok {
		return protected
	}

	part, ok := z.Find("META-INF/encryption.xml")

	if !ok {
		return nil
	}

	data, err := z.Read(part, limits.XML)

	if err != nil {
		return err
	}

	encrypted := false
	err = walkXML(data, part, limits, func(token xml.Token) bool {
		tag, ok := token.(xml.StartElement)

		if ok && tag.Name.Local == "encryptionmethod" {
			switch attribute(tag, "algorithm") {
			// These are the two ways to scramble a font. Everything else locks the text itself.
			case "http://www.idpf.org/2008/embedding", "http://ns.adobe.com/pdf/enc#RC":
			default:
				encrypted = true
			}
		}

		return true
	})

	if err != nil {
		return err
	}

	if encrypted {
		return protected
	}

	return nil
}

// element holds a metadata tag and the text between its start and end, including nested text.
type element struct {
	tag  xml.StartElement
	text string
}

// metadata groups the collected elements by name, in the order they appeared.
type metadata map[string][]element

// readMetadata collects the elements between <metadata> and </metadata>, with their texts. The list of chapters behind it is not even looked at.
// Books from before 2007 have one more level, <dc-metadata> and <x-metadata>, around their elements.
func readMetadata(data []byte, part string, limits bookfile.Limits) (metadata, error) {
	elements := make(metadata)
	var stack []string
	var tag xml.StartElement
	var content strings.Builder
	// Each one says how deep the open tag of its kind is, and 0 means that none is open. In <package><metadata><title>, metadata has 2 and title has 3.
	var metadataDepth, wrapperDepth, elementDepth int
	hasPackage := false

	err := walkXML(data, part, limits, func(token xml.Token) bool {
		switch token := token.(type) {
		case xml.StartElement:
			name := token.Name.Local
			stack = append(stack, name)
			depth := len(stack)
			hasPackage = hasPackage || name == "package"

			switch {
			case elementDepth > 0:
				if breaksLine(name) {
					content.WriteByte('\n')
				}
			case metadataDepth == 0:
				if name == "metadata" && depth > 1 && stack[depth-2] == "package" {
					metadataDepth = depth
				}
			case depth == metadataDepth+1 && (name == "dc-metadata" || name == "x-metadata"):
				wrapperDepth = depth
			case depth == metadataDepth+1 || (wrapperDepth > 0 && depth == wrapperDepth+1):
				limit := limits.Items

				if name == "meta" {
					limit = 1000
				}

				if len(elements[name]) < limit {
					// Copy keeps the attributes available after the decoder reads its next token.
					tag = token.Copy()
					elementDepth = depth
				}
			}
		case xml.CharData:
			if elementDepth > 0 {
				content.Write(token)
			}
		case xml.EndElement:
			depth := len(stack)
			stack = stack[:depth-1]

			switch {
			case depth == elementDepth:
				name := tag.Name.Local
				elements[name] = append(elements[name], element{tag: tag, text: content.String()})
				content.Reset()
				elementDepth = 0
			case elementDepth > 0 && breaksLine(token.Name.Local):
				content.WriteByte('\n')
			case depth == wrapperDepth:
				wrapperDepth = 0
			case depth == metadataDepth:
				return false
			}
		}

		return true
	})

	// A book without <metadata> can still be read. An empty document, or one about something else, has no list of chapters either.
	if err == nil && !hasPackage {
		err = &bookfile.BookError{Kind: bookfile.ErrBroken, Part: part, Detail: "it is not a package document"}
	}

	return elements, err
}

// breaksLine tells whether a tag of a web page begins a new line. Without this, "<p>One</p><p>Two</p>" would become "OneTwo".
func breaksLine(name string) bool {
	switch name {
	case "p", "br", "div", "li", "h1", "h2", "h3", "h4", "h5", "h6", "tr":
		return true
	}

	return false
}

// refinements are the <meta> elements, which say more about the others. In EPUB 3, <meta refines="#t1" property="file-as">Hobbit, The</meta> belongs to the
// element with the id t1. In EPUB 2, <meta name="calibre:series" content="Dune"/> stands alone.
type refinements struct {
	byID   map[string]map[string]string
	byName map[string]string
}

// properties indexes the first nonempty value of each property for its target.
func (m metadata) properties(limit int) refinements {
	r := refinements{byID: make(map[string]map[string]string), byName: make(map[string]string)}

	for _, item := range m["meta"] {
		target := strings.TrimSpace(attribute(item.tag, "refines"))

		if id, ok := strings.CutPrefix(target, "#"); ok && id != "" {
			property := strings.ToLower(strings.TrimSpace(attribute(item.tag, "property")))
			value := cleanLine(item.text, limit)

			if property != "" && value != "" {
				if r.byID[id] == nil {
					r.byID[id] = make(map[string]string)
				}

				if r.byID[id][property] == "" {
					r.byID[id][property] = value
				}
			}
		}

		name := strings.ToLower(strings.TrimSpace(attribute(item.tag, "name")))

		if name != "" && r.byName[name] == "" {
			r.byName[name] = cleanLine(attribute(item.tag, "content"), limit)
		}
	}

	return r
}

// value gives an EPUB 3 refinement, or the same property from the element's attributes.
func (r refinements) value(item element, property string, limit int) string {
	id := strings.TrimSpace(attribute(item.tag, "id"))

	if value := r.byID[id][property]; value != "" {
		return value
	}

	return cleanLine(attribute(item.tag, property), limit)
}

// info turns collected elements into the reader's fields.
func (m metadata) info(limits bookfile.Limits) Info {
	r := m.properties(limits.Line)
	info := Info{
		Language:    m.language(limits.Line),
		Publisher:   firstText(m["publisher"], limits.Line, cleanLine),
		Published:   m.published(limits.Line),
		Description: firstText(m["description"], limits.Text, plainText),
		Identifiers: m.identifiers(limits.Line),
		People:      m.people(r, limits.Line),
		Series:      m.series(r, limits.Line),
		Subjects:    m.subjects(limits.Line),
	}

	info.Title, info.Subtitle, info.SortTitle = m.titles(r, info.Language, limits.Line)
	return info
}

// firstText gives the first element whose text survives cleaning.
func firstText(items []element, limit int, clean func(string, int) string) string {
	for _, item := range items {
		if value := clean(item.text, limit); value != "" {
			return value
		}
	}

	return ""
}

// titles chooses among several titles. A book can have "Dune" as main title, "A Novel" as subtitle and "Dune Chronicles: Dune" as expanded title.
func (m metadata) titles(r refinements, language string, limit int) (title, subtitle, sort string) {
	var chosen element
	best := 0

	for _, item := range m["title"] {
		value := cleanLine(item.text, limit)

		if value == "" {
			continue
		}

		// The title with the highest rank wins, and among equal ones the first.
		rank := 2

		switch strings.ToLower(r.value(item, "title-type", limit)) {
		case "main":
			rank = 3
		case "subtitle":
			if subtitle == "" {
				subtitle = value
			}

			rank = 1
		case "short", "collection", "edition", "expanded":
			rank = 1
		}

		if rank > best {
			best, chosen, title = rank, item, value
		}
	}

	if title != "" {
		sort = r.value(chosen, "file-as", limit)

		if sort == "" {
			sort = r.byName["calibre:title_sort"]
		}

		if sort == "" {
			sort = cleanLine(sortTitle(title, language), limit)
		}
	}

	return title, subtitle, sort
}

var languagePattern = regexp.MustCompile("^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$")
var datePattern = regexp.MustCompile("^\\d{4}(-\\d{2}(-\\d{2})?)?")
var schemePattern = regexp.MustCompile("^[a-z0-9._-]{1,32}$")
var numberPattern = regexp.MustCompile("^\\d{1,6}(\\.\\d{1,3})?$")

// language gives the first valid language, with a lower-case first part.
func (m metadata) language(limit int) string {
	for _, item := range m["language"] {
		if value := cleanLanguage(item.text, limit); value != "" {
			return value
		}
	}

	return ""
}

// cleanLanguage gives "pt-BR" for " PT_BR " and an empty string for an invalid or undetermined language.
func cleanLanguage(text string, limit int) string {
	value := strings.ReplaceAll(cleanLine(text, limit), "_", "-")

	if !languagePattern.MatchString(value) {
		return ""
	}

	first, _, _ := strings.Cut(value, "-")
	firstLower := strings.ToLower(first)

	if firstLower == "und" {
		return ""
	}

	return firstLower + value[len(first):]
}

// published gives the date of publication. "1965-08-01T00:00:00+00:00" gives "1965-08-01". Other dates say when the file was made or changed.
func (m metadata) published(limit int) string {
	var chosen string
	hasDefault := false

	for _, item := range m["date"] {
		event := strings.ToLower(cleanLine(attribute(item.tag, "event"), limit))

		if event == "publication" {
			chosen = item.text
			break
		}

		if event == "" && !hasDefault {
			chosen = item.text
			hasDefault = true
		}
	}

	date := datePattern.FindString(cleanLine(chosen, limit))

	// Calibre writes the year 101 when it does not know the date.
	if strings.HasPrefix(date, "0101") {
		return ""
	}

	return date
}

// identifiers keeps the first valid value for each identifier scheme.
func (m metadata) identifiers(limit int) map[string]string {
	var ids map[string]string

	for _, item := range m["identifier"] {
		scheme, value := identifier(item, limit)

		if value == "" || !schemePattern.MatchString(scheme) || ids[scheme] != "" {
			continue
		}

		if ids == nil {
			ids = make(map[string]string)
		}

		ids[scheme] = value
	}

	return ids
}

// identifier gives the kind and the value: "urn:isbn:978-0-441-17271-9" gives "isbn" and "9780441172719". The kind stands in the text or in an attribute.
func identifier(item element, limit int) (string, string) {
	value := cleanLine(item.text, limit)
	scheme := strings.ToLower(cleanLine(attribute(item.tag, "scheme"), limit))
	prefixed := value

	if strings.HasPrefix(strings.ToLower(prefixed), "urn:") {
		prefixed = prefixed[4:]
	}

	prefix, rest, hasPrefix := strings.Cut(prefixed, ":")
	prefix = strings.ToLower(prefix)

	if scheme == "" && hasPrefix {
		scheme = prefix
	}

	switch scheme {
	case "http", "https":
		// "http://www.gutenberg.org/11" is an address. Older EPUBs say scheme="URI" for the same thing.
		scheme = "uri"
	case "isbn":
		if hasPrefix && prefix == scheme {
			value = rest
		}

		return scheme, isbn(value)
	case "uuid":
		if hasPrefix && prefix == scheme {
			value = cleanLine(rest, limit)
		}

		return scheme, strings.ToLower(value)
	}

	if digits := isbn(value); len(digits) == 13 {
		return "isbn", digits
	}

	return scheme, value
}

// people lists creators before contributors, with one entry for each name and role.
func (m metadata) people(r refinements, limit int) []Person {
	var people []Person
	seen := make(map[[2]string]bool)

	for _, kind := range []string{"creator", "contributor"} {
		for _, item := range m[kind] {
			name := cleanLine(item.text, limit)
			code := strings.ToLower(r.value(item, "role", limit))

			if name == "" || code == "bkp" {
				continue
			}

			role := personRole(code, kind)
			key := [2]string{name, role}

			if !seen[key] {
				seen[key] = true
				people = append(people, Person{Name: name, SortName: r.value(item, "file-as", limit), Role: role})
			}
		}
	}

	return people
}

// personRole translates an EPUB role code. A creator with no code is an author.
func personRole(code, kind string) string {
	switch code {
	case "aut":
		return "author"
	case "trl":
		return "translator"
	case "edt":
		return "editor"
	case "ill":
		return "illustrator"
	case "nrt":
		return "narrator"
	case "":
		if kind == "creator" {
			return "author"
		}
	}

	return "contributor"
}

// series reads EPUB 3 collections first, then the older Calibre fields.
func (m metadata) series(r refinements, limit int) []Series {
	var series []Series
	seen := make(map[string]bool)
	add := func(name, number string) {
		if name == "" || seen[name] {
			return
		}

		seen[name] = true
		series = append(series, Series{Name: name, Number: seriesNumber(number)})
	}

	for _, item := range m["meta"] {
		if !strings.EqualFold(strings.TrimSpace(attribute(item.tag, "property")), "belongs-to-collection") {
			continue
		}

		kind := r.value(item, "collection-type", limit)

		if kind == "" || strings.EqualFold(kind, "series") {
			add(cleanLine(item.text, limit), r.value(item, "group-position", limit))
		}
	}

	add(r.byName["calibre:series"], r.byName["calibre:series_index"])
	return series
}

// seriesNumber keeps an allowed decimal number and drops its trailing fractional zeros.
func seriesNumber(number string) string {
	if !numberPattern.MatchString(number) {
		return ""
	}

	if strings.Contains(number, ".") {
		number = strings.TrimSuffix(strings.TrimRight(number, "0"), ".")
	}

	return number
}

// subjects gives the subjects in order, ignoring capitals when looking for repeats.
func (m metadata) subjects(limit int) []string {
	var subjects []string
	seen := make(map[string]bool)

	for _, item := range m["subject"] {
		value := cleanLine(item.text, limit)
		key := strings.ToLower(value)

		if value != "" && !seen[key] {
			seen[key] = true
			subjects = append(subjects, value)
		}
	}

	return subjects
}
