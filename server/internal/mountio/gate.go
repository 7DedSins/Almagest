// Package mountio is the only way to read a source. Storage can be slow, can hang and can break. A Door in front of it
// limits how many calls are inside, stops waiting for a call that hangs, and closes for a while when the storage is in trouble.
package mountio

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/7DedSins/Almagest/server/internal/source"
)

var (
	// ErrStalled says that the storage gave nothing for a whole Limits.Stall. It may still be alive for other calls.
	ErrStalled = errors.New("the storage gave no answer in time")

	// ErrUnreachable says that the storage was not asked at all, because the door is closed. It never means "empty".
	ErrUnreachable = errors.New("the storage is not reachable")
)

// Limits are the numbers of one Door.
type Limits struct {
	Parallel int           // Calls inside the storage at the same time, for all sources of the door together.
	Stuck    int           // Hanging calls accepted in total. Each one keeps a thread busy and cannot be killed.
	Stall    time.Duration // After this time without an answer a call counts as hanging.
	Failures int           // Failures in a row that close the door.
	Pause    time.Duration // How long the door stays closed before one test.
	Piece    int           // Bytes in one read.
}

// LimitsFor gives the numbers for "slow", a cloud or network folder, and for "local", an ordinary disk.
func LimitsFor(profile string) Limits {
	// 128 << 10 is 131,072 bytes. With 60 seconds for each piece, a file at 3 KB per second still counts as alive.
	limits := Limits{Parallel: 4, Stuck: 4, Stall: 60 * time.Second, Failures: 3, Pause: 30 * time.Second, Piece: 128 << 10}

	if profile == source.ProfileSlow {
		// Two reads at once through one cloud mount slow each other down far more than by half.
		limits.Parallel = 1
	}

	return limits
}

// State has the same words as the column sources.state in the database.
type State string

const (
	OK          State = "OK"
	Degraded    State = "DEGRADED"    // There were failures, and calls still go through.
	Unreachable State = "UNREACHABLE" // Calls are refused, or the folder of this source is not there.
)

// Status is what can be shown to people about one source.
type Status struct {
	State  State
	Detail string // The last problem, for example "the storage gave no answer in time". Empty when State is OK.
	Active int    // Calls inside the storage now. Hanging ones are not in this number.
	Stuck  int    // Hanging calls now.
}

// Door stands in front of one storage, for example one rclone mount. "Books" and "Audiobooks" on that mount are two
// sources behind the same Door, so together they never read more than the mount can take.
type Door struct {
	limits Limits

	// mu guards everything below, Gate.missing, file.closed and the fields of every running call.
	// The storage is never asked while mu is held. A hanging storage would otherwise block everybody.
	mu sync.Mutex
	// changed is closed and replaced at every change. Closing a channel wakes all who wait on it, and they look again.
	changed  chan struct{}
	active   int
	waiting  int
	stuck    int
	failures int       // In a row. A good answer sets it back to 0.
	problem  string    // The text of the last failure.
	closed   bool      // True from the third failure until a test succeeds.
	retry    time.Time // The first moment for that test.
	test     *call     // The test that is running now, or nil.
}

// NewDoor makes one Door for one storage. It starts open.
func NewDoor(limits Limits) (*Door, error) {
	if limits.Parallel <= 0 || limits.Stuck <= 0 || limits.Stall <= 0 || limits.Failures <= 0 || limits.Pause <= 0 || limits.Piece <= 0 {
		return nil, errors.New("every limit of a storage must be more than zero")
	}

	return &Door{limits: limits, changed: make(chan struct{})}, nil
}

// Gate is one source seen through its Door. It is a source.Source itself, so a scan uses it like any other source.
type Gate struct {
	door *Door
	src  source.Source
	// missing is "" while the folder of this source is there. The other sources of the Door may still be fine without it.
	missing string
}

// (*Gate)(nil) is not called. The build fails here if *Gate is missing a Source method.
var _ source.Source = (*Gate)(nil)

// Source puts a source behind this door.
func (d *Door) Source(src source.Source) *Gate {
	return &Gate{door: d, src: src}
}

