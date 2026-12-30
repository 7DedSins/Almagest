package tests

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/events"
	"github.com/7DedSins/Almagest/server/internal/httpx"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/store"
)

const eventsPath = "/api/v1/events"

func TestEventHub(t *testing.T) {
	h := events.NewHub()
	names := func(list []events.Event) string {
		var text []string

		for _, e := range list {
			text = append(text, e.Name+string(e.Data))
		}

		return strings.Join(text, " ")
	}
	// Somebody new missed something: nobody knows what they show.
	start, missed := h.Since("")
	storeWant(t, missed, true)
	storeWant(t, len(start), 0)
	position := h.Last()
	h.Publish("a", map[string]int{"n": 1})
	h.Publish("b", struct{}{})
	got, missed := h.Since(position)
	storeWant(t, missed, false)
	storeWant(t, names(got), `a{"n":1} b{}`)
	storeWant(t, h.Last(), got[1].ID)
	got, missed = h.Since(got[0].ID)
	storeWant(t, missed, false)
	storeWant(t, names(got), "b{}")
	got, missed = h.Since(h.Last())
	storeWant(t, missed, false)
	storeWant(t, len(got), 0)
	// The id of another run, or one that never was.
	other := events.NewHub()
	other.Publish("a", nil)

	for _, id := range []string{other.Last(), "x", "-", h.Last() + "0", h.Last() + "x", strings.Split(h.Last(), "-")[0] + "--1"} {
		if _, missed := h.Since(id); !missed {
			t.Errorf("Since(%q) did not miss anything", id)
		}
	}

	// 256 events are kept. One more, and the first position is too old.
	position = h.Last()

	for range 256 {
		h.Publish("c", nil)
	}

	got, missed = h.Since(position)
	storeWant(t, missed, false)
	storeWant(t, len(got), 256)
	h.Publish("c", nil)
	_, missed = h.Since(position)
	storeWant(t, missed, true)
	// The channel for news closes with the next event, for everybody who waits.
	news := h.News()

	select {
	case <-news:
		t.Error("news before anything happened")
	default:
	}

	h.Publish("d", nil)
	<-news
}

// eventLine is one open connection to the events.
type eventLine struct {
	resp   *http.Response
	reader *bufio.Reader
	// comments counts the signs of life that next has skipped.
	comments int
	cancel   context.CancelFunc
}

// openLine uses a real server on this computer, because httptest's recorder cannot stay open.
func openLine(t *testing.T, address string, headers ...string) *eventLine {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r, err := http.NewRequestWithContext(ctx, "GET", address+eventsPath, nil)
	storeOK(t, err)

	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}

	resp, err := http.DefaultClient.Do(r)

	if err != nil {
		cancel()
		t.Fatal(err)
	}

	l := &eventLine{resp: resp, reader: bufio.NewReader(resp.Body), cancel: cancel}
	t.Cleanup(l.close)
	return l
}

func (l *eventLine) close() {
	l.cancel()
	l.resp.Body.Close()
}

// next gives the next event as "name data" and its id. "" means that the line ended, or that nothing came in time.
func (l *eventLine) next(t *testing.T, wait time.Duration) (event, id string) {
	t.Helper()
	timer := time.AfterFunc(wait, l.cancel)
	defer timer.Stop()
	var name, data string

	for {
		text, err := l.reader.ReadString('\n')

		if err != nil {
			return "", ""
		}

		text = strings.TrimSuffix(text, "\n")

		if strings.HasPrefix(text, ":") {
			l.comments++
		}

		switch field, value, _ := strings.Cut(text, ": "); field {
		case "event":
			name = value
		case "data":
			data = value
		case "id":
			id = value
		case "":
			if name != "" {
				return name + " " + data, id
			}
		}
	}
}

