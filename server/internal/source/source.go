package source

import (
	"context"
	"errors"
	"io"
	"time"
)

var (
	// A link to "../secret.epub" gives ErrLinkOutside because it leaves the library.
	ErrLinkOutside = errors.New("link leaves the library")

	// A link "again" that points to itself gives ErrLinkLoop because it keeps repeating.
	ErrLinkLoop = errors.New("link loop")
)

// Entry is one child of one directory. Name is "a.epub", not "D:\library\a.epub".
// Size is the byte count. ModTime is UTC. Dir is false for a file and true for a folder.
type Entry struct {
	Name    string
	Size    int64
	ModTime time.Time
	Dir     bool
	// Err is nil for a usable entry. With an error, Size, ModTime and Dir are zero.
	// Use errors.Is: ErrLinkOutside leaves the library, ErrLinkLoop repeats a
	// folder or exceeds the link limit, and fs.ErrNotExist means a broken link.
	// The target's disk may be switched off. Other errors come from the system.
	// A bad link stays in the list so people can see it.
	// A missing target does not mean the book was deleted.
	Err error
}

// ProbeResult for a missing root is the zero value: Reachable is false and Empty is false.
// An empty folder is Reachable true and Empty true. A folder that holds "a.epub" has Empty false.
type ProbeResult struct {
	Reachable bool
	Empty     bool
}

// ReadAtCloser is what Open returns. *os.File has both methods, so it is a ReadAtCloser.
// ReadAt reads at an offset without starting from the beginning. Close releases the file.
type ReadAtCloser interface {
	io.ReaderAt
	io.Closer
}

// Source is the contract. *FS is the filesystem driver. Profile() is "local" or "slow".
// List reads one directory. Open returns a ReadAtCloser, and the caller closes it.
type Source interface {
	ID() string
	Profile() string
	Probe(ctx context.Context) (ProbeResult, error)
	List(ctx context.Context, dir string) ([]Entry, error)
	Open(ctx context.Context, path string) (ReadAtCloser, error)
}
