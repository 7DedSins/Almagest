// Package blobs keeps one checked copy of each opened book in the data folder.
package blobs

import (
	"context"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// State describes the copy of a book.
type State string

const (
	None    State = "NONE"    // No copy.
	Copying State = "COPYING" // Waiting or copying.
	Ready   State = "READY"   // A checked copy is there.
	Failed  State = "FAILED"  // The last try failed, or the storage is off now.
)

var (
	// ErrStorageOff means the folder cannot be read now.
	ErrStorageOff = errors.New("the book storage cannot be read now")
	// ErrNoSpace means there is too little room for the copy.
	ErrNoSpace = errors.New("there is not enough space for the book copy")
	// ErrChanged means the book differs from the last scan.
	ErrChanged = errors.New("the book changed since the last scan")
	// ErrMissing means the book is no longer there.
	ErrMissing = errors.New("the book is missing")
)

// Status describes the copy, including the last error if it failed.
type Status struct {
	State  State
	Copied int64
	Err    error
}

// Hashes saves the SHA-256 of a copied file.
type Hashes interface {
	SaveHash(ctx context.Context, fileID, tag, sha256, koreaderHash string) (string, error)
}

// Options holds the cache's disk limits and the services it needs.
type Options struct {
	DataDir string
	Hashes  Hashes
	// Source returns the folder's source, which is behind a mountio Gate.
	Source  func(sourceID string) (source.Source, bool)
	MaxSize int64
	MinFree int64
	// Free asks how many bytes are available. When nil, the cache asks the disk.
	Free   func(dir string) (int64, error)
	Logger *slog.Logger
}

// Cache keeps track of copies and their readers.
//
// A copy goes like this: "blobs/tmp/1234" grows while the book arrives from its storage. When all bytes are there and checked, it gets the name of its
// SHA-256, for example "blobs/sha256/ab/cd/abcd...". A file with that name is always a whole book.
type Cache struct {
	ctx           context.Context
	options       Options
	tmp, complete string
	background    sync.WaitGroup

	// mu guards the maps and entries. The source and catalog are never asked under it.
	mu      sync.Mutex
	running map[string]*entry   // The copies that run now, by file id.
	results map[version]result  // What the last copy of each file gave. A restart forgets it.
	readers map[*entry]struct{} // The entries that have an open Reader.
}

type result struct {
	sha string
	err error
}

type version struct {
	id, tag string
}

// entry is one book file that is being copied or read.
type entry struct {
	size, written int64 // For example 5,000,000 and 131,072 after the first piece.
	// tag is the version of the source file. path and sha are "" until the copy has its final name.
	tag, path, sha string
	err            error         // Why the copy failed.
	changed        chan struct{} // Closed and replaced at every change, to wake the readers that wait.
	refs           int           // Open Readers.
	door           *mountio.Door // nil for an ordinary disk.
	turn           chan struct{} // Room for one value. All copies from one cloud share it, so only one runs.

	// disk keeps the handle open during ReadAt, even when the copy is ready to rename.
	disk   sync.RWMutex
	handle *os.File
}

// New prepares the disk folders and clears unfinished copies. The context ends with the program.
func New(ctx context.Context, options Options) (*Cache, error) {
	if options.Free == nil {
		options.Free = diskFree
	}

	if options.Logger == nil {
		options.Logger = slog.New(slog.DiscardHandler)
	}

	root := filepath.Join(options.DataDir, "blobs")
	c := &Cache{
		ctx: ctx, options: options, tmp: filepath.Join(root, "tmp"), complete: filepath.Join(root, "sha256"),
		running: make(map[string]*entry), results: make(map[version]result), readers: make(map[*entry]struct{}),
	}

	if err := os.RemoveAll(c.tmp); err != nil {
		return nil, localError(err)
	}

	for _, dir := range []string{c.tmp, c.complete} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, localError(err)
		}
	}

	return c, nil
}

// Start starts a copy if one is needed and returns without waiting for the source.
func (c *Cache) Start(file store.File) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.running[file.ID] != nil || c.ready(file) != "" {
		return nil
	}

	_, err := c.start(file)
	return err
}

