package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/7DedSins/Almagest/server/internal/store"
)

type namedJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type seriesJSON struct {
	namedJSON
	Number string `json:"number"`
}

type coverJSON struct {
	Key       string   `json:"key"`
	Ratio     float64  `json:"ratio"`
	Colors    []string `json:"colors"`
	ThumbHash string   `json:"thumbHash"`
}

type summaryJSON struct {
	ID        string       `json:"id"`
	LibraryID string       `json:"libraryId"`
	Title     string       `json:"title"`
	Subtitle  string       `json:"subtitle"`
	Authors   []namedJSON  `json:"authors"`
	Series    []seriesJSON `json:"series"`
	Cover     *coverJSON   `json:"cover"`
	Formats   []string     `json:"formats"`
	AddedAt   time.Time    `json:"addedAt"`
	Missing   bool         `json:"missing"`
}

func describeSummaries(books []store.Summary) []summaryJSON {
	items := make([]summaryJSON, 0, len(books))

	for _, b := range books {
		items = append(items, describeSummary(b))
	}

	return items
}

// describeSummary turns a book into its JSON. A book without a cover has null there, and the app draws the title itself.
func describeSummary(b store.Summary) summaryJSON {
	out := summaryJSON{
		ID: b.ID, LibraryID: b.LibraryID, Title: b.Title, Subtitle: b.Subtitle,
		Authors: make([]namedJSON, 0, len(b.Authors)), Series: make([]seriesJSON, 0, len(b.Series)),
		Formats: b.Formats, AddedAt: b.AddedAt, Missing: b.Missing,
	}

	for _, a := range b.Authors {
		out.Authors = append(out.Authors, namedJSON{a.ID, a.Name})
	}

	for _, s := range b.Series {
		out.Series = append(out.Series, seriesJSON{namedJSON{s.ID, s.Name}, s.Number})
	}

	if b.Cover.Key != "" {
		out.Cover = &coverJSON{b.Cover.Key, b.Cover.Ratio, strings.Fields(b.Cover.Palette), b.Cover.ThumbHash}
	}

	return out
}

type groupJSON struct {
	namedJSON
	Books int `json:"books"`
}

func describeGroups(groups []store.Group) []groupJSON {
	items := make([]groupJSON, 0, len(groups))

	for _, group := range groups {
		items = append(items, groupJSON{namedJSON{group.ID, group.Name}, group.Books})
	}

	return items
}

type creditJSON struct {
	namedJSON
	Role string `json:"role"`
}

type fileJSON struct {
	ID       string   `json:"id"`
	Position int      `json:"position"`
	Size     int64    `json:"size"`
	Missing  bool     `json:"missing"`
	Problem  *string  `json:"problem"`
	Path     *string  `json:"path,omitempty"`
	Copy     copyJSON `json:"copy"`
}

type editionJSON struct {
	ID     string     `json:"id"`
	Format string     `json:"format"`
	Pages  *int       `json:"pages"`
	Files  []fileJSON `json:"files"`
}

// describeEditions lists the forms of a book. Only the owner sees where the files are.
func (s *Server) describeEditions(editions []store.Edition, owner bool) []editionJSON {
	items := make([]editionJSON, 0, len(editions))

	for _, e := range editions {
		item := editionJSON{ID: e.ID, Format: e.Format, Files: make([]fileJSON, 0, len(e.Files))}

		if e.PageCount != 0 {
			item.Pages = &e.PageCount
		}

		for _, f := range e.Files {
			file := fileJSON{ID: f.ID, Position: f.Position, Size: f.Size, Missing: f.Presence == "MISSING", Copy: describeCopy(s.options.Copies.Status(f.File))}

			if f.MetaError != "" {
				file.Problem = &f.MetaError
			}

			if owner {
				file.Path = &f.Path
			}

			item.Files = append(item.Files, file)
		}

		items = append(items, item)
	}

	return items
}

// readQuery reads what stands behind the question mark of an address. A name that this address does not know is a mistake: with "autor=x" ignored, an app would show
// all books and nobody would know why. An empty value is like one that is left out.
func readQuery(w http.ResponseWriter, r *http.Request, allowed ...string) (url.Values, bool) {
	values, err := url.ParseQuery(r.URL.RawQuery)

	if err != nil {
		writeProblem(w, badQuery)
		return nil, false
	}

	for name, entries := range values {
		if !slices.Contains(allowed, name) || len(entries) != 1 {
			writeProblem(w, badQuery)
			return nil, false
		}
	}

	return values, true
}

const (
	defaultLimit = 50
	maxLimit     = 100
)