func (m *manageTest) serve(t *testing.T) (address string) {
	t.Helper()
	server := httptest.NewUnstartedServer(httpx.SecureHeaders(m.handler))
	server.Config = httpx.NewServer(httpx.SecureHeaders(m.handler))
	server.Start()
	t.Cleanup(server.Close)
	t.Cleanup(m.stopping)
	return server.URL
}

func TestEventsLine(t *testing.T) {
	m := newManageTest(t)
	address := m.serve(t)
	l := openLine(t, address, "Authorization", m.bob)
	header := l.resp.Header
	storeWant(t, []string{l.resp.Status, header.Get("Content-Type"), header.Get("Cache-Control"), header.Get("X-Accel-Buffering")}, []string{"200 OK", "text/event-stream", "no-store", "no"})
	event, first := l.next(t, 5*time.Second)
	storeWant(t, event, "resync {}")

	// The scan of a folder tells its start and its end, and the new book is a change.
	id := m.add(t, "Novels", "EBOOK", m.in("Novels"))
	storeWant(t, m.ask("POST", scansPath, `{"id":"`+id+`"}`).Code, 202)
	m.service.Wait()
	var seen []string
	last := first

	for !strings.Contains(strings.Join(seen, " "), "scan-finished") {
		event, at := l.next(t, 10*time.Second)

		if event == "" {
			t.Fatalf("the line ended after %q", seen)
		}

		if at == last || at == "" {
			t.Errorf("event %q has the id %q again", event, at)
		}

		last = at
		seen = append(seen, event)
	}

	text := strings.Join(seen, "\n")

	if !strings.Contains(text, `scan-started {"running":{`) || !strings.Contains(text, `"folderId":`) || !strings.HasSuffix(text, `scan-finished {"running":null}`) || strings.Contains(text, "Novels") {
		t.Errorf("events =\n%s", text)
	}

	event, last = l.next(t, 10*time.Second)
	storeWant(t, event, "library-changed {}")
	l.close()

	// After a break, the app says what it saw last and gets only the rest.
	storeWant(t, m.ask("PATCH", "/api/v1/libraries/"+id, `{"name":"Other"}`).Code, 200)
	storeWant(t, m.ask("POST", scansPath, `{"id":"`+id+`"}`).Code, 202)
	m.service.Wait()
	again := openLine(t, address, "Authorization", m.bob, "Last-Event-ID", last)
	event, _ = again.next(t, 5*time.Second)

	if !strings.HasPrefix(event, "scan-started") {
		t.Errorf("after the break = %q, want the scan that was missed", event)
	}

	unknown := openLine(t, address, "Authorization", m.bob, "Last-Event-ID", "other-1")
	event, _ = unknown.next(t, 5*time.Second)
	storeWant(t, event, "resync {}")
}

// TestEventsFromOutside: another program changes the catalog, as "almagest scan" does.
func TestEventsFromOutside(t *testing.T) {
	m := newManageTest(t)
	address := m.serve(t)
	l := openLine(t, address, "Authorization", m.bob)
	l.next(t, 5*time.Second)
	service, err := library.New(t.Context(), m.cfg, m.catalog, m.dataDir, library.Options{})
	storeOK(t, err)
	storeOK(t, service.Scan(t.Context(), library.Request{}, library.Watch{}))
	event, _ := l.next(t, 10*time.Second)
	storeWant(t, event, "library-changed {}")
}

func TestEventsEnd(t *testing.T) {
	m := newManageTest(t)
	address := m.serve(t)
	t.Parallel()
	var lines []*eventLine

	for range 20 {
		lines = append(lines, openLine(t, address, "Authorization", m.bob))
		storeWant(t, lines[len(lines)-1].resp.StatusCode, 200)
	}

	full := openLine(t, address, "Authorization", m.bob)
	storeWant(t, full.resp.StatusCode, 503)
	storeWant(t, full.resp.Header.Get("Retry-After"), "30")
	// When one goes, there is room again.
	lines[0].close()
	until(t, "a free place", func() bool {
		l := openLine(t, address, "Authorization", m.bob)
		defer l.close()
		return l.resp.StatusCode == 200
	})

	// The owner ends the device of the line. Within ten seconds and a bit it is over.
	one := lines[1]
	one.next(t, 5*time.Second)
	catalogExec(t, m.db, "DELETE FROM credentials WHERE user_id = 'u2'")
	begin := time.Now()
	event, _ := one.next(t, 20*time.Second)

	if took := time.Since(begin); event != "" || took > 15*time.Second {
		t.Errorf("after the sign-out came %q, and the line ended after %s", event, took)
	}
}

