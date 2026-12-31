package tests

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// in puts a book into series: in("Saga 1", "Other 2.5").
func in(places ...string) []store.Series {
	var series []store.Series

	for _, place := range places {
		cut := strings.LastIndex(place, " ")
		series = append(series, store.Series{Name: place[:cut], Number: place[cut+1:]})
	}

	return series
}

// card gives "Saga*3(One)" for a series of three books whose picture is the one of "One", and "Emma" for a book that stands alone.
func card(c store.Card) string {
	if c.Series == nil {
		if c.Books != 1 {
			return fmt.Sprintf("%s has %d books", c.Book.Title, c.Books)
		}

		return c.Book.Title
	}

	return fmt.Sprintf("%s*%d(%s)", c.Series.Name, c.Books, c.Book.Title)
}

// cards reads the whole shelf with small pages, with "|" between two pages.
func (s *shelf) cards(t *testing.T, q store.ShelfQuery) string {
	t.Helper()
	var pages []string

	for range 1000 {
		cards, next, err := s.c.Shelf(t.Context(), q)
		storeOK(t, err)
		var names []string

		for _, c := range cards {
			names = append(names, card(c))
		}

		pages = append(pages, strings.Join(names, ", "))

		if next == "" {
			return strings.Join(pages, " | ")
		}

		if len(cards) != q.Limit || cards[len(cards)-1].ID != next {
			t.Fatalf("a page of %d cards has the next one %q, want %d cards and the id of the last one", len(cards), next, q.Limit)
		}

		q.After = next
	}

	t.Fatal("the shelf has no end")
	return ""
}

func TestShelfOrder(t *testing.T) {
	s := newShelf(t)
	s.add(t, store.Book{Title: "Zebra", Series: in("Night 2")})
	s.add(t, store.Book{Title: "Yak", Series: in("Night 1")})
	s.add(t, store.Book{Title: "emma"})
	s.add(t, store.Book{Title: "Dune", Series: in("The Dune Tales 1")})
	s.add(t, store.Book{Title: "Children", Series: in("The Dune Tales 3")})
	s.add(t, store.Book{Title: "Heretics", Series: in("The Dune Tales 2.5")})
	s.add(t, store.Book{Title: "The Hobbit", SortTitle: "Hobbit, The"})
	s.add(t, store.Book{Title: "Alone", Series: in("Short 1")})

	// "The Dune Tales" stands under D, as "The Hobbit" stands under H. "Short" has one book, so the book itself is there.
	const byTitle = "Alone, The Dune Tales*3(Dune), emma, The Hobbit, Night*2(Yak)"
	storeWant(t, s.cards(t, store.ShelfQuery{Limit: 100}), byTitle)
	storeWant(t, s.cards(t, store.ShelfQuery{Limit: 5, Order: "title"}), byTitle)
	storeWant(t, s.cards(t, store.ShelfQuery{Limit: 2}), "Alone, The Dune Tales*3(Dune) | emma, The Hobbit | Night*2(Yak)")

	// A series is as new as its newest book.
	const byTime = "Alone, The Hobbit, The Dune Tales*3(Dune), emma, Night*2(Yak)"
	storeWant(t, s.cards(t, store.ShelfQuery{Limit: 100, Order: "added"}), byTime)
	storeWant(t, s.cards(t, store.ShelfQuery{Limit: 1, Order: "added"}), strings.ReplaceAll(byTime, ", ", " | "))

	for _, order := range []string{"series", "TITLE", "x; DROP TABLE books"} {
		if _, _, err := s.c.Shelf(t.Context(), store.ShelfQuery{Limit: 1, Order: order}); !errors.Is(err, store.ErrOrder) {
			t.Errorf("order %q = %v, want ErrOrder", order, err)
		}
	}

	if _, _, err := s.c.Shelf(t.Context(), store.ShelfQuery{}); err == nil {
		t.Error("a page of 0 cards was given")
	}
}

// A card has everything that the grid shows, so no second question is needed.
func TestShelfCard(t *testing.T) {
	s := newShelf(t)
	cover := store.Cover{Key: strings.Repeat("ab", 16), Palette: "#112233 #445566 #778899", ThumbHash: "abc", Ratio: 0.625}
	s.add(t, store.Book{Title: "One", Series: in("Saga 1"), People: by("Ann One")})
	s.add(t, store.Book{Title: "Two", Series: in("Saga 2"), People: by("Bob Two"), Cover: cover})
	s.add(t, store.Book{Title: "Three", Series: in("Saga 3"), Cover: cover})
	s.add(t, store.Book{Title: "Solo", Series: in("Tiny 7"), People: by("Cy Solo")})
	cards, _, err := s.c.Shelf(t.Context(), store.ShelfQuery{Limit: 10})
	storeOK(t, err)
	storeWant(t, len(cards), 2)

	// The first book has no picture, so the first one with a picture stands for the series.
	saga := cards[0]
	storeWant(t, card(saga), "Saga*3(Two)")
	storeWant(t, saga.Book.Cover, cover)
	storeWant(t, saga.Book.Authors[0].Name, "Bob Two")
	storeWant(t, saga.Series.ID, saga.Book.Series[0].ID)

	solo := cards[1]
	storeWant(t, card(solo), "Solo")
	storeWant(t, solo.Book.ID, s.ids["Solo"])
	storeWant(t, solo.Book.Series[0].Name+solo.Book.Series[0].Number, "Tiny7")
	storeWant(t, strings.Join(solo.Book.Formats, ","), "EPUB")

	// The ids of the two kinds can never be mixed up.
	if saga.ID == saga.Series.ID || solo.ID == solo.Book.ID || saga.ID[0] == solo.ID[0] {
		t.Errorf("ids = %q and %q, want a mark in front that says what they are", saga.ID, solo.ID)
	}
}

