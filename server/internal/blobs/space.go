package blobs

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type blob struct {
	path string
	size int64
	used time.Time
}

// makeRoom deletes old copies before a new one of this size begins. The caller holds mu.
//
// Two limits count. MinFree is hard: without that much room on the disk, no copy starts, and then nothing is deleted. MaxSize is a wish: old copies go
// until the rest fits, and when the books in use leave no other way, the new copy starts all the same. So a book larger than MaxSize can be copied too.
func (c *Cache) makeRoom(size int64) error {
	free, err := c.options.Free(c.options.DataDir)

	if err != nil {
		return localError(err)
	}

	blobs, used, _, err := c.diskBlobs()

	if err != nil {
		return err
	}

	// needed is what the disk must have free now: the floor, this copy, and the rest of the copies that run.
	needed := c.options.MinFree + size
	// total is what all copies together will take.
	total := used + size

	for _, e := range c.running {
		needed += e.size - e.written

		if e.path == "" {
			total += e.size
		}
	}

	// Copies larger than MaxSize go first, then the one that was used longest ago.
	sort.Slice(blobs, func(i, j int) bool {
		a, b := blobs[i], blobs[j]
		largeA, largeB := a.size > c.options.MaxSize, b.size > c.options.MaxSize

		if largeA != largeB {
			return largeA
		}

		return a.used.Before(b.used)
	})

	var count int

	// First only count. Deleting begins when it is sure that the floor can be kept.
	for count < len(blobs) && (free < needed || total > c.options.MaxSize) {
		free += blobs[count].size
		total -= blobs[count].size
		count++
	}

	if free < needed {
		return ErrNoSpace
	}

	for _, b := range blobs[:count] {
		if err := os.Remove(b.path); err != nil && !os.IsNotExist(err) {
			return localError(err)
		}
	}

	return nil
}

// busyPaths are the copies that must stay: somebody reads them, or they are being made.
func (c *Cache) busyPaths() map[string]bool {
	busy := make(map[string]bool)

	for e := range c.readers {
		busy[e.path] = true
	}

	for _, e := range c.running {
		busy[e.path] = true
	}

	return busy
}

// diskBlobs gives the copies that may be deleted, and the size of all copies together, also of the busy ones.
func (c *Cache) diskBlobs() ([]blob, int64, int, error) {
	// sha256 is below blobs. A link in place of blobs could lead outside the data folder.
	parent, err := os.Lstat(filepath.Dir(c.complete))

	if err != nil {
		return nil, 0, 0, localError(err)
	}

	if !parent.IsDir() {
		return nil, 0, 0, localError(fs.ErrInvalid)
	}

	busy := c.busyPaths()
	var blobs []blob
	var used int64
	var count int
	err = filepath.WalkDir(c.complete, func(path string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if item.IsDir() || !validHash(item.Name()) || path != c.blobPath(item.Name()) {
			return nil
		}

		info, err := item.Info()

		if err != nil {
			return err
		}

		if info.Mode().IsRegular() {
			used += info.Size()
			count++

			if !busy[path] {
				blobs = append(blobs, blob{path: path, size: info.Size(), used: info.ModTime()})
			}
		}

		return nil
	})

	return blobs, used, count, localError(err)
}

// Usage counts finished copies, including the ones that are open.
func (c *Cache) Usage() (bytes int64, count int, maxBytes int64, free *int64, minFree int64, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	_, bytes, count, err = c.diskBlobs()
	available, freeErr := c.options.Free(c.options.DataDir)

	if freeErr == nil {
		free = &available
	}

	return bytes, count, c.options.MaxSize, free, c.options.MinFree, err
}

// Clear removes finished copies that have no reader and are past publication.
func (c *Cache) Clear(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	copies, _, _, err := c.diskBlobs()

	if err != nil {
		return err
	}

	for _, copy := range copies {
		if err := ctx.Err(); err != nil {
			return err
		}

		if err := os.Remove(copy.path); err != nil && !os.IsNotExist(err) {
			return localError(err)
		}
	}

	return nil
}
