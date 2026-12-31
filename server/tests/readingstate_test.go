package tests

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type placeAnswer struct {
	Locator          json.RawMessage
	TotalProgression float64
	Version          int
	Device           string
	UpdatedAt        *string
}

type stateAnswer struct {
	Status                string
	Favorite              bool
	StartedAt, FinishedAt *string
}

// stateTest is the browse server with a second sign-in for Bob, his "tablet". Both books have an EPUB edition.
type stateTest struct {
	*browseTest
	tablet, epub, pdf, omensEdition string
}

func newStateTest(t *testing.T) *stateTest {
	t.Helper()
	s := &stateTest{browseTest: newBrowseTest(t), epub: "e-epub", pdf: "e-pdf", omensEdition: "e-omens"}
	s.tablet, _ = s.token(t, "Bob", "tablet")
	catalogExec(t, s.db, "DELETE FROM editions")

	for _, e := range [][3]string{{s.epub, s.dune, "EPUB"}, {s.pdf, s.dune, "PDF"}, {s.omensEdition, s.omens, "EPUB"}} {
		catalogEdition(t, s.db, e[0], e[1], e[2])
	}

	return s
}

func (s *stateTest) place(t *testing.T, bearer, edition string) placeAnswer {
	t.Helper()

	return decodeAnswer[placeAnswer](t, s.send("GET", "/api/v1/editions/"+edition+"/progress", "", "Authorization", bearer), 200)
}

func placeBody(chapter string, total float64, base int) string {
	return fmt.Sprintf(`{"locator":{"href":"%s","type":"application/xhtml+xml","locations":{"progression":0.5}},"totalProgression":%g,"baseVersion":%d}`, chapter, total, base)
}

func (s *stateTest) save(bearer, edition, body string) (int, string) {
	w := s.send("PUT", "/api/v1/editions/"+edition+"/progress", body, "Authorization", bearer)

	return w.Code, w.Body.String()
}

func (s *stateTest) mustSave(t *testing.T, bearer, edition, chapter string, total float64, base int) placeAnswer {
	t.Helper()

	return decodeAnswer[placeAnswer](t, s.send("PUT", "/api/v1/editions/"+edition+"/progress", placeBody(chapter, total, base), "Authorization", bearer), 200)
}

func (s *stateTest) state(t *testing.T, bearer, book string) stateAnswer {
	t.Helper()

	return decodeAnswer[stateAnswer](t, s.send("GET", "/api/v1/books/"+book+"/state", "", "Authorization", bearer), 200)
}

func (s *stateTest) set(t *testing.T, bearer, book, body string) stateAnswer {
	t.Helper()

	return decodeAnswer[stateAnswer](t, s.send("PUT", "/api/v1/books/"+book+"/state", body, "Authorization", bearer), 200)
}

// Two pretend devices disagree, and the second one is told. Nothing is overwritten.
func TestTwoDevicesAndOnePlace(t *testing.T) {
	s := newStateTest(t)

	if got := s.place(t, s.bob, s.epub); string(got.Locator) != "null" || got.Version != 0 || got.UpdatedAt != nil || got.Device != "" {
		t.Fatalf("before: %+v", got)
	}

	first := s.mustSave(t, s.bob, s.epub, "one.xhtml", 0.1, 0)

	if first.Version != 1 || first.Device != "phone" || first.UpdatedAt == nil || first.TotalProgression != 0.1 {
		t.Fatalf("first save: %+v", first)
	}

	second := s.mustSave(t, s.tablet, s.epub, "five.xhtml", 0.5, 1)

	if second.Version != 2 || second.Device != "tablet" {
		t.Fatalf("second save: %+v", second)
	}

	// The phone did not hear of the tablet. It is further in the book, and still it is told.
	for _, base := range []int{1, 0, 3} {
		status, body := s.save(s.bob, s.epub, placeBody("nine.xhtml", 0.9, base))
		var refused struct {
			Type    string
			Current placeAnswer
		}
		storeOK(t, json.Unmarshal([]byte(body), &refused))

		if status != 409 || refused.Type != "urn:almagest:problem:newer-place" || refused.Current.Version != 2 || refused.Current.Device != "tablet" ||
			!strings.Contains(string(refused.Current.Locator), "five.xhtml") {
			t.Fatalf("base %d: %d %s", base, status, body)
		}
	}

	if got := s.place(t, s.bob, s.epub); got.Version != 2 || !strings.Contains(string(got.Locator), "five.xhtml") || got.TotalProgression != 0.5 {
		t.Fatalf("after the refusals: %+v", got)
	}

	// The reader chose the phone's place.
	if got := s.mustSave(t, s.bob, s.epub, "nine.xhtml", 0.9, 2); got.Version != 3 {
		t.Fatalf("after choosing: %+v", got)
	}

	// Each edition and each person has an own place.
	if got := s.place(t, s.bob, s.pdf); got.Version != 0 {
		t.Errorf("the PDF has the place of the EPUB: %+v", got)
	}

	if got := s.place(t, s.anna, s.epub); got.Version != 0 {
		t.Errorf("Anna sees Bob's place: %+v", got)
	}

	if strings.Contains(s.log.String(), "nine.xhtml") {
		t.Error("a place is in the log")
	}
}