// start is called with mu held when the requested file has no ready or running copy.
func (c *Cache) start(file store.File) (*entry, error) {
	if err := c.ctx.Err(); err != nil {
		return nil, err
	}

	src, err := c.source(file)

	if err != nil {
		return nil, err
	}

	if file.Size < 0 {
		return nil, ErrChanged
	}

	// Status shows this failure until the next try.
	if err := c.makeRoom(file.Size); err != nil {
		c.remember(version{file.ID, file.Tag}, err)
		return nil, err
	}

	e := &entry{size: file.Size, tag: file.Tag, changed: make(chan struct{})}

	if gated, ok := src.(interface{ Door() *mountio.Door }); ok && src.Profile() == source.ProfileSlow {
		e.door = gated.Door()

		if e.door != nil {
			e.turn = c.copyTurn(e.door)
		}
	}

	key := version{file.ID, file.Tag}

	c.remember(key, nil)

	c.running[file.ID] = e
	c.background.Add(1)
	go c.run(file, src, e)

	return e, nil
}

func (c *Cache) copyTurn(door *mountio.Door) chan struct{} {
	for _, e := range c.running {
		if e.door == door {
			return e.turn
		}
	}

	return make(chan struct{}, 1)
}

// Status reports the state of a copy without opening the source.
func (c *Cache) Status(file store.File) Status {
	c.mu.Lock()
	defer c.mu.Unlock()

	if e := c.running[file.ID]; e != nil {
		return Status{State: Copying, Copied: e.written}
	}

	if c.ready(file) != "" {
		return Status{State: Ready, Copied: file.Size}
	}

	if last := c.results[version{file.ID, file.Tag}]; last.err != nil {
		return Status{State: Failed, Err: last.err}
	}

	src, err := c.source(file)

	// The door of the storage knows that it failed lately. Only Status says so. Start tries all the same, because only a try can find
	// that the storage is back, and the door itself refuses at once while it is closed.
	if err == nil && unreachable(src) {
		err = ErrStorageOff
	}

	if err != nil {
		return Status{State: Failed, Err: err}
	}

	return Status{State: None}
}

// remember keeps how the last try of a file ended. err is nil when a new try begins. The caller holds mu.
func (c *Cache) remember(key version, err error) {
	last := c.results[key]
	last.err = err
	c.results[key] = last
}

func (c *Cache) source(file store.File) (source.Source, error) {
	if file.Presence == "MISSING" {
		return nil, ErrMissing
	}

	if c.options.Source == nil {
		return nil, ErrStorageOff
	}

	src, ok := c.options.Source(file.SourceID)

	if !ok || src == nil {
		return nil, ErrStorageOff
	}

	return src, nil
}

func unreachable(src source.Source) bool {
	reporter, ok := src.(interface{ Status() mountio.Status })
	return ok && reporter.Status().State == mountio.Unreachable
}

func (c *Cache) ready(file store.File) string {
	last := c.results[version{file.ID, file.Tag}]

	if last.sha != "" && hasSize(c.blobPath(last.sha), file.Size) {
		return last.sha
	}

	sha := strings.ToLower(file.SHA256)

	if validHash(sha) && hasSize(c.blobPath(sha), file.Size) {
		return sha
	}

	return ""
}

func validHash(sha string) bool {
	if len(sha) != 64 {
		return false
	}

	_, err := hex.DecodeString(sha)
	return err == nil && sha == strings.ToLower(sha)
}

func (c *Cache) blobPath(sha string) string {
	return filepath.Join(c.complete, sha[:2], sha[2:4], sha)
}

func hasSize(path string, size int64) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() == size
}

// Wait waits for all copies to finish after the program context ends.
func (c *Cache) Wait() {
	// start looks at the context while it holds mu. After this pair of lines, no new copy can begin.
	c.mu.Lock()
	c.mu.Unlock()
	c.background.Wait()
}

func localError(err error) error {
	if diskFull(err) {
		return errors.Join(ErrNoSpace, err)
	}

	return err
}

// sourceError sorts an error of the storage.
func sourceError(ctx context.Context, src source.Source, err error) error {
	if errors.Is(err, ErrChanged) {
		return err
	}

	// "No such file" is true only when the folder itself answers and has something in it. A drive that is off can leave an empty folder,
	// or no folder at all, and then every book looks deleted.
	if errors.Is(err, fs.ErrNotExist) {
		if probe, probeErr := src.Probe(ctx); probeErr == nil && probe.Reachable && !probe.Empty {
			return errors.Join(ErrMissing, err)
		}
	}

	return errors.Join(ErrStorageOff, err)
}
