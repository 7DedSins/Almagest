// Package events remembers what happened in the last moments, so that every open app can hear about it.
package events

import (
	"crypto/rand"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
)

// keep is how many events are remembered. An app that was away for longer asks again for everything.
const keep = 256

// Event is one thing that happened, for example "scan-finished".
type Event struct {
	ID   string // "K7QMX...-12". An app sends the last one it has seen, and gets the rest.
	Name string
	Data []byte // One line of JSON.
}

// Hub is the one list of events. Nobody has a list of their own, so a slow app cannot fill the memory or hold back the others.
type Hub struct {
	mu     sync.Mutex
	start  string  // Random for each start of the program. An id from before a restart then fits to nothing.
	last   int     // The number of the newest event. The first one gets 1.
	recent []Event // The newest ones, at most keep. The last one in the list has the number last.
	news   chan struct{}
}

// NewHub makes a hub without events.
func NewHub() *Hub {
	return &Hub{start: rand.Text(), news: make(chan struct{})}
}

// Publish adds an event and wakes everybody who waits. It never waits itself. A nil Hub does nothing, so the scan command needs none.
func (h *Hub) Publish(name string, data any) {
	if h == nil {
		return
	}

	// Our own data can always be written as JSON.
	body, _ := json.Marshal(data)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.last++
	h.recent = append(h.recent, Event{ID: h.id(h.last), Name: name, Data: body})

	if len(h.recent) > keep {
		h.recent = h.recent[1:]
	}

	// Closing a channel wakes everybody who reads from it, and sending would wake only one.
	close(h.news)
	h.news = make(chan struct{})
}

// Since gives all events after the one with this id. missed is true when that is not possible: no id, one from before a restart, or one that is too old.
func (h *Hub) Since(id string) (events []Event, missed bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, text, _ := strings.Cut(id, "-")
	number, err := strconv.Atoi(text)

	// Writing the id again and comparing also finds "x-01" and an id of another start.
	if err != nil || id != h.id(number) || number < h.last-len(h.recent) || number > h.last {
		return nil, true
	}

	// With the events 5 to 8 in the list and number 6, the last two of the four are new.
	return h.recent[len(h.recent)-(h.last-number):], false
}

// Last gives the id of the newest event. Before the first one it ends with 0.
func (h *Hub) Last() string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.id(h.last)
}

// News gives a channel that is closed by the next event. Ask for it before Since. The other way round, an event between the two would be noticed only with the one after it.
func (h *Hub) News() <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.news
}

func (h *Hub) id(number int) string {
	return h.start + "-" + strconv.Itoa(number)
}