// Nobody may lose a book by looking at series: each book is on a card of its own or in a series that has a card.
func TestShelfHasEveryBook(t *testing.T) {
	s := newShelf(t)
	s.add(t, store.Book{Title: "Both", Series: in("Long 1", "Short 1")})
	s.add(t, store.Book{Title: "Second", Series: in("Long 2")})
	s.add(t, store.Book{Title: "In two short ones", Series: in("Tiny 1", "Small 1")})
	s.add(t, store.Book{Title: "No number", Series: in("Long ")})
	s.add(t, store.Book{Title: "Left", Series: in("East 1", "West 1")})
	s.add(t, store.Book{Title: "Right", Series: in("East 2", "West 2")})
	storeWant(t, s.cards(t, store.ShelfQuery{Limit: 100}), "East*2(Left), In two short ones, Long*3(Both), West*2(Left)")
}

func TestShelfFilters(t *testing.T) {
	s := newShelf(t)
	catalogExec(t, s.db, `INSERT INTO libraries (id, name, kind, created_at) VALUES ('m', 'More', 'EBOOK', '`+catalogTime+`')`)
	s.add(t, store.Book{Title: "One", Series: in("Saga 1")})
	s.add(t, store.Book{Title: "Two", Series: in("Saga 2")})
	s.add(t, store.Book{Title: "Three", Series: in("Saga 3"), LibraryID: "m"})
	storeWant(t, s.cards(t, store.ShelfQuery{Limit: 9}), "Saga*3(One)")
	storeWant(t, s.cards(t, store.ShelfQuery{Limit: 9, LibraryID: "l"}), "Saga*2(One)")
	// In this library the series has one book, so the book is there and not the series.
	storeWant(t, s.cards(t, store.ShelfQuery{Limit: 9, LibraryID: "m"}), "Three")

	// Hidden books and removed libraries do not count.
	catalogExec(t, s.db, "UPDATE books SET hidden_at = ? WHERE id = ?", catalogTime, s.ids["One"])
	storeWant(t, s.cards(t, store.ShelfQuery{Limit: 9}), "Saga*2(Two)")
	catalogExec(t, s.db, "UPDATE libraries SET removed_at = ? WHERE id = 'm'", catalogTime)
	storeWant(t, s.cards(t, store.ShelfQuery{Limit: 9}), "Two")

	// "m" was removed, and "no" was never there.
	for _, id := range []string{"m", "no"} {
		if _, _, err := s.c.Shelf(t.Context(), store.ShelfQuery{Limit: 9, LibraryID: id}); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("library %q = %v, want ErrNotFound", id, err)
		}
	}
}

func TestShelfCursor(t *testing.T) {
	s := newShelf(t)
	s.add(t, store.Book{Title: "A one", Series: in("Mid 1")})
	s.add(t, store.Book{Title: "B two", Series: in("Mid 2")})
	s.add(t, store.Book{Title: "Apple"})
	s.add(t, store.Book{Title: "Pear"})
	after := func(id, order string) string {
		t.Helper()
		return s.cards(t, store.ShelfQuery{Limit: 9, After: id, Order: order})
	}
	cards, _, err := s.c.Shelf(t.Context(), store.ShelfQuery{Limit: 9})
	storeOK(t, err)
	storeWant(t, len(cards), 3)
	apple, mid := cards[0].ID, cards[1].ID
	storeWant(t, after(apple, ""), "Mid*2(A one), Pear")
	storeWant(t, after(mid, ""), "Pear")

	// A series can shrink to one book between two pages, and a book can come into a series. The list goes on behind the old place.
	catalogExec(t, s.db, "UPDATE books SET hidden_at = ? WHERE id = ?", catalogTime, s.ids["A one"])
	storeWant(t, after(mid, ""), "Pear")
	catalogExec(t, s.db, "UPDATE books SET hidden_at = NULL")
	catalogExec(t, s.db, "INSERT INTO book_series (book_id, series_id, position) SELECT ?, id, 3 FROM series WHERE name = 'Mid'", s.ids["Apple"])
	storeWant(t, after(apple, ""), "Mid*3(A one), Pear")

	// All books of the series are gone: with the title the place is still known, with the time it is not.
	catalogExec(t, s.db, "UPDATE books SET hidden_at = ? WHERE id <> ?", catalogTime, s.ids["Pear"])
	storeWant(t, after(mid, ""), "Pear")

	for _, id := range []string{"unknown", "s:unknown", "b:unknown", mid[2:], "x:" + mid[2:], ":", "s:"} {
		for _, order := range []string{"title", "added"} {
			if _, _, err := s.c.Shelf(t.Context(), store.ShelfQuery{Limit: 9, After: id, Order: order}); !errors.Is(err, store.ErrCursor) {
				t.Errorf("after %q by %s = %v, want ErrCursor", id, order, err)
			}
		}
	}
}

