package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/7DedSins/Almagest/server/internal/events"
)

const (
	// maxLines is how many apps and browser windows can listen at the same time.
	maxLines = 20
	// Every two seconds a line looks whether the catalog is different now.
	catalogEvery = 2 * time.Second
	// A line ends at most this long after its sign-in was ended.
	signInEvery = 10 * time.Second
	// Some proxies close a line on which nothing is sent for a minute.
	aliveEvery = 20 * time.Second
	// A client that takes nothing for so long is gone. It is shorter than the 5 seconds that running requests get when the program stops.
	writeTime = 4 * time.Second
)

// eventLine is GET /api/v1/events. The answer stays open, and each event is sent when it happens. This form is called server-sent events, and browsers have it built in.
func (s *Server) eventLine(w http.ResponseWriter, r *http.Request) {
	if _, ok := readQuery(w, r); !ok {
		return
	}

	defer s.lines.Add(-1)

	// Counting first and looking then is right also when two lines come at the same moment.
	if s.lines.Add(1) > maxLines {
		w.Header().Set("Retry-After", "30")
		writeProblem(w, tooManyLines)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	// nginx collects answers before it passes them on. This header stops that.
	w.Header().Set("X-Accel-Buffering", "no")

	// HEAD is GET without a body, so there is nothing to wait for.
	if r.Method == http.MethodHead {
		return
	}

	line := http.NewResponseController(w)
	// Our server gives every request 30 seconds to arrive. This one has arrived. Without this, the line would be cut after 30 seconds.
	line.SetReadDeadline(time.Time{})
	send := func(text string) bool {
		line.SetWriteDeadline(time.Now().Add(writeTime))
		_, err := fmt.Fprint(w, text)

		// Without Flush, Go waits until it has 4 KB.
		return err == nil && line.Flush() == nil
	}
	// A change from before this moment must not come after the "resync" below, so look at the catalog first.
	s.compareCatalog(r)

	// The browser tries again 3 seconds after a line was cut.
	if send("retry: 3000\n\n") {
		s.sendEvents(r, send)
	}
}

// sendEvents sends events until the client goes, its sign-in ends, or the program stops.
func (s *Server) sendEvents(r *http.Request, send func(text string) bool) {
	last := r.Header.Get("Last-Event-ID")
	sent, checked := time.Now(), time.Now()
	ticker := time.NewTicker(catalogEvery)
	defer ticker.Stop()

	for {
		news := s.options.Events.News()
		list, missed := s.options.Events.Since(last)

		if missed {
			// The app shows something, and nobody knows how old it is.
			list = []events.Event{{ID: s.options.Events.Last(), Name: "resync", Data: []byte("{}")}}
		}

		for _, event := range list {
			if !send(fmt.Sprintf("id: %s\nevent: %s\ndata: %s\n\n", event.ID, event.Name, event.Data)) {
				return
			}

			last, sent = event.ID, time.Now()
		}

		select {
		case <-r.Context().Done():
			return
		case <-s.options.Stopping:
			return
		case <-news:
			continue
		case <-ticker.C:
		}

		s.compareCatalog(r)

		if time.Since(checked) >= signInEvery {
			if _, _, err := s.checkSignIn(r); err != nil {
				return
			}

			checked = time.Now()
		}

		if time.Since(sent) >= aliveEvery {
			// A line that begins with a colon is a comment. Apps do not see it.
			if !send(": still here\n") {
				return
			}

			sent = time.Now()
		}
	}
}

// compareCatalog tells everybody when the catalog is different from the last time. This way the command "almagest scan" is noticed too, although it is another program. All
// lines share the question, so 20 lines do not ask 20 times. Without a line, nobody asks.
func (s *Server) compareCatalog(r *http.Request) {
	s.catalogMu.Lock()
	defer s.catalogMu.Unlock()

	// The lines tick at different moments. A little less than two seconds keeps one line from missing its own turn.
	if time.Since(s.comparedAt) < catalogEvery-100*time.Millisecond {
		return
	}

	fingerprint, err := s.options.Catalog.Fingerprint(r.Context())

	// A busy database is asked again in two seconds.
	if err != nil {
		return
	}

	if s.fingerprint != "" && s.fingerprint != fingerprint {
		s.options.Events.Publish("library-changed", struct{}{})
	}

	s.fingerprint, s.comparedAt = fingerprint, time.Now()
}
