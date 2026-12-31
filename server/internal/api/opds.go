package api

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/store"
)

const (
	opdsRoot        = "/opds/v1.2/"
	opdsNavigation  = "application/atom+xml;profile=opds-catalog;kind=navigation"
	opdsAcquisition = "application/atom+xml;profile=opds-catalog;kind=acquisition"
	opdsRel         = "http://opds-spec.org/"
)

// opdsFeed and the types below are the XML of an OPDS 1.2 feed, which is an Atom feed.
type opdsFeed struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Author  opdsAuthor  `xml:"author"`
	Links   []opdsLink  `xml:"link"`
	Entries []opdsEntry `xml:"entry"`
}

type opdsEntry struct {
	ID      string       `xml:"id"`
	Title   string       `xml:"title"`
	Updated string       `xml:"updated"`
	Authors []opdsAuthor `xml:"author"`
	Content *opdsText    `xml:"content,omitempty"`
	Links   []opdsLink   `xml:"link"`
}

type opdsAuthor struct {
	Name string `xml:"name"`
}

type opdsText struct {
	Type string `xml:"type,attr"`
	Text string `xml:",chardata"`
}

type opdsLink struct {
	Rel    string `xml:"rel,attr"`
	Href   string `xml:"href,attr"`
	Type   string `xml:"type,attr"`
	Length string `xml:"length,attr,omitempty"`
	Title  string `xml:"title,attr,omitempty"`
}

// opdsAddress makes a local link, for example /opds/v1.2/books?letter=%23.
func opdsAddress(path string, values url.Values) string {
	if query := values.Encode(); query != "" {
		return opdsRoot + path + "?" + query
	}

	return opdsRoot + path
}

// newOPDSFeed gives the feed its own address and a link back to the catalog.
func (s *Server) newOPDSFeed(path, title, kind string, values url.Values) opdsFeed {
	id := "urn:almagest:feed:" + path

	if letter := values.Get("letter"); letter != "" {
		id += ":" + url.PathEscape(letter)
	}

	return opdsFeed{
		ID: id, Title: title, Updated: s.options.Now().UTC().Format(time.RFC3339),
		Author: opdsAuthor{Name: "Almagest"},
		Links: []opdsLink{
			{Rel: "self", Href: opdsAddress(path, values), Type: kind},
			{Rel: "start", Href: opdsRoot + "catalog", Type: opdsNavigation},
		},
	}
}

// addOPDSNext keeps the current filters and replaces the cursor with the last item on this page.
func (f *opdsFeed) addOPDSNext(path, kind, next string, values url.Values) {
	if next == "" {
		return
	}

	values.Set("after", next)
	f.Links = append(f.Links, opdsLink{Rel: "next", Href: opdsAddress(path, values), Type: kind})
}

// addSection adds one navigation entry with a plain text description.
func (f *opdsFeed) addSection(title, description, href, kind string) {
	f.Entries = append(f.Entries, opdsEntry{
		ID: "urn:almagest:feed:" + strings.TrimPrefix(href, opdsRoot), Title: title, Updated: f.Updated,
		Content: &opdsText{Type: "text", Text: description},
		Links:   []opdsLink{{Rel: "subsection", Href: href, Type: kind}},
	})
}

// writeOPDS encodes titles and attributes as XML before sending the feed.
func (s *Server) writeOPDS(w http.ResponseWriter, r *http.Request, feed opdsFeed) {
	data, err := xml.Marshal(feed)

	if err != nil {
		s.fail(w, r, "writing the OPDS feed failed", err)
		return
	}

	w.Header().Set("Content-Type", feed.Links[0].Type)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(append([]byte(xml.Header), data...))
}

// opdsCatalog links to the five ways to open the catalog.
func (s *Server) opdsCatalog(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	feed := s.newOPDSFeed("catalog", "Almagest", opdsNavigation, nil)
	feed.addSection("Recently added", "Books in the order they arrived.", opdsRoot+"new", opdsAcquisition)
	feed.addSection("All books", "Browse books by the first letter of the title.", opdsRoot+"letters", opdsNavigation)
	feed.addSection("Authors", "Browse books by author.", opdsRoot+"authors", opdsNavigation)
	feed.addSection("Series", "Browse books in a series.", opdsRoot+"series", opdsNavigation)
	feed.addSection("Libraries", "Browse books by library.", opdsRoot+"libraries", opdsNavigation)
	s.writeOPDS(w, r, feed)
}