// Two series and two books with the same name, or from the same moment, must not be lost at the border of a page.
func TestShelfEqualNames(t *testing.T) {
	s := newShelf(t)

	for _, name := range []string{"same", "Same", "sAme", "saMe", "samE"} {
		s.add(t, store.Book{Title: "Same"})
		s.add(t, store.Book{Title: "Part", Series: in(name + " 1")})
		s.add(t, store.Book{Title: "Part", Series: in(name + " 2")})
	}

	catalogExec(t, s.db, "UPDATE books SET added_at = ?", catalogTime)

	for _, order := range []string{"title", "added"} {
		all := strings.Split(s.cards(t, store.ShelfQuery{Limit: 100, Order: order}), ", ")
		storeWant(t, len(all), 10)

		for limit := 1; limit < 6; limit++ {
			got := strings.Split(strings.ReplaceAll(s.cards(t, store.ShelfQuery{Limit: limit, Order: order}), " | ", ", "), ", ")

			if !slices.Equal(got, all) {
				t.Errorf("by %s in pages of %d = %q, want %q", order, limit, got, all)
			}
		}
	}
}

// TestShelfManyBooks keeps the grid fast with 20,000 books. The limit is high because the race detector on GitHub is slow.
func TestShelfManyBooks(t *testing.T) {
	t.Parallel()
	s := newShelf(t)
	catalogExec(t, s.db, `CREATE TEMP TABLE n AS WITH RECURSIVE c(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM c WHERE i < 20000) SELECT i FROM c;
		INSERT INTO series (id, name) SELECT 's' || i, 'Saga ' || (i * 7919 % 2000) || ' ' || i FROM n WHERE i <= 2000;
		INSERT INTO books (id, library_id, title, sort_title, added_at) SELECT 'b' || i, 'l', 'Title ' || (i * 7919 % 20000), 'Title ' || (i * 7919 % 20000), '2026-12-01T00:00:00.' || printf('%03d', i % 1000) || 'Z' FROM n;
		INSERT INTO book_series (book_id, series_id, position) SELECT 'b' || i, 's' || (i % 2000 + 1), i FROM n WHERE i % 4 <> 0`)

	for name, q := range map[string]store.ShelfQuery{
		"first page": {Limit: 60}, "one library": {Limit: 60, LibraryID: "l"}, "newest": {Limit: 60, Order: "added"},
		"a page behind a series": {Limit: 60, After: "s:s1000"}, "a page behind a book": {Limit: 60, After: "b:b10500", Order: "added"},
	} {
		begin := time.Now()
		cards, _, err := s.c.Shelf(t.Context(), q)
		took := time.Since(begin)
		t.Logf("%s: %s", name, took)

		if err != nil || len(cards) != 60 || took > 5*time.Second {
			t.Errorf("%s: %d cards in %s, %v, want 60 within 5 seconds", name, len(cards), took, err)
		}
	}
}

func TestShelfAnswer(t *testing.T) {
	b := newBrowseTest(t)
	b.shelf.add(t, store.Book{Title: "Messiah", Series: in("Dune 2")})
	sources := `"sources":[` + emptyReader + `,` + novelsReader + `]}`
	dune := `{"id":"s:series1","series":{"id":"series1","name":"Dune"},"books":2,"book":{` + duneSummary + `}}`
	omens := `{"id":"b:OMENS","series":null,"books":1,"book":{` + omensSummary + `}}`
	wantJSON(t, b.get(t, b.bob, "/api/v1/shelf"), `{"items":[`+dune+`,`+omens+`],"next":null,`+sources)
	wantJSON(t, b.get(t, b.bob, "/api/v1/shelf?order=added&limit=1"), `{"items":[`+dune+`],"next":"s:series1",`+sources)
	wantJSON(t, b.get(t, b.bob, "/api/v1/shelf?library=empty"), `{"items":[],"next":null,"sources":[`+emptyReader+`]}`)

	for _, query := range []string{"limit=0", "limit=101", "order=series", "author=x", "library=l&library=l"} {
		wantProblem(t, b.send("GET", "/api/v1/shelf?"+query, "", "Authorization", b.bob), 400, "bad-query")
	}

	wantProblem(t, b.send("GET", "/api/v1/shelf?after=x", "", "Authorization", b.bob), 400, "bad-cursor")
	wantProblem(t, b.send("GET", "/api/v1/shelf?library=no", "", "Authorization", b.bob), 404, "not-found")
}