// readPage is readQuery for a list. It also reads how many items a page may have.
func readPage(w http.ResponseWriter, r *http.Request, allowed ...string) (values url.Values, limit int, ok bool) {
	values, ok = readQuery(w, r, append(allowed, "after", "limit")...)

	if !ok || values.Get("limit") == "" {
		return values, defaultLimit, ok
	}

	limit, err := strconv.Atoi(values.Get("limit"))

	if err != nil || limit < 1 || limit > maxLimit {
		writeProblem(w, badQuery)
		return nil, 0, false
	}

	return values, limit, true
}

// nextID gives null for the last page.
func nextID(id string) *string {
	if id == "" {
		return nil
	}

	return &id
}

// catalogOK gives true without an error. Otherwise it answers itself.
func (s *Server) catalogOK(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, store.ErrNotFound):
		writeProblem(w, notFound)
	case errors.Is(err, store.ErrCursor):
		writeProblem(w, badCursor)
	case errors.Is(err, store.ErrOrder):
		writeProblem(w, badQuery)
	default:
		s.fail(w, r, "reading the catalog failed", err)
	}

	return false
}

// books is GET /api/v1/books. Every list also says how its storage is, so a drive that is off never looks like an empty shelf.
func (s *Server) books(w http.ResponseWriter, r *http.Request) {
	values, limit, ok := readPage(w, r, "library", "author", "series", "order")

	if !ok {
		return
	}

	q := store.BookQuery{LibraryID: values.Get("library"), AuthorID: values.Get("author"),
		SeriesID: values.Get("series"), Order: values.Get("order"), After: values.Get("after"), Limit: limit}

	books, next, err := s.options.Catalog.Browse(r.Context(), q)

	if !s.catalogOK(w, r, err) {
		return
	}

	sources, err := s.options.Catalog.AllSources(r.Context(), q.LibraryID)

	if !s.catalogOK(w, r, err) {
		return
	}

	writeJSON(w, http.StatusOK, "application/json", map[string]any{
		"items": describeSummaries(books), "next": nextID(next), "sources": describeSources(r, sources),
	})
}

type shelfCardJSON struct {
	Folder *store.ShelfFolder `json:"folder"`
	ID     string             `json:"id"`
	Series *namedJSON         `json:"series"`
	Books  int                `json:"books"`
	Book   summaryJSON        `json:"book"`
}

// shelf is GET /api/v1/shelf. It gives a page of series or of folders and books.
func (s *Server) shelf(w http.ResponseWriter, r *http.Request) {
	values, limit, ok := readPage(w, r, "library", "order", "view", "folder")

	if !ok {
		return
	}

	view := values.Get("view")

	if values.Has("folder") && view != "folders" {
		mistake := badRequest
		mistake.Detail = "Use the folder parameter with the folders view."
		writeProblem(w, mistake)
		return
	}

	if (values.Has("view") && view != "folders" && view != "series") || (values.Has("folder") && values.Get("folder") == "") {
		writeProblem(w, badQuery)
		return
	}

	q := store.ShelfQuery{LibraryID: values.Get("library"), Order: values.Get("order"), After: values.Get("after"),
		View: view, FolderID: values.Get("folder"), Limit: limit}
	cards, next, place, err := s.options.Catalog.ShelfWithPlace(r.Context(), q)

	if !s.catalogOK(w, r, err) {
		return
	}

	libraryID := q.LibraryID

	if place != nil {
		libraryID = place.LibraryID
	}

	sources, err := s.options.Catalog.AllSources(r.Context(), libraryID)

	if !s.catalogOK(w, r, err) {
		return
	}

	items := make([]shelfCardJSON, 0, len(cards))

	for _, card := range cards {
		item := shelfCardJSON{ID: card.ID, Folder: card.Folder, Books: card.Books, Book: describeSummary(card.Book)}

		if card.Series != nil {
			item.Series = &namedJSON{card.Series.ID, card.Series.Name}
		}

		items = append(items, item)
	}

	writeJSON(w, http.StatusOK, "application/json", map[string]any{
		"items": items, "next": nextID(next), "sources": describeSources(r, sources), "place": place,
	})
}

// book is GET /api/v1/books/{id}.
func (s *Server) book(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	s.writeBook(w, r)
}

