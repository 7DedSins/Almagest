package tests

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/source"
)

// memoryNode is one file or folder of the in-memory driver.
type memoryNode struct {
	entry   source.Entry
	content string
}

// memorySource is a driver that keeps its files in a map. It shows that the shared tests are not made for
// folders only: its pages hold two entries, its tags look like ETags and its order changes from call to call.
type memorySource struct {
	// "." is the root. "shelf/book" is a file keyed by its slash path.
	nodes   map[string]memoryNode
	version int
}

func newMemorySourceCase(_ *testing.T) sourceCase {
	// The root starts as a directory with no children.
	src := &memorySource{nodes: map[string]memoryNode{".": {entry: source.Entry{Name: ".", Dir: true}}}}
	return sourceCase{src: src, write: src.write, mkdir: src.mkdir, many: 5}
}

func (m *memorySource) mkdir(name string) {
	for ; name != "."; name = path.Dir(name) {
		m.nodes[name] = memoryNode{entry: source.Entry{Name: path.Base(name), Dir: true}}
	}
}

func (m *memorySource) write(name, content string, modTime time.Time) {
	m.mkdir(path.Dir(name))
	m.version++
	// Each write gets a new tag such as "v1" or "v2", even if the size stays the same.
	entry := source.Entry{Name: path.Base(name), Size: int64(len(content)), ModTime: modTime, Tag: fmt.Sprintf("v%d", m.version)}
	m.nodes[name] = memoryNode{entry: entry, content: content}
}

func (m *memorySource) ID() string      { return "memory" }
func (m *memorySource) Profile() string { return source.ProfileLocal }

func (m *memorySource) Probe(ctx context.Context) (source.ProbeResult, error) {
	if err := ctx.Err(); err != nil {
		return source.ProbeResult{}, err
	}

	// The root is always present. One node means it has no children.
	return source.ProbeResult{Reachable: true, Empty: len(m.nodes) == 1}, nil
}

func (m *memorySource) List(ctx context.Context, dir string, page func([]source.Entry) error) error {
	dir = path.Clean(dir)
	node, err := m.lookup(ctx, dir)

	if err != nil {
		return err
	}

	if !node.entry.Dir {
		return fmt.Errorf("%q is a file", dir)
	}

	// Collect direct children. "." is a root marker, never a child.
	var entries []source.Entry

	for name, child := range m.nodes {
		if name != "." && path.Dir(name) == dir {
			entries = append(entries, child.entry)
		}
	}

	// Chunk gives at most two entries per page. Each page has its own part of the slice.
	for chunk := range slices.Chunk(entries, 2) {
		if err := ctx.Err(); err != nil {
			return err
		}

		if err := page(chunk); err != nil {
			return err
		}
	}

	return ctx.Err()
}

func (m *memorySource) lookup(ctx context.Context, name string) (memoryNode, error) {
	if err := ctx.Err(); err != nil {
		return memoryNode{}, err
	}

	// "shelf/../book" becomes "book". "../secret" and "/secret" stay outside.
	if name = path.Clean(name); !fs.ValidPath(name) {
		return memoryNode{}, fs.ErrInvalid
	}

	node, ok := m.nodes[name]

	if !ok {
		return memoryNode{}, fs.ErrNotExist
	}

	return node, nil
}

func (m *memorySource) Open(ctx context.Context, name string) (source.File, error) {
	node, err := m.lookup(ctx, name)

	if err != nil {
		return nil, err
	}

	if node.entry.Dir {
		return nil, fmt.Errorf("%q is a directory", name)
	}

	return &memorySourceFile{Reader: strings.NewReader(node.content), ctx: ctx, tag: node.entry.Tag}, nil
}

type memorySourceFile struct {
	*strings.Reader
	ctx context.Context
	tag string
}

func (f *memorySourceFile) Tag() string  { return f.tag }
func (f *memorySourceFile) Close() error { return nil }

func (f *memorySourceFile) ReadAt(p []byte, off int64) (int, error) {
	if err := f.ctx.Err(); err != nil {
		return 0, err
	}

	return f.Reader.ReadAt(p, off)
}

// sourceErrContext says "cancelled" after Err was asked a set number of times. With 3, the first three
// answers are nil. This stops a read at an exact place, which a real cancel at the right moment cannot do.
type sourceErrContext struct {
	context.Context
	remaining int
}

func (c *sourceErrContext) Err() error {
	c.remaining--

	if c.remaining < 0 {
		return context.Canceled
	}

	return nil
}

// TestFSLargeReadStops checks that a read of 3 MiB can stop after 1 or 2 MiB, and is complete when nothing stops it.
func TestFSLargeReadStops(t *testing.T) {
	c := newFolderSourceCase(t, source.ProfileLocal)
	const mib = 1 << 20
	// Each block is 1 MiB. Different bytes let the test check the offset of each block read.
	content := append(bytes.Repeat([]byte{'a'}, mib), bytes.Repeat([]byte{'b'}, mib)...)
	content = append(content, bytes.Repeat([]byte{'c'}, mib)...)
	c.write("book", string(content), sourceStamp)
	buf := make([]byte, len(content))
	var one, two bool

	// Open may call Err itself. Try 1 through 20 successful checks before cancellation.
	for count := 1; count <= 20; count++ {
		ctx := &sourceErrContext{Context: t.Context(), remaining: count}
		file, err := c.src.Open(ctx, "book")

		if err != nil {
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("Open with %d checks: %v", count, err)
			}

			continue
		}

		clear(buf)
		n, readErr := file.ReadAt(buf, 0)

		if err := file.Close(); err != nil {
			t.Fatal(err)
		}

		if !errors.Is(readErr, context.Canceled) || (n != mib && n != 2*mib) {
			continue
		}

		if !bytes.Equal(buf[:n], content[:n]) {
			t.Errorf("ReadAt with %d checks returned wrong bytes in its first %d bytes", count, n)
		}

		one = one || n == mib
		two = two || n == 2*mib
	}

	if !one || !two {
		t.Fatalf("ReadAt cancelled after exactly 1 MiB: %v, after exactly 2 MiB: %v", one, two)
	}

	file := openSourceBook(t, t.Context(), c.src)
	defer file.Close()
	clear(buf)

	if n, err := file.ReadAt(buf, 0); err != nil || n != len(content) || !bytes.Equal(buf, content) {
		t.Fatalf("whole read = %d bytes, error = %v, want %d right bytes", n, err, len(content))
	}
}

// TestFSTag checks the exact text of a tag, because it is saved in the database. Another text would make every file look changed.
func TestFSTag(t *testing.T) {
	c := newFolderSourceCase(t, source.ProfileLocal)
	c.write("book", "hello", sourceStamp)
	// "hello" is 5 bytes. The tag joins 5 and the fixed time in Unix nanoseconds with a hyphen.
	want := fmt.Sprintf("5-%d", sourceStamp.UnixNano())

	if got := listedSourceBook(t, c.src).Tag; got != want {
		t.Errorf("folder file tag = %q, want %q", got, want)
	}
}