func TestOnlyOneOfTwoSavesAtTheSameMomentWins(t *testing.T) {
	s := newStateTest(t)
	s.compare = false

	for round := range 10 {
		var wait sync.WaitGroup
		results := make(chan int, 4)

		for i := range 4 {
			wait.Go(func() {
				status, _ := s.save(s.bob, s.epub, placeBody(fmt.Sprintf("c%d.xhtml", i), 0.2, round))
				results <- status
			})
		}

		wait.Wait()
		close(results)
		saved := 0

		for status := range results {
			switch status {
			case 200:
				saved++
			case 409:
			default:
				t.Fatalf("status %d", status)
			}
		}

		if saved != 1 {
			t.Fatalf("round %d: %d saves won", round, saved)
		}
	}

	if got := s.place(t, s.bob, s.epub); got.Version != 10 {
		t.Fatalf("version %d, want 10", got.Version)
	}
}

func TestThePlaceIsKeptAsItWasSent(t *testing.T) {
	s := newStateTest(t)
	locator := `{"href":"a b.xhtml","type":"application/pdf","title":"<Ünïcode>","locations":{"progression":0.123456789012345678,"position":9007199254740993},"rects":[[0.1,0.2,0.3,0.4]]}`
	status, body := s.save(s.bob, s.epub, "{\"locator\": "+locator+" ,\n\"totalProgression\":1,\"baseVersion\":0}")

	if status != 200 {
		t.Fatalf("save = %d %s", status, body)
	}

	got := string(s.place(t, s.bob, s.epub).Locator)

	for _, part := range []string{"0.123456789012345678", "9007199254740993", `"rects":[[0.1,0.2,0.3,0.4]]`, "a b.xhtml"} {
		if !strings.Contains(got, part) {
			t.Errorf("the place lost %s: %s", part, got)
		}
	}
}

func TestBadPlaces(t *testing.T) {
	s := newStateTest(t)
	long := `{"href":"a","type":"b","text":"` + strings.Repeat("x", 8200) + `"}`

	for name, test := range map[string]struct {
		body   string
		status int
	}{
		"no href":         {`{"locator":{"type":"b"},"totalProgression":0,"baseVersion":0}`, 422},
		"empty type":      {`{"locator":{"href":"a","type":""},"totalProgression":0,"baseVersion":0}`, 422},
		"href a number":   {`{"locator":{"href":1,"type":"b"},"totalProgression":0,"baseVersion":0}`, 422},
		"a text":          {`{"locator":"page 3","totalProgression":0,"baseVersion":0}`, 422},
		"a list":          {`{"locator":[],"totalProgression":0,"baseVersion":0}`, 422},
		"too long":        {`{"locator":` + long + `,"totalProgression":0,"baseVersion":0}`, 422},
		"above 1":         {placeBody("a", 1.01, 0), 422},
		"below 0":         {placeBody("a", -0.01, 0), 422},
		"negative base":   {placeBody("a", 0, -1), 422},
		"no locator":      {`{"totalProgression":0,"baseVersion":0}`, 400},
		"no progression":  {`{"locator":{"href":"a","type":"b"},"baseVersion":0}`, 400},
		"no base":         {`{"locator":{"href":"a","type":"b"},"totalProgression":0}`, 400},
		"another field":   {`{"locator":{"href":"a","type":"b"},"totalProgression":0,"baseVersion":0,"user":"u1"}`, 400},
		"not JSON at all": {`{`, 400},
	} {
		s.compare = false

		if status, body := s.save(s.bob, s.epub, test.body); status != test.status {
			t.Errorf("%s: %d %s, want %d", name, status, body, test.status)
		}
	}

	s.compare = true

	if got := s.place(t, s.bob, s.epub); got.Version != 0 {
		t.Fatalf("a bad place was saved: %+v", got)
	}
}

