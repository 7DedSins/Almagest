package mountio

import (
	"context"
	"errors"
	"io/fs"
	"path"

	"github.com/7DedSins/Almagest/server/internal/source"
)

// listPage carries one page from the driver's goroutine to the caller's, and the answer of the receiver back.
type listPage struct {
	entries []source.Entry
	answer  chan error
}

// List hands over the pages of the driver. page always runs in the goroutine that called List, and never after List returned.
func (g *Gate) List(ctx context.Context, dir string, page func([]source.Entry) error) error {
	result := g.run(ctx, listCall, page, func(callCtx context.Context, c *call) callResult {
		err := g.src.List(callCtx, dir, func(entries []source.Entry) error {
			return c.offer(callCtx, entries)
		})

		// "", "." and "shelf/.." are all the library folder itself. A subfolder that is gone is an ordinary answer.
		return callResult{err: err, missing: path.Clean(dir) == "." && errors.Is(err, fs.ErrNotExist)}
	})

	return result.err
}

// offer runs in the driver's goroutine. It waits until the receiver has worked on the page.
func (c *call) offer(callCtx context.Context, entries []source.Entry) error {
	d := c.gate.door
	d.mu.Lock()

	if c.stalled || c.left {
		// Nobody waits for this page. It must not reach the receiver.
		d.mu.Unlock()
		return ErrStalled
	}

	// The receiver may need minutes to save 100 entries. That is not the fault of the storage.
	c.receiving = true
	c.timer.Stop()
	d.mu.Unlock()

	// With room for one answer, the receiver never waits for a driver that has given up.
	offered := listPage{entries: entries, answer: make(chan error, 1)}

	select {
	case c.pages <- offered:
	case <-callCtx.Done():
		return callCtx.Err()
	}

	select {
	case err := <-offered.answer:
		return err
	case <-callCtx.Done():
		return callCtx.Err()
	}
}

// receive runs in the caller's goroutine and gives one page to the receiver.
func (c *call) receive(ctx context.Context, offered listPage, page func([]source.Entry) error) {
	// Both a page and a cancel can be ready, and select picks one of them by chance.
	err := ctx.Err()

	if err == nil {
		err = page(offered.entries)
	}

	d := c.gate.door
	d.mu.Lock()
	c.receiver = err
	c.receiving = false

	if !c.finished {
		// The storage gets a new, full minute for its next page.
		c.startClock()
	}

	d.mu.Unlock()
	offered.answer <- err
}