// editBook is PATCH /api/v1/books/{id}. Today only the series can be changed. The file itself stays as it is.
func (s *Server) editBook(w http.ResponseWriter, r *http.Request) {
	var body struct {
		// nil when the field is not there, and the four letters null for "in no series". A pointer could not tell these two apart.
		Series         json.RawMessage `json:"series"`
		SeriesFromFile bool            `json:"seriesFromFile"`
	}

	if !readJSON(w, r, &body) {
		return
	}

	// Exactly one of the two must be there.
	if (body.Series != nil) == body.SeriesFromFile {
		writeProblem(w, badRequest)
		return
	}

	ctx, id := r.Context(), r.PathValue("id")
	var err error

	if body.SeriesFromFile {
		err = s.options.Catalog.SeriesFromFile(ctx, id)
	} else {
		// The word null leaves the pointer nil.
		var series *struct {
			Name   string `json:"name"`
			Number string `json:"number"`
		}

		decoder := json.NewDecoder(bytes.NewReader(body.Series))
		decoder.DisallowUnknownFields()

		if decoder.Decode(&series) != nil {
			writeProblem(w, badRequest)
			return
		}

		err = s.options.Catalog.SetSeries(ctx, id, (*store.Series)(series))
	}

	if errors.Is(err, store.ErrSeries) {
		writeProblem(w, badSeries)
		return
	}

	if !s.catalogOK(w, r, err) {
		return
	}

	// Other open pages show the book too. Fingerprint does not see this change, so it is told here.
	s.options.Events.Publish("library-changed", struct{}{})
	s.options.Logger.Info("book edited")
	s.writeBook(w, r)
}

// writeBook answers with everything about the book in the address.
func (s *Server) writeBook(w http.ResponseWriter, r *http.Request) {
	book, err := s.options.Catalog.Details(r.Context(), r.PathValue("id"))

	if !s.catalogOK(w, r, err) {
		return
	}

	sources, err := s.options.Catalog.AllSources(r.Context(), book.LibraryID)

	if !s.catalogOK(w, r, err) {
		return
	}

	people := make([]creditJSON, 0, len(book.People))

	for _, credit := range book.People {
		people = append(people, creditJSON{namedJSON{credit.ID, credit.Name}, credit.Role})
	}

	identifiers := book.Identifiers

	if identifiers == nil {
		identifiers = map[string]string{}
	}

	writeJSON(w, http.StatusOK, "application/json", struct {
		summaryJSON
		Description  string            `json:"description"`
		Language     string            `json:"language"`
		Publisher    string            `json:"publisher"`
		Published    string            `json:"published"`
		Identifiers  map[string]string `json:"identifiers"`
		People       []creditJSON      `json:"people"`
		Subjects     []string          `json:"subjects"`
		Editions     []editionJSON     `json:"editions"`
		Sources      []sourceJSON      `json:"sources"`
		SeriesByHand bool              `json:"seriesByHand"`
	}{
		describeSummary(book.Summary), book.Description, book.Language, book.Publisher, book.Published,
		identifiers, people, book.Subjects, s.describeEditions(book.Editions, callerOf(r).may(Owner)), describeSources(r, sources),
		book.SeriesByHand,
	})
}

// groups is GET /api/v1/authors and GET /api/v1/series, which differ only in the question to the catalog.
func (s *Server) groups(list func(*store.Catalog, context.Context, store.GroupQuery) ([]store.Group, string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		values, limit, ok := readPage(w, r, "library")

		if !ok {
			return
		}

		q := store.GroupQuery{LibraryID: values.Get("library"), After: values.Get("after"), Limit: limit}
		groups, next, err := list(s.options.Catalog, r.Context(), q)

		if !s.catalogOK(w, r, err) {
			return
		}

		sources, err := s.options.Catalog.AllSources(r.Context(), q.LibraryID)

		if !s.catalogOK(w, r, err) {
			return
		}

		writeJSON(w, http.StatusOK, "application/json", map[string]any{
			"items": describeGroups(groups), "next": nextID(next), "sources": describeSources(r, sources),
		})
	}
}

// search is POST /api/v1/search. It changes nothing. It is a POST because the words of a search do not belong in an address, which programs and proxies write into logs.
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	var body struct {
		Text    string `json:"text"`
		Library string `json:"library"`
		Limit   *int   `json:"limit"`
	}

	if !readJSON(w, r, &body) {
		return
	}

	limit := defaultLimit

	if body.Limit != nil {
		limit = *body.Limit
	}

	if limit < 1 || limit > maxLimit {
		writeProblem(w, badRequest)
		return
	}

	found, err := s.options.Catalog.Search(r.Context(), body.Text, body.Library, limit)

	if !s.catalogOK(w, r, err) {
		return
	}

	sources, err := s.options.Catalog.AllSources(r.Context(), body.Library)

	if !s.catalogOK(w, r, err) {
		return
	}

	writeJSON(w, http.StatusOK, "application/json", map[string]any{
		"books": describeSummaries(found.Books), "authors": describeGroups(found.Authors),
		"series": describeGroups(found.Series), "sources": describeSources(r, sources),
	})
}
