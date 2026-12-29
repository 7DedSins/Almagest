package mountio

import (
	"context"
	"fmt"
	"io"
	"io/fs"

	"github.com/7DedSins/Almagest/server/internal/source"
)

// file is an open file of the driver. Every piece that is read from it is a call of its own.
type file struct {
	gate   *Gate
	driver source.File
	ctx    context.Context
	cancel context.CancelFunc
	size   int64
	tag    string
	closed bool // Guarded by Door.mu.
}

func (g *Gate) Open(ctx context.Context, name string) (source.File, error) {
	// fileCtx lives as long as the file, not only as long as this call. Close ends it.
	fileCtx, cancel := context.WithCancel(ctx)
	result := g.run(ctx, openCall, nil, func(context.Context, *call) callResult {
		driver, err := g.src.Open(fileCtx, name)

		if err != nil {
			return callResult{err: err}
		}

		return callResult{file: &file{gate: g, driver: driver, ctx: fileCtx, cancel: cancel, size: driver.Size(), tag: driver.Tag()}}
	})

	if result.err != nil {
		cancel()
		// A plain nil. Returning result.file here would give an interface that holds a nil pointer and is not equal to nil.
		return nil, result.err
	}

	return result.file, nil
}

func (f *file) Size() int64 {
	return f.size
}

func (f *file) Tag() string {
	return f.tag
}

// ReadAt reads piece by piece: 300,000 bytes are pieces of 131,072, 131,072 and 37,856. Each piece has its own full
// Limits.Stall, so a slow file is not a broken one, and between two pieces another call can go in.
func (f *file) ReadAt(p []byte, off int64) (int, error) {
	d := f.gate.door
	d.mu.Lock()
	closed := f.closed
	d.mu.Unlock()

	if closed {
		return 0, fs.ErrClosed
	}

	if off < 0 {
		return 0, fmt.Errorf("cannot read at the negative place %d", off)
	}

	if err := f.ctx.Err(); err != nil {
		return 0, err
	}

	// total is the number of bytes that are really in p.
	total := 0

	for total < len(p) {
		// The driver writes into its own buffer and never into p. A piece that comes back after a minute would
		// otherwise write into memory that the caller uses for something else by then.
		piece := make([]byte, min(d.limits.Piece, len(p)-total))
		start := off + int64(total)
		result := f.gate.run(f.ctx, readCall, nil, func(context.Context, *call) callResult {
			n, err := f.driver.ReadAt(piece, start)
			return callResult{n: n, err: err}
		})

		// After a stall or a cancel n is 0, and piece still belongs to the driver.
		total += copy(p[total:], piece[:result.n])

		if result.err != nil {
			return total, result.err
		}

		if result.n < len(piece) {
			// A driver that gives too few bytes without an error breaks the rules of io.ReaderAt.
			return total, io.ErrUnexpectedEOF
		}
	}

	return total, nil
}

func (f *file) Close() error {
	d := f.gate.door
	d.mu.Lock()
	closed := f.closed
	f.closed = true
	d.mu.Unlock()

	if closed {
		return fs.ErrClosed
	}

	f.cancel()

	// context.Background() is never cancelled. The file must be closed also when its own ctx has ended.
	result := f.gate.run(context.Background(), closeCall, nil, func(context.Context, *call) callResult {
		return callResult{err: f.driver.Close()}
	})

	return result.err
}
