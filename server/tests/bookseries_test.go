package tests

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// seriesOf gives the series of a book as people read them: "Saga 1, Other 2.5". It says "by hand" when the owner has set them.
func (s *shelf) seriesOf(t *testing.T, id string) string {
	t.Helper()
	book, err := s.c.Details(t.Context(), id)
	storeOK(t, err)
	var places []string

	for _, place := range book.Series {
		places = append(places, strings.TrimSpace(place.Name+" "+place.Number))
	}

	text := strings.Join(places, ", ")

	if book.SeriesByHand {
		text += " by hand"
	}

	return text
}

// scanAgain does what a scan does when it opens the file of a book: it saves what stands in the file.
func (s *shelf) scanAgain(t *testing.T, bookID string, found store.Book) {
	t.Helper()
	var fileID, tag string
	storeOK(t, s.db.QueryRow(`SELECT f.id, f.change_tag FROM files f JOIN edition_files ef ON ef.file_id = f.id
		JOIN editions e ON e.id = ef.edition_id WHERE e.book_id = ?`, bookID).Scan(&fileID, &tag))
	storeOK(t, s.c.SaveContent(t.Context(), fileID, tag, store.FileContent{Version: 1, Book: found}))
}

func TestSetSeries(t *testing.T) {
	s := newShelf(t)
	inFile := store.Book{Title: "Dune", Series: in("Sand 1", "Classics 7")}
	id := s.add(t, inFile)
	other := s.add(t, store.Book{Title: "Messiah", Series: in("Sand 2")})
	storeWant(t, s.seriesOf(t, id), "Sand 1, Classics 7")

	storeOK(t, s.c.SetSeries(t.Context(), id, &store.Series{Name: "  My Dune ", Number: "2.5"}))
	storeWant(t, s.seriesOf(t, id), "My Dune 2.5 by hand")
	storeWant(t, s.seriesOf(t, other), "Sand 2")
	// Search knows the new name and not the old one.
	storeWant(t, s.search(t, "my dune"), "Dune /  / My Dune 1")
	// No book is in it any more, so nobody finds this series.
	storeWant(t, s.search(t, "classics"), "")

	// A scan opens the file again. The title may change, but the series is the owner's.
	s.scanAgain(t, id, store.Book{Title: "Dune, new", Series: in("Sand 1")})
	storeWant(t, s.seriesOf(t, id), "My Dune 2.5 by hand")
	book, err := s.c.Details(t.Context(), id)
	storeOK(t, err)
	storeWant(t, book.Title, "Dune, new")

	// The same name in the series of another book is the same series.
	storeOK(t, s.c.SetSeries(t.Context(), id, &store.Series{Name: "Sand"}))
	storeWant(t, s.seriesOf(t, id), "Sand by hand")
	storeWant(t, s.cards(t, store.ShelfQuery{Limit: 9}), "Sand*2(Messiah)")

	storeOK(t, s.c.SetSeries(t.Context(), id, nil))
	storeWant(t, s.seriesOf(t, id), " by hand")
	s.scanAgain(t, id, inFile)
	storeWant(t, s.seriesOf(t, id), " by hand")
}

func TestSeriesFromFile(t *testing.T) {
	s := newShelf(t)
	inFile := store.Book{Title: "Dune", Series: in("Sand 1")}
	id := s.add(t, inFile)
	s.scanAgain(t, id, inFile)
	other := s.add(t, store.Book{Title: "Emma"})
	s.scanAgain(t, other, store.Book{Title: "Emma"})
	catalogExec(t, s.db, "UPDATE books SET locked_fields = 'title subseries' WHERE id = ?", id)
	unread := func() int {
		t.Helper()
		count, err := s.c.CountUnread(t.Context(), "s", map[string]int{"EPUB": 1})
		storeOK(t, err)
		return count
	}

	storeWant(t, unread(), 0)
	storeOK(t, s.c.SetSeries(t.Context(), id, &store.Series{Name: "Mine"}))
	storeOK(t, s.c.SetSeries(t.Context(), id, &store.Series{Name: "Mine", Number: "4"}))
	var locked string
	storeOK(t, s.db.QueryRow("SELECT locked_fields FROM books WHERE id = ?", id).Scan(&locked))
	storeWant(t, locked, "title subseries series")
	storeWant(t, unread(), 0)

	// What the file says comes back at once, without opening the file again.
	storeOK(t, s.c.SeriesFromFile(t.Context(), id))
	storeWant(t, s.seriesOf(t, id), "Sand 1")
	storeOK(t, s.db.QueryRow("SELECT locked_fields FROM books WHERE id = ?", id).Scan(&locked))
	storeWant(t, locked, "title subseries")
	storeWant(t, unread(), 0)
	s.scanAgain(t, id, inFile)
	storeWant(t, s.seriesOf(t, id), "Sand 1")
	storeWant(t, unread(), 0)

	// Without anything set by hand, nothing happens, and no file is opened for nothing.
	storeOK(t, s.c.SeriesFromFile(t.Context(), id))
	storeWant(t, s.seriesOf(t, id), "Sand 1")
	storeWant(t, unread(), 0)
}