// opdsLetter groups "a" and "A" under A, and "2" or "" under #.
func opdsLetter(initial string) string {
	first, _ := utf8.DecodeRuneInString(initial)

	if unicode.IsLetter(first) {
		return string(unicode.ToUpper(first))
	}

	return "#"
}

// readOPDSLetter checks that a filter is one letter or #. An empty filter shows every group.
func readOPDSLetter(w http.ResponseWriter, values url.Values) (string, bool) {
	letter := values.Get("letter")
	first, size := utf8.DecodeRuneInString(letter)

	if letter == "" || letter == "#" || size == len(letter) && unicode.IsLetter(first) {
		return letter, true
	}

	writeProblem(w, badQuery)
	return "", false
}

// opdsInitials finds every saved character in the requested group.
func opdsInitials(initials []string, letter string) []string {
	// An empty list matches no book. nil would mean "no filter" and give all books.
	matches := []string{}
	group := opdsLetter(letter)

	for _, initial := range initials {
		if opdsLetter(initial) == group {
			matches = append(matches, initial)
		}
	}

	return matches
}

// opdsLetterGroups gives the distinct groups in order, with # first.
func opdsLetterGroups(initials []string) []string {
	groups := make(map[string]bool)

	for _, initial := range initials {
		groups[opdsLetter(initial)] = true
	}

	letters := make([]string, 0, len(groups))

	for letter := range groups {
		letters = append(letters, letter)
	}

	slices.Sort(letters)
	return letters
}

// addOPDSLetters adds one link per group.
func addOPDSLetters(feed *opdsFeed, letters []string, target, kind string) {
	for _, letter := range letters {
		address := opdsAddress(target, url.Values{"letter": {letter}})
		feed.addSection(letter, "Browse this group.", address, kind)
	}
}

// opdsLetters lists the first letters of book titles.
func (s *Server) opdsLetters(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	initials, err := s.options.Catalog.TitleInitials(r.Context())

	if !s.catalogOK(w, r, err) {
		return
	}

	feed := s.newOPDSFeed("letters", "All books", opdsNavigation, nil)
	addOPDSLetters(&feed, opdsLetterGroups(initials), "books", opdsAcquisition)
	s.writeOPDS(w, r, feed)
}

// opdsGroups lists series or authors. The first author page lists letters.
func (s *Server) opdsGroups(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		catalog := s.options.Catalog
		title, list := "Series", catalog.SeriesList
		var filters []string

		if path == "authors" {
			title, list = "Authors", catalog.Authors
			filters = []string{"letter"}
		}

		values, limit, ok := readPage(w, r, filters...)

		if !ok {
			return
		}

		q := store.GroupQuery{After: values.Get("after"), Limit: limit}
		feed := s.newOPDSFeed(path, title, opdsNavigation, values)

		if path == "authors" {
			letter, ok := readOPDSLetter(w, values)

			if !ok {
				return
			}

			initials, err := catalog.AuthorInitials(r.Context())

			if !s.catalogOK(w, r, err) {
				return
			}

			// The letters are few, so this list has one page.
			if letter == "" {
				addOPDSLetters(&feed, opdsLetterGroups(initials), "authors", opdsNavigation)
				s.writeOPDS(w, r, feed)
				return
			}

			q.Initials = opdsInitials(initials, letter)
		}

		groups, next, err := list(r.Context(), q)

		if !s.catalogOK(w, r, err) {
			return
		}

		for _, group := range groups {
			feed.addSection(group.Name, "Browse books.", opdsRoot+path+"/"+url.PathEscape(group.ID), opdsAcquisition)
		}

		feed.addOPDSNext(path, opdsNavigation, next, values)
		s.writeOPDS(w, r, feed)
	}
}

// opdsLibraries lists the libraries of kind EBOOK.
func (s *Server) opdsLibraries(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	libraries, err := s.options.Catalog.Libraries(r.Context())

	if !s.catalogOK(w, r, err) {
		return
	}

	feed := s.newOPDSFeed("libraries", "Libraries", opdsNavigation, nil)

	for _, library := range libraries {
		if library.Kind == format.Ebook {
			feed.addSection(library.Name, "Browse books in this library.", opdsRoot+"libraries/"+url.PathEscape(library.ID), opdsAcquisition)
		}
	}

	s.writeOPDS(w, r, feed)
}

