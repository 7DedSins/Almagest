package blobs

import (
	"context"
	"errors"
	"io/fs"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// ErrNoCopy means there is no checked copy on the server.
var ErrNoCopy = errors.New("there is no checked copy of the book")

// OpenBook opens a checked copy from disk. The caller closes the book.
func (c *Cache) OpenBook(ctx context.Context, file store.File, limits bookfile.Limits) (*bookfile.File, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, "", err
	}

	if c.running[file.ID] != nil {
		return nil, "", ErrNoCopy
	}

	sha := c.ready(file)

	if sha == "" {
		return nil, "", ErrNoCopy
	}

	book, err := bookfile.Open(ctx, bookSource{cache: c, sha: sha, size: file.Size}, sha, sha, limits)

	if err != nil {
		return nil, "", err
	}

	return book, sha, nil
}

// bookSource exposes one finished copy under its hash. OpenBook holds the cache lock while opening it.
type bookSource struct {
	cache *Cache
	sha   string
	size  int64
}

func (s bookSource) ID() string      { return s.sha }
func (s bookSource) Profile() string { return source.ProfileLocal }

func (s bookSource) Probe(context.Context) (source.ProbeResult, error) {
	return source.ProbeResult{}, fs.ErrInvalid
}

func (s bookSource) List(context.Context, string, func([]source.Entry) error) error {
	return fs.ErrInvalid
}

func (s bookSource) Open(ctx context.Context, name string) (source.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if name != s.sha {
		return nil, fs.ErrNotExist
	}

	e, err := s.cache.openBlob(s.size, s.sha)

	if err != nil {
		return nil, err
	}

	// This entry is busy until Reader.Close removes it. makeRoom skips its path on every system.
	e.refs++
	s.cache.readers[e] = struct{}{}
	return &bookSourceFile{Reader: &Reader{ctx: ctx, cache: s.cache, entry: e}}, nil
}

type bookSourceFile struct {
	*Reader
}

func (f *bookSourceFile) Size() int64 { return f.entry.size }
func (f *bookSourceFile) Tag() string { return f.entry.sha }

func (f *bookSourceFile) ReadAt(p []byte, off int64) (int, error) {
	if err := f.ctx.Err(); err != nil {
		return 0, err
	}

	// bookfile.File holds its lock during ReadAt and Close. The finished entry keeps this handle until Close.
	return f.entry.handle.ReadAt(p, off)
}
