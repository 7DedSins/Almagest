package blobs

import (
	"context"
	"io"
	"io/fs"
	"math"
	"os"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// Reader reads a book from disk and waits when the copy has yet to reach its position.
type Reader struct {
	ctx    context.Context
	cache  *Cache
	entry  *entry
	offset int64
	closed bool
}

// Open waits for the first readable byte or a complete copy. Cancelling ctx only ends this reader's wait.
func (c *Cache) Open(ctx context.Context, file store.File) (*Reader, error) {
	c.mu.Lock()

	if err := ctx.Err(); err != nil {
		c.mu.Unlock()
		return nil, err
	}

	e := c.running[file.ID]
	var err error

	if e == nil || e.tag != file.Tag || e.size != file.Size {
		if sha := c.ready(file); sha != "" {
			e, err = c.openBlob(file.Size, sha)
		} else if e == nil {
			e, err = c.start(file)
		} else {
			err = ErrChanged
		}
	}

	if err != nil {
		c.mu.Unlock()
		return nil, err
	}

	r := &Reader{ctx: ctx, cache: c, entry: e}
	e.refs++
	c.readers[e] = struct{}{}
	err = r.waitForByte()
	c.mu.Unlock()

	if err != nil && err != io.EOF {
		r.Close()
		return nil, err
	}

	return r, nil
}

// openBlob opens a finished copy. Opening it is a use, so it is deleted later than others. The caller holds mu.
func (c *Cache) openBlob(size int64, sha string) (*entry, error) {
	path := c.blobPath(sha)

	handle, err := os.Open(path)

	if err != nil {
		return nil, localError(err)
	}

	if err := touch(path); err != nil {
		handle.Close()
		return nil, err
	}

	return &entry{size: size, written: size, path: path, sha: sha, handle: handle, changed: make(chan struct{})}, nil
}

// readable is how many bytes a Reader may have now.
func (e *entry) readable() int64 {
	if e.sha != "" {
		return e.size
	}

	// With size 1000 and written 1000 before the checks pass, a reader gets 999 bytes. The last byte comes only after the checks. So a broken
	// copy always arrives too short, and nobody takes it for the whole book.
	return min(e.written, e.size-1)
}

// waitForByte returns with mu held, even after waiting for a new piece.
func (r *Reader) waitForByte() error {
	c, e := r.cache, r.entry

	for {
		if r.closed {
			return fs.ErrClosed
		}

		if err := r.ctx.Err(); err != nil {
			return err
		}

		if e.err != nil {
			return e.err
		}

		if r.offset < e.readable() {
			return nil
		}

		if e.sha != "" {
			return io.EOF
		}

		// Take the channel while mu is held. A change that comes right after Unlock closes exactly this one.
		changed := e.changed
		c.mu.Unlock()

		select {
		case <-changed:
		case <-r.ctx.Done():
		}

		c.mu.Lock()
	}
}

// Read reads bytes at the current position. It waits for the copy to reach that position.
func (r *Reader) Read(p []byte) (int, error) {
	c, e := r.cache, r.entry
	c.mu.Lock()

	if len(p) == 0 {
		c.mu.Unlock()
		return 0, nil
	}

	if err := r.waitForByte(); err != nil {
		c.mu.Unlock()
		return 0, err
	}

	// With 500 readable bytes and offset 400, at most 100 bytes are read now.
	p = p[:min(int64(len(p)), e.readable()-r.offset)]
	offset := r.offset
	// The disk is read without mu, so one slow read does not stop the others. disk keeps the handle open until it is done.
	e.disk.RLock()
	c.mu.Unlock()

	n, err := e.handle.ReadAt(p, offset)
	e.disk.RUnlock()

	c.mu.Lock()
	r.offset += int64(n)
	c.mu.Unlock()

	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}

	return n, localError(err)
}

// Seek moves the read position. SeekEnd uses the expected size even before the copy finishes.
func (r *Reader) Seek(offset int64, whence int) (int64, error) {
	r.cache.mu.Lock()
	defer r.cache.mu.Unlock()

	if r.closed {
		return 0, fs.ErrClosed
	}

	var base int64

	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		base = r.offset
	case io.SeekEnd:
		base = r.entry.size
	default:
		return 0, fs.ErrInvalid
	}

	if offset > math.MaxInt64-base || offset < -base {
		return 0, fs.ErrInvalid
	}

	r.offset = base + offset

	return r.offset, nil
}

// Close releases the reader so the cache can delete the blob when it needs room.
func (r *Reader) Close() error {
	c, e := r.cache, r.entry
	c.mu.Lock()
	defer c.mu.Unlock()

	if r.closed {
		return fs.ErrClosed
	}

	r.closed = true
	e.refs--
	e.signal()

	if e.refs != 0 {
		return nil
	}

	delete(c.readers, e)

	// The copy still runs and writes to the handle. finish closes it.
	if e.sha == "" && e.err == nil {
		return nil
	}

	e.disk.Lock()
	defer e.disk.Unlock()

	return localError(e.closeHandle())
}

// SHA256 returns the hash once the copy has passed all checks.
func (r *Reader) SHA256() string {
	r.cache.mu.Lock()
	defer r.cache.mu.Unlock()

	return r.entry.sha
}