// opdsBooks reads one page and adds download links for its books.
func (s *Server) opdsBooks(section string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var filters []string

		if section == "books" {
			filters = []string{"letter"}
		}

		values, limit, ok := readPage(w, r, filters...)

		if !ok {
			return
		}

		catalog := s.options.Catalog
		id := r.PathValue("id")
		path := section
		title := "Books"

		q, ok := s.opdsBookQuery(w, r, section, values, limit)

		if !ok {
			return
		}

		if section == "new" {
			title = "Recently added"
		}

		if id != "" {
			path += "/" + url.PathEscape(id)
		}

		books, next, err := catalog.Browse(r.Context(), q)

		if !s.catalogOK(w, r, err) {
			return
		}

		if q.LibraryID != "" {
			libraries, err := catalog.Libraries(r.Context())

			if !s.catalogOK(w, r, err) {
				return
			}

			for _, library := range libraries {
				if library.ID == q.LibraryID {
					title = library.Name
					break
				}
			}
		} else if len(books) > 0 && (q.AuthorID != "" || q.SeriesID != "") {
			title = opdsBookFeedTitle(books[0], q)
		}

		s.writeOPDSBooks(w, r, path, title, values, books, next)
	}
}

// opdsBookQuery picks the store order and filters for this feed.
func (s *Server) opdsBookQuery(w http.ResponseWriter, r *http.Request, section string, values url.Values, limit int) (store.BookQuery, bool) {
	q := store.BookQuery{After: values.Get("after"), Limit: limit}
	id := r.PathValue("id")

	switch section {
	case "new":
		q.Order = "added"
	case "authors":
		q.AuthorID, q.Order = id, "title"
	case "series":
		q.SeriesID = id
	case "libraries":
		q.LibraryID = id
	case "books":
		letter, ok := readOPDSLetter(w, values)

		if !ok {
			return q, false
		}

		if letter != "" {
			initials, err := s.options.Catalog.TitleInitials(r.Context())

			if !s.catalogOK(w, r, err) {
				return q, false
			}

			q.Initials = opdsInitials(initials, letter)
		}
	}

	return q, true
}

// opdsBookFeedTitle finds the author or series on the first book of this page.
func opdsBookFeedTitle(book store.Summary, q store.BookQuery) string {
	for _, author := range book.Authors {
		if author.ID == q.AuthorID {
			return author.Name
		}
	}

	for _, series := range book.Series {
		if series.ID == q.SeriesID {
			return series.Name
		}
	}

	return "Books"
}

// writeOPDSBooks reads all files for this page in one query and writes the acquisition feed.
func (s *Server) writeOPDSBooks(w http.ResponseWriter, r *http.Request, path, title string, values url.Values, books []store.Summary, next string) {
	ids := make([]string, 0, len(books))

	for _, book := range books {
		ids = append(ids, book.ID)
	}

	files, err := s.options.Catalog.BookFiles(r.Context(), ids)

	if !s.catalogOK(w, r, err) {
		return
	}

	feed := s.newOPDSFeed(path, title, opdsAcquisition, values)

	for _, book := range books {
		feed.Entries = append(feed.Entries, opdsBook(book, files[book.ID]))
	}

	feed.addOPDSNext(path, opdsAcquisition, next, values)
	s.writeOPDS(w, r, feed)
}

// opdsBook puts authors, covers, series and downloadable files on one entry.
func opdsBook(book store.Summary, files []store.BookFile) opdsEntry {
	entry := opdsEntry{ID: "urn:almagest:book:" + book.ID, Title: book.Title, Updated: book.AddedAt.UTC().Format(time.RFC3339)}

	for _, author := range book.Authors {
		entry.Authors = append(entry.Authors, opdsAuthor{Name: author.Name})
	}

	if book.Cover.Key != "" {
		path := opdsRoot + "covers/" + url.PathEscape(book.Cover.Key) + "/"
		entry.Links = append(entry.Links,
			opdsLink{Rel: opdsRel + "image", Href: path + "640.jpg", Type: "image/jpeg"},
			opdsLink{Rel: opdsRel + "image/thumbnail", Href: path + "320.jpg", Type: "image/jpeg"})
	}

	if len(book.Series) > 0 {
		names := make([]string, 0, len(book.Series))

		for _, series := range book.Series {
			name := series.Name

			if series.Number != "" {
				name += ", book " + series.Number
			}

			names = append(names, name)
		}

		entry.Content = &opdsText{Type: "text", Text: strings.Join(names, " · ")}
	}

	for _, file := range files {
		kind, _ := format.Get(file.Format)
		entry.Links = append(entry.Links, opdsLink{
			Rel: opdsRel + "acquisition", Href: opdsRoot + "download/" + url.PathEscape(file.ID),
			Type: kind.MediaType, Length: strconv.FormatInt(file.Size, 10), Title: file.Format,
		})
	}

	return entry
}