func TestStatusAndFavourite(t *testing.T) {
	s := newStateTest(t)

	if got := s.state(t, s.bob, s.dune); got.Status != "UNREAD" || got.Favorite || got.StartedAt != nil || got.FinishedAt != nil {
		t.Fatalf("before: %+v", got)
	}

	// The first saved place starts the book.
	s.mustSave(t, s.bob, s.epub, "one.xhtml", 0.1, 0)
	started := s.state(t, s.bob, s.dune)

	if started.Status != "READING" || started.StartedAt == nil || started.Favorite {
		t.Fatalf("after the first place: %+v", started)
	}

	if got := s.set(t, s.bob, s.dune, `{"favorite":true}`); got.Status != "READING" || !got.Favorite {
		t.Fatalf("favourite: %+v", got)
	}

	finished := s.set(t, s.bob, s.dune, `{"status":"FINISHED"}`)

	if finished.Status != "FINISHED" || !finished.Favorite || finished.FinishedAt == nil || *finished.StartedAt != *started.StartedAt {
		t.Fatalf("finished: %+v", finished)
	}

	// A new place in a finished book leaves it finished.
	s.mustSave(t, s.bob, s.epub, "two.xhtml", 0.2, 1)

	if got := s.state(t, s.bob, s.dune); got.Status != "FINISHED" || got.FinishedAt == nil {
		t.Fatalf("after reading again: %+v", got)
	}

	if got := s.set(t, s.bob, s.dune, `{"status":"SET_ASIDE","favorite":false}`); got.Status != "SET_ASIDE" || got.Favorite || got.FinishedAt != nil {
		t.Fatalf("set aside: %+v", got)
	}

	if got := s.state(t, s.anna, s.dune); got.Status != "UNREAD" || got.Favorite {
		t.Errorf("Anna sees Bob's state: %+v", got)
	}

	s.compare = false

	for _, body := range []string{`{}`, `{"status":"DONE"}`, `{"status":""}`, `{"favorite":"yes"}`, `{"user":"u1"}`} {
		if w := s.send("PUT", "/api/v1/books/"+s.dune+"/state", body, "Authorization", s.bob); w.Code != 400 {
			t.Errorf("%s = %d", body, w.Code)
		}
	}
}

func TestAFavouriteStartsWithItsFirstPlaceAndKeepsItsEnd(t *testing.T) {
	s := newStateTest(t)

	// The favourite makes a row with UNREAD before any place is saved.
	if got := s.set(t, s.bob, s.dune, `{"favorite":true}`); got.Status != "UNREAD" {
		t.Fatalf("favourite: %+v", got)
	}

	s.mustSave(t, s.bob, s.epub, "one.xhtml", 0.1, 0)

	if got := s.state(t, s.bob, s.dune); got.Status != "READING" || got.StartedAt == nil || !got.Favorite {
		t.Fatalf("after the first place: %+v", got)
	}

	finished := s.set(t, s.bob, s.dune, `{"status":"FINISHED"}`)
	time.Sleep(2 * time.Millisecond)
	again := s.set(t, s.bob, s.dune, `{"status":"FINISHED"}`)

	if finished.FinishedAt == nil || again.FinishedAt == nil || *again.FinishedAt != *finished.FinishedAt {
		t.Fatalf("the end moved: %v then %v", finished.FinishedAt, again.FinishedAt)
	}
}

