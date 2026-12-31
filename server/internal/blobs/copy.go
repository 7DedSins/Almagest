package blobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

const (
	pieceSize  = 128 << 10
	spaceCheck = 16 << 20
)

// run does one copy, in its own goroutine. It belongs to the program and not to the request that asked for it.
func (c *Cache) run(file store.File, src source.Source, e *entry) {
	defer c.background.Done()
	ctx := mountio.Waiting(c.ctx)

	if e.turn != nil {
		select {
		case e.turn <- struct{}{}:
			defer func() { <-e.turn }()
		case <-ctx.Done():
			c.finish(file, e, "", "", ctx.Err())
			return
		}
	}

	if err := ctx.Err(); err != nil {
		c.finish(file, e, "", "", err)
		return
	}

	tmp, err := os.CreateTemp(c.tmp, "")

	if err != nil {
		c.finish(file, e, "", "", localError(err))
		return
	}

	c.mu.Lock()
	e.handle = tmp
	c.mu.Unlock()

	sha, err := c.copy(ctx, file, src, e, tmp)
	c.finish(file, e, tmp.Name(), sha, err)
}

// finish records how the copy ended and wakes everybody who waits for it. tmp is "" when no file was made.
func (c *Cache) finish(file store.File, e *entry, tmp, sha string, err error) {
	c.mu.Lock()

	if err == nil {
		err = touch(e.path)
	}

	if err != nil || e.refs == 0 {
		e.disk.Lock()
		err = errors.Join(err, localError(e.closeHandle()))
		e.disk.Unlock()
	}

	if err != nil {
		sha = ""

		if tmp != "" {
			if removeErr := os.Remove(tmp); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				err = errors.Join(err, localError(removeErr))
			}
		}
	}

	e.sha, e.err = sha, err
	key := version{file.ID, file.Tag}
	last := c.results[key]

	if sha != "" {
		last.sha = sha
	}

	last.err = err
	c.results[key] = last
	delete(c.running, file.ID)
	e.signal()
	c.mu.Unlock()

	if err != nil {
		c.options.Logger.WarnContext(c.ctx, "book copy failed", "file_id", file.ID, "error", err)
	}
}

// copy brings the whole file into tmp, checks it and gives it its final name. It returns the SHA-256.
func (c *Cache) copy(ctx context.Context, file store.File, src source.Source, e *entry, tmp *os.File) (string, error) {
	input, err := checkedOpen(ctx, src, file)

	if err != nil {
		return "", err
	}

	sha, err := c.transfer(ctx, src, input, e, tmp)
	closeErr := input.Close()

	if err != nil {
		return "", err
	}

	if closeErr != nil {
		return "", sourceError(ctx, src, closeErr)
	}

	// The file is opened once more. When it was replaced while the pieces arrived, its size or tag is another one now.
	check, err := checkedOpen(ctx, src, file)

	if err != nil {
		return "", err
	}

	if err := check.Close(); err != nil {
		return "", sourceError(ctx, src, err)
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	if err := tmp.Sync(); err != nil {
		return "", localError(err)
	}

	if err := c.publish(e, tmp.Name(), sha); err != nil {
		return "", err
	}

	_, err = c.options.Hashes.SaveHash(ctx, file.ID, file.Tag, sha, "")

	if errors.Is(err, store.ErrChanged) {
		return "", ErrChanged
	}

	return sha, localError(err)
}

// checkedOpen opens the source file, and only when it is still the one that the last scan saw.
func checkedOpen(ctx context.Context, src source.Source, file store.File) (source.File, error) {
	input, err := src.Open(ctx, file.Path)

	if err != nil {
		return nil, sourceError(ctx, src, err)
	}

	if input.Size() != file.Size || input.Tag() != file.Tag {
		input.Close()
		return nil, ErrChanged
	}

	return input, nil
}

// transfer copies all bytes of input into tmp and gives their SHA-256.
func (c *Cache) transfer(ctx context.Context, src source.Source, input source.File, e *entry, tmp *os.File) (string, error) {
	hash := sha256.New()
	buf := make([]byte, pieceSize)

	// With size 300,000 the pieces are 131,072, 131,072 and 37,856 bytes.
	for offset := int64(0); offset < e.size; {
		if err := ctx.Err(); err != nil {
			return "", err
		}

		piece := buf[:min(pieceSize, e.size-offset)]
		n, err := input.ReadAt(piece, offset)

		if n < len(piece) && (err == nil || errors.Is(err, io.EOF)) {
			err = io.ErrUnexpectedEOF
		}

		// The last piece may come with io.EOF although it is whole.
		if err != nil && !(n == len(piece) && errors.Is(err, io.EOF)) {
			return "", sourceError(ctx, src, err)
		}

		if err := c.write(e, tmp, piece); err != nil {
			return "", err
		}

		hash.Write(piece)
		offset += int64(n)
	}

	return hex.EncodeToString(hash.Sum(nil)), nil
}

// write adds one piece to the copy. Every 16 MiB it looks whether the disk still has its free room.
func (c *Cache) write(e *entry, tmp *os.File, piece []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	n, err := tmp.Write(piece)
	// From 16,646,144 to 16,777,216 bytes, the division by 16 MiB goes from 0 to 1.
	before := e.written
	e.written += int64(n)
	e.signal()

	if err != nil {
		return localError(err)
	}

	if before/spaceCheck != e.written/spaceCheck {
		free, err := c.options.Free(c.options.DataDir)

		if err != nil {
			return localError(err)
		}

		if free < c.options.MinFree {
			return ErrNoSpace
		}
	}

	return nil
}

// publish gives the finished copy its name. Windows cannot rename an open file, so it is closed for a moment while no Reader reads.
func (c *Cache) publish(e *entry, tmp, sha string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	e.disk.Lock()
	defer e.disk.Unlock()

	if err := e.closeHandle(); err != nil {
		return localError(err)
	}

	path := c.blobPath(sha)

	// A copy with this name and size is the same content, for example from a second folder. Then the new one is not needed.
	if !hasSize(path, e.size) {
		if c.busyPaths()[path] {
			return errors.New("the blob has the wrong size and is in use")
		}

		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return localError(err)
		}

		if err := os.Rename(tmp, path); err != nil {
			return localError(err)
		}
	} else if err := os.Remove(tmp); err != nil {
		return localError(err)
	}

	e.path = path
	handle, err := os.Open(path)
	e.handle = handle

	return localError(err)
}

func (e *entry) closeHandle() error {
	if e.handle == nil {
		return nil
	}

	err := e.handle.Close()
	e.handle = nil

	return err
}

func (e *entry) signal() {
	close(e.changed)
	e.changed = make(chan struct{})
}

func touch(path string) error {
	now := time.Now()
	return localError(os.Chtimes(path, now, now))
}