// Ask does any other work on the storage of g, for example following a link, with the same limits as reading a file. When the storage hangs, Ask gives up after the
// usual time, and the work stays behind.
func Ask[T any](ctx context.Context, g *Gate, work func(context.Context) (T, error)) (T, error) {
	var value T
	result := g.run(ctx, readCall, nil, func(callCtx context.Context, _ *call) callResult {
		var err error
		value, err = work(callCtx)

		return callResult{err: err}
	})

	if result.err != nil {
		// The work that stayed behind may still write to value, so nobody may look at it.
		var zero T
		return zero, result.err
	}

	return value, nil
}

func (g *Gate) ID() string {
	return g.src.ID()
}

func (g *Gate) Profile() string {
	return g.src.Profile()
}

// Status asks only our own notes and not the storage, so it answers at once even when the storage hangs.
func (g *Gate) Status() Status {
	d := g.door
	d.mu.Lock()
	defer d.mu.Unlock()

	status := Status{State: OK, Active: d.active, Stuck: d.stuck}

	switch {
	case d.closed || d.stuck >= d.limits.Stuck || g.missing != "":
		status.State = Unreachable
	case d.failures > 0 || d.stuck > 0:
		status.State = Degraded
	}

	if status.State != OK {
		status.Detail = g.lastProblem()
	}

	return status
}

func (g *Gate) Probe(ctx context.Context) (source.ProbeResult, error) {
	result := g.run(ctx, probeCall, nil, g.probe)
	return result.probe, result.err
}

func (g *Gate) probe(ctx context.Context, _ *call) callResult {
	probe, err := g.src.Probe(ctx)
	return callResult{probe: probe, err: err, missing: err == nil && !probe.Reachable}
}

// enter waits until this call may go in. It returns ErrUnreachable at once when the door is closed.
func (g *Gate) enter(ctx context.Context, kind callKind) (*call, error) {
	d := g.door
	priority, _ := ctx.Value(waitingKey{}).(bool)
	queued := false

	d.mu.Lock()
	defer func() {
		if queued {
			d.waiting--
			d.signal()
		}

		d.mu.Unlock()
	}()

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if kind == closeCall {
			// Closing a file is never refused and needs no place. Otherwise files would stay open.
			return g.start(kind), nil
		}

		// While a test is running, only the test itself is inside.
		testLater := d.test != nil || time.Now().Before(d.retry)

		if d.stuck >= d.limits.Stuck || d.closed && testLater {
			return nil, g.refused()
		}

		// With Parallel 4, Stuck 4 and 3 hanging calls, only 1 more may go in. So never more than 4 threads can hang.
		if d.active < min(d.limits.Parallel, d.limits.Stuck-d.stuck) && (priority || d.waiting == 0) {
			return g.start(kind), nil
		}

		if priority && !queued {
			d.waiting++
			queued = true
		}

		// Take the channel before unlocking. A change that happens right after Unlock closes exactly this one.
		changed := d.changed
		d.mu.Unlock()

		select {
		case <-changed:
		case <-ctx.Done():
		}

		d.mu.Lock()
	}
}

// signal wakes everybody who waits for a place or for the end of a call. The caller holds mu.
func (d *Door) signal() {
	close(d.changed)
	d.changed = make(chan struct{})
}

// lastProblem prefers "the folder is not there", because it is about exactly this source. The caller holds mu.
func (g *Gate) lastProblem() string {
	if g.missing != "" {
		return g.missing
	}

	return g.door.problem
}

// refused makes the error for a call that never reached the storage. The caller holds mu.
func (g *Gate) refused() error {
	// %w keeps ErrUnreachable for errors.Is. %v puts the old problem in as text only, so that a refused
	// call never looks like "file does not exist".
	return fmt.Errorf("%w: %v", ErrUnreachable, g.lastProblem())
}

// fail counts one failure of the storage. The caller holds mu.
func (d *Door) fail(problem string) {
	d.problem = problem
	d.failures++

	if !d.closed && d.failures >= d.limits.Failures {
		d.close()
	}
}

// close refuses calls for one Pause. Closed at 12:00:00, the first test is possible at 12:00:30. The caller holds mu.
func (d *Door) close() {
	d.closed = true
	d.retry = time.Now().Add(d.limits.Pause)
}
