package mountio

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"time"

	"github.com/7DedSins/Almagest/server/internal/source"
)

type callKind int

const (
	probeCall callKind = iota // iota counts up from 0, so readCall is 3.
	listCall
	openCall
	readCall
	closeCall
)

// callResult has room for the answer of every kind of call. The fields that a kind does not use stay empty.
type callResult struct {
	probe   source.ProbeResult
	file    *file
	n       int
	err     error
	missing bool // The library folder itself is not there.
}

// call is one question to the storage. It runs in its own goroutine, because a read inside a dead mount cannot be stopped.
// The one who asked can then leave, and the call stays behind until the storage lets it go.
type call struct {
	gate  *Gate
	kind  callKind
	test  bool // The one Probe after a pause that decides whether the door opens again.
	pages chan listPage

	// Door.mu guards the fields below. So the end of the call and the leaving of its caller cannot happen
	// at the same moment, and a late answer is always noticed.
	result    callResult
	finished  bool // The storage answered.
	stalled   bool // The storage gave nothing in time. The call now counts as hanging.
	left      bool // The caller cancelled.
	receiving bool // The receiver of a page is working. The clock stands still.
	receiver  error
	deadline  time.Time
	timer     *time.Timer
}

// run sends one call to the storage and waits for its end. page is only for List and is nil for all others.
func (g *Gate) run(ctx context.Context, kind callKind, page func([]source.Entry) error, work func(context.Context, *call) callResult) callResult {
	// A driver that listens to its ctx stops when run returns, also after a stall.
	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	for {
		c, err := g.enter(ctx, kind)

		if err != nil {
			return callResult{err: err}
		}

		if !c.test {
			go c.drive(ctx, callCtx, work)
			return c.wait(ctx, page)
		}

		// The pause is over. A Probe tests the storage first. When it is good, the loop goes round again for the real call.
		go c.drive(ctx, callCtx, g.probe)

		if result := c.wait(ctx, nil); result.err != nil {
			return result
		}
	}
}

// start takes a place in the storage. The first call after a pause becomes the test. The caller holds mu.
func (g *Gate) start(kind callKind) *call {
	d := g.door
	c := &call{gate: g, kind: kind, pages: make(chan listPage)}

	if kind != closeCall {
		d.active++

		if d.closed {
			c.kind, c.test = probeCall, true
			d.test = c
		}
	}

	c.startClock()

	return c
}

// startClock gives the storage a new, full Limits.Stall. The caller holds mu.
func (c *call) startClock() {
	stall := c.gate.door.limits.Stall
	c.deadline = time.Now().Add(stall)
	c.timer = time.AfterFunc(stall, c.timeOver)
}

// timeOver runs in its own goroutine when the time of a call is over.
func (c *call) timeOver() {
	d := c.gate.door
	d.mu.Lock()
	defer d.mu.Unlock()

	// An answer or a page may have come while this function waited for mu. A page has moved the deadline.
	if c.finished || c.stalled || c.receiving || time.Now().Before(c.deadline) {
		return
	}

	c.stalled = true
	c.result = callResult{err: ErrStalled}

	if c.kind != closeCall {
		d.active--
	}

	d.stuck++
	d.fail(ErrStalled.Error())

	if d.test == c {
		d.test = nil
		d.close()
		c.result.err = c.gate.refused()
	}

	d.signal()
}

// drive asks the storage. It may come back long after its caller has gone. ctx belongs to the caller, and callCtx also ends
// when the caller has gone.
func (c *call) drive(ctx, callCtx context.Context, work func(context.Context, *call) callResult) {
	result := work(callCtx, c)
	d := c.gate.door
	d.mu.Lock()
	c.timer.Stop()
	c.finished = true

	if c.stalled {
		// The answer comes too late for everybody. Only the place becomes free.
		d.stuck--
	} else {
		if c.kind != closeCall {
			d.active--
		}

		c.finish(ctx, result)
	}

	// The caller sees c.result. If the file is not in it, nobody will ever close it.
	unwanted := result.file != nil && (c.left || c.result.file == nil)
	d.signal()
	d.mu.Unlock()

	if unwanted {
		result.file.Close()
	}
}

// finish decides what an answer in time means for the door. The caller holds mu.
func (c *call) finish(ctx context.Context, result callResult) {
	d := c.gate.door
	isTest := d.test == c

	if isTest {
		d.test = nil
	}

	// After a cancel, an error says nothing about the storage.
	if err := ctx.Err(); err != nil {
		c.result = callResult{err: err}
		return
	}

	c.result = result
	outcome := c.judge(result)

	switch outcome {
	case good:
		// A good Probe is a small sign only. The cloud program may answer it from memory while the cloud is down.
		if c.kind != probeCall && c.kind != closeCall {
			d.failures = 0
		}

		if c.kind != closeCall {
			c.gate.missing = ""
		}
	case folderMissing:
		c.gate.missing = "the library folder is not there"

		if result.err != nil {
			c.gate.missing = result.err.Error()
		}
	case failed:
		d.fail(result.err.Error())
	}

	if !isTest {
		return
	}

	if outcome == good {
		// The door opens with 2 of 3 failures already counted, so the next failure closes it again.
		d.closed = false
		d.failures = d.limits.Failures - 1
		return
	}

	// When only this folder is missing, there is no new pause. Another source of the same storage may test at once.
	if outcome == failed {
		d.close()
	}

	c.result = callResult{err: c.gate.refused()}
}

type outcome int

const (
	good          outcome = iota
	neutral               // An honest answer such as "no such file". It says nothing about the health of the storage.
	folderMissing         // The folder of this one source is not there.
	failed
)

// judge sorts an answer. The caller holds mu.
func (c *call) judge(result callResult) outcome {
	err := result.err
	var pathError *source.PathError

	switch {
	case c.receiver != nil:
		return neutral
	case result.missing || errors.Is(err, source.ErrNotMounted):
		return folderMissing
	case err == nil || errors.Is(err, io.EOF):
		return good
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, fs.ErrPermission), errors.Is(err, fs.ErrInvalid), errors.Is(err, fs.ErrClosed),
		errors.Is(err, source.ErrLinkOutside), errors.Is(err, source.ErrLinkLoop), errors.As(err, &pathError):
		return neutral
	}

	return failed
}

// wait stays with the call until it ends, until it hangs or until the caller cancels. It runs in the caller's goroutine.
func (c *call) wait(ctx context.Context, page func([]source.Entry) error) callResult {
	d := c.gate.door

	for {
		d.mu.Lock()

		if c.finished || c.stalled {
			defer d.mu.Unlock()
			return c.result
		}

		if err := ctx.Err(); err != nil {
			defer d.mu.Unlock()
			c.leave()
			return callResult{err: err}
		}

		changed := d.changed
		d.mu.Unlock()

		select {
		case <-changed:
		case <-ctx.Done():
		case offered := <-c.pages:
			c.receive(ctx, offered, page)
		}
	}
}

// leave marks that nobody waits for this call any more. Its clock goes on, so it can still be counted as hanging. The caller holds mu.
func (c *call) leave() {
	d := c.gate.door
	c.left = true

	// A test without its caller decides nothing. The next call may test.
	if d.test == c {
		d.test = nil
	}

	// The driver was just offering a page, and the clock stood still for it.
	if c.receiving {
		c.receiving = false
		c.startClock()
	}

	d.signal()
}
