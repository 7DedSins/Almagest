package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"time"
)

var (
	// A link to "../secret.epub" gives ErrLinkOutside because it leaves the library.
	ErrLinkOutside = errors.New("link leaves the library")

	// A link "again" that points to itself gives ErrLinkLoop because it keeps repeating.
	ErrLinkLoop = errors.New("link loop")
)

// PathError reports an unusable request path, such as Open on the folder "sub".
type PathError struct{ Path, Problem string }

func (e *PathError) Error() string {
	// Path "sub" and Problem "is a directory" give path "sub" is a directory.
	return fmt.Sprintf("path %q %s", e.Path, e.Problem)
}

// Entry is one child of one directory. Name is "a.epub", not "D:\library\a.epub".
// Size is the byte count. ModTime is UTC. Dir is false for a file and true for a folder.
type Entry struct {
	Name    string
	Size    int64
	ModTime time.Time
	Dir     bool
	// Tag is the version mark of a file, for example "5-1798479915000000000" in a folder or an ETag on a web server.
	// Only compare it with ==. The same tag means: this storage says the file did not change.
	// Folders and entries with Err have "".
	Tag string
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

// File is what Open returns. Close releases the file.
// ReadAt reads at an offset without starting from the beginning and follows io.ReaderAt.
// When the ctx given to Open is cancelled, every later ReadAt returns ctx.Err(). ReadAt itself has no ctx,
// because the ready-made readers for zip and other formats know only io.ReaderAt.
type File interface {
	io.ReaderAt
	io.Closer
	// Size is the byte count of the file that was opened.
	Size() int64
	// Tag is the Entry.Tag of the file that was really opened. When it differs
	// from the one in the listing, the file was replaced in between.
	Tag() string
}

// Source is the contract. *FS is the filesystem driver. Its Profile() is "local" or "slow".
type Source interface {
	ID() string
	Profile() string
	Probe(ctx context.Context) (ProbeResult, error)
	// List reads one directory and hands it over in pages: 250 books can arrive as page(100 entries),
	// page(100 entries) and page(50 entries). It calls page itself and is finished when it returns.
	//
	// The listing is complete only when List returns nil. After an error, throw away the pages that
	// already came. Otherwise the books on the missing pages would look deleted.
	//
	// The rules for a driver:
	//   - A folder "sub" is one entry. Its child "sub/c.txt" is not in the listing.
	//   - An empty directory returns nil and never calls page. A page is never empty.
	//   - A missing directory is an error for which errors.Is(err, fs.ErrNotExist) is true.
	//   - When page returns an error, List stops and returns that error.
	//   - When ctx is cancelled, List returns ctx.Err(), also when that happens during the last page.
	//   - No order is promised. The receiver may keep and change each page.
	List(ctx context.Context, dir string, page func([]Entry) error) error
	// Open returns a File, and the caller closes it. ctx belongs to the whole File, not only to this call.
	Open(ctx context.Context, path string) (File, error)
}

// ListAll collects the pages for one directory and sorts by Name. "a.epub" comes before "b.txt".
// An empty directory gives a non-nil empty slice. An error gives nil and the error.
func ListAll(ctx context.Context, src Source, dir string) ([]Entry, error) {
	// entries starts as a non-nil slice with zero entries.
	entries := []Entry{}
	err := src.List(ctx, dir, func(page []Entry) error {
		entries = append(entries, page...)
		return nil
	})

	if err != nil {
		return nil, err
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name < entries[j].Name
	})

	return entries, nil
}