func TestContinueReading(t *testing.T) {
	s := newStateTest(t)
	home := func(bearer string) []string {
		t.Helper()
		w := s.send("GET", "/api/v1/home", "", "Authorization", bearer)
		var answer struct {
			Continue []struct {
				Book             struct{ Title string }
				EditionID        *string
				TotalProgression float64
			}
		}

		if w.Code != 200 {
			t.Fatalf("home = %d %s", w.Code, w.Body)
		}

		storeOK(t, json.Unmarshal(w.Body.Bytes(), &answer))

		if answer.Continue == nil {
			t.Fatalf("continue is not a list: %s", w.Body)
		}

		lines := []string{}

		for _, c := range answer.Continue {
			edition := "none"

			if c.EditionID != nil {
				edition = *c.EditionID
			}

			lines = append(lines, fmt.Sprintf("%s %s %g", c.Book.Title, edition, c.TotalProgression))
		}

		return lines
	}
	want := func(bearer string, lines ...string) {
		t.Helper()

		if got := strings.Join(home(bearer), "; "); got != strings.Join(lines, "; ") {
			t.Errorf("continue = %q, want %q", got, strings.Join(lines, "; "))
		}
	}

	want(s.bob)
	s.mustSave(t, s.bob, s.epub, "one.xhtml", 0.1, 0)
	time.Sleep(2 * time.Millisecond)
	s.set(t, s.bob, s.omens, `{"status":"READING"}`)
	want(s.bob, "Omens none 0", "Dune e-epub 0.1")
	time.Sleep(2 * time.Millisecond)
	// The PDF was read last, so it is the one to continue.
	s.mustSave(t, s.bob, s.pdf, "page", 0.7, 0)
	want(s.bob, "Dune e-pdf 0.7", "Omens none 0")
	want(s.anna)
	s.set(t, s.bob, s.dune, `{"status":"FINISHED"}`)
	want(s.bob, "Omens none 0")
	catalogExec(t, s.db, "UPDATE books SET hidden_at = ? WHERE id = ?", catalogTime, s.omens)
	want(s.bob)
}

func TestReadingStateNeedsAPersonAndABook(t *testing.T) {
	s := newStateTest(t)
	password, _ := s.appPassword(t, s.bob, "e-reader")
	paths := []string{"GET /api/v1/editions/e-epub/progress", "PUT /api/v1/editions/e-epub/progress", "GET /api/v1/books/" + s.dune + "/state", "PUT /api/v1/books/" + s.dune + "/state"}
	bodies := map[string]string{paths[1]: placeBody("a", 0, 0), paths[3]: `{"favorite":true}`}

	for _, line := range paths {
		method, path, _ := strings.Cut(line, " ")

		for _, header := range []string{"", basic("Bob", password)} {
			if w := s.send(method, path, bodies[line], "Authorization", header); w.Code != 401 {
				t.Errorf("%s with %q = %d", line, header, w.Code)
			}
		}

		unknown := strings.NewReplacer("e-epub", "nothing", s.dune, "nothing").Replace(path)
		wantNoFile(t, s.send(method, unknown, bodies[line], "Authorization", s.bob), 404, "not-found")
	}

	// A browser needs the header against forged requests.
	cookie, _ := s.login(t, "Bob")
	w := s.send("PUT", "/api/v1/books/"+s.dune+"/state", `{"favorite":true}`, "Cookie", "almagest_session="+cookie.Value)
	wantNoFile(t, w, 403, "csrf-needed")

	catalogExec(t, s.db, "UPDATE books SET hidden_at = ? WHERE id = ?", catalogTime, s.dune)

	for _, line := range paths {
		method, path, _ := strings.Cut(line, " ")
		wantNoFile(t, s.send(method, path, bodies[line], "Authorization", s.bob), 404, "not-found")
	}
}