// TestEventsStop: open lines must not hold back the end of the program.
func TestEventsStop(t *testing.T) {
	m := newManageTest(t)
	address := m.serve(t)
	l := openLine(t, address, "Authorization", m.anna)
	l.next(t, 5*time.Second)
	begin := time.Now()
	m.stopping()
	event, _ := l.next(t, 10*time.Second)

	if took := time.Since(begin); event != "" || took > 2*time.Second {
		t.Errorf("after the stop came %q, and the line ended after %s", event, took)
	}
}

// TestEventsStayOpen: our server gives a request 30 seconds to arrive. That must not cut a line that is open for longer. It is the slowest test, so it runs beside the others.
func TestEventsStayOpen(t *testing.T) {
	m := newManageTest(t)
	address := m.serve(t)
	t.Parallel()
	l := openLine(t, address, "Authorization", m.anna)
	l.next(t, 5*time.Second)
	begin := time.Now()
	sawComment := make(chan string, 1)
	go func() {
		text, _ := l.reader.ReadString('\n')
		sawComment <- text
	}()

	select {
	case text := <-sawComment:
		if took := time.Since(begin); text != ": still here\n" || took < 15*time.Second {
			t.Fatalf("after %s came %q, want a sign of life after 20 seconds", took, text)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no sign of life in 30 seconds")
	}

	time.Sleep(time.Until(begin.Add(33 * time.Second)))
	m.add(t, "Late", "EBOOK", m.in("A"))
	event, _ := l.next(t, 10*time.Second)
	storeWant(t, event, "library-changed {}")
	// The next sign of life would come 20 seconds after the first one.
	storeWant(t, l.comments, 0)
}

func TestEventsAccess(t *testing.T) {
	m := newManageTest(t)
	wantProblem(t, m.send("GET", eventsPath, ""), 401, "sign-in-needed")
	wantProblem(t, m.send("GET", eventsPath+"?lastEventId=1", "", "Authorization", m.anna), 400, "bad-query")
}

// TestFingerprint: every change that an app would show gives another text, and reading gives the same one.
func TestFingerprint(t *testing.T) {
	s := newShelf(t)
	id := s.add(t, store.Book{Title: "Dune"})
	s.add(t, store.Book{Title: "Newer"})
	last := ""

	for _, change := range []string{
		"", "UPDATE libraries SET name = 'x'", "UPDATE sources SET state = 'STALE'", "UPDATE sources SET last_good_scan_at = '2027-01-01T00:00:00.000Z'", "UPDATE sources SET last_file_count = 5",
		"UPDATE files SET read_version = 1", "UPDATE files SET presence = 'MISSING'", "UPDATE books SET hidden_at = added_at", "UPDATE books SET added_at = '2027-01-01T00:00:00.000Z'",
		"UPDATE libraries SET removed_at = '2027-01-01T00:00:00.000Z'", "DELETE FROM books WHERE id = '" + id + "'",
	} {
		if change != "" {
			catalogExec(t, s.db, change)
		}

		got, err := s.c.Fingerprint(t.Context())
		storeOK(t, err)
		again, err := s.c.Fingerprint(t.Context())
		storeOK(t, err)

		if got == last || got != again {
			t.Errorf("after %q the fingerprint is %s, before it was %s, and a second look gives %s", change, got, last, again)
		}

		last = got
	}
}