func TestSetSeriesRefuses(t *testing.T) {
	s := newShelf(t)
	id := s.add(t, store.Book{Title: "Dune", Series: in("Sand 1")})

	for _, bad := range []store.Series{
		{Name: ""}, {Name: "  "}, {Name: "a\nb"}, {Name: "a\u202eb"}, {Name: strings.Repeat("x", 201)}, {Name: "x", Number: "one"}, {Name: "x", Number: "-1"},
		{Name: "x", Number: "1e5"}, {Name: "x", Number: "NaN"}, {Name: "x", Number: "0x10"}, {Name: "x", Number: "1,5"}, {Name: "x", Number: "100000"}, {Name: "x", Number: "1.2345"},
	} {
		if err := s.c.SetSeries(t.Context(), id, &bad); !errors.Is(err, store.ErrSeries) {
			t.Errorf("%+v = %v, want ErrSeries", bad, err)
		}
	}

	storeWant(t, s.seriesOf(t, id), "Sand 1")

	for _, good := range []store.Series{{Name: strings.Repeat("ä", 200)}, {Name: "x", Number: "0"}, {Name: "x", Number: "99999"}, {Name: "x", Number: " 1.50 "}, {Name: "x", Number: "0.125"}} {
		storeOK(t, s.c.SetSeries(t.Context(), id, &good))
	}

	// Hidden books, and books of a removed library, are not there for anybody.
	catalogExec(t, s.db, "UPDATE books SET hidden_at = ?", catalogTime)

	for _, id := range []string{id, "unknown"} {
		if err := s.c.SetSeries(t.Context(), id, nil); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("setting %s = %v, want ErrNotFound", id, err)
		}

		if err := s.c.SeriesFromFile(t.Context(), id); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("the file of %s = %v, want ErrNotFound", id, err)
		}
	}
}

func TestSeriesAnswer(t *testing.T) {
	b := newBrowseTest(t)
	path := "/api/v1/books/" + b.dune
	last := b.options.Events.Last()
	patch := func(body string) (series []string, byHand bool) {
		t.Helper()
		w := b.send("PATCH", path, body, "Authorization", b.anna)
		storeWant(t, w.Code, 200)
		var book struct {
			Series       []struct{ Name, Number string }
			SeriesByHand bool
			Editions     []struct{ Files []struct{ Path string } }
		}

		storeOK(t, json.Unmarshal(w.Body.Bytes(), &book))
		// It is the whole book, as the owner sees it.
		storeWant(t, book.Editions[0].Files[0].Path, "file2.x")

		for _, place := range book.Series {
			series = append(series, place.Name+" "+place.Number)
		}

		return series, book.SeriesByHand
	}

	want := func(body, series string, byHand bool) {
		t.Helper()
		got, hand := patch(body)

		if strings.Join(got, ", ") != series || hand != byHand {
			t.Errorf("%s = %q %v, want %q %v", body, got, hand, series, byHand)
		}
	}

	want(`{"series":{"name":"Mine","number":"2.50"}}`, "Mine 2.5", true)
	want(`{"series":{"name":"Mine"}}`, "Mine ", true)
	want(`{"series":null}`, "", true)
	want(`{"seriesFromFile":true}`, "Dune 1", false)

	// Other open pages hear of it at once.
	news, _ := b.options.Events.Since(last)

	if len(news) != 4 || news[0].Name != "library-changed" {
		t.Errorf("events = %+v, want four times library-changed", news)
	}

	for _, body := range []string{`{}`, `{"seriesFromFile":false}`, `{"series":null,"seriesFromFile":true}`, `{"series":"Mine"}`, `{"series":{"name":"x","position":1}}`, `{"title":"x"}`, `{"series":{"name":"x","number":2}}`} {
		wantProblem(t, b.send("PATCH", path, body, "Authorization", b.anna), 400, "bad-request")
	}

	wantProblem(t, b.send("PATCH", path, `{"series":{"name":""}}`, "Authorization", b.anna), 422, "bad-series")
	wantProblem(t, b.send("PATCH", path, `{"series":{"name":"x","number":"two"}}`, "Authorization", b.anna), 422, "bad-series")
	wantProblem(t, b.send("PATCH", "/api/v1/books/unknown", `{"series":null}`, "Authorization", b.anna), 404, "not-found")
	wantProblem(t, b.send("PATCH", path, `{"series":null}`, "Authorization", b.bob), 403, "not-allowed")

	if strings.Contains(b.log.String(), "Mine") {
		t.Error("the name of a series is in the log")
	}
}
