package source

import (
	"context"
	"io"
	"time"
)

// Entry is one child of one directory. Name is "a.epub", not "D:\library\a.epub".
// Size is the byte count. ModTime is UTC. Dir is false for a file and true for a folder.
type Entry struct {
	Name    string
	Size    int64
	ModTime time.Time
	Dir     bool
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
