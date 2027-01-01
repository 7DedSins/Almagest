package bookfile

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sync"

	"github.com/7DedSins/Almagest/server/internal/source"
)

var (
	// ErrTooSlow and ErrReplaced are not the fault of the book. The next scan tries again.
	ErrTooSlow  = errors.New("the storage needed too long for this book")
	ErrReplaced = errors.New("the file was changed while it was read")

	// These are the kinds of BookError.
	ErrLimit       = errors.New("too large")
	ErrBroken      = errors.New("damaged")
	ErrProtected   = errors.New("protected")
	ErrUnsupported = errors.New("packed in a way that Almagest cannot read")
	ErrNoPart      = errors.New("not in the file")
)

// MetadataProblemPrefixes maps saved BookError prefixes to problem kinds.
// A missing part makes the whole book damaged for the purpose of this list.
func MetadataProblemPrefixes() map[string]string {
	return map[string]string{
		ErrBroken.Error():      "damaged",
		ErrProtected.Error():   "locked",
		ErrLimit.Error():       "too-large",
		ErrUnsupported.Error(): "unsupported",
		ErrNoPart.Error():      "damaged",
	}
}

// BookError says that the book itself is bad. It will be just as bad tomorrow, so the reason can be saved and the file is left alone until it changes.
// Every other error of this package means "nobody knows": the storage gave no answer, the time was over, or somebody cancelled.
type BookError struct {
	Kind   error  // ErrLimit, for example. errors.Is(err, ErrLimit) asks for it.
	Part   string // "OEBPS/content.opf", or "" when the whole file is meant.
	Detail string // For people, for example "it has more than 20000 parts".
}

func (e *BookError) Error() string {
	if e.Part == "" {
		return fmt.Sprintf("%v: %s", e.Kind, e.Detail)
	}

	// %q puts the name in quotes and writes control codes out. The name comes from a stranger.
	return fmt.Sprintf("part %q: %v: %s", e.Part, e.Kind, e.Detail)
}

// Unwrap lets errors.Is look inside.
func (e *BookError) Unwrap() error {
	return e.Kind
}

// Usage counts what one book cost: 7 questions to the storage and 449,536 bytes, for example.
type Usage struct {
	Questions int
	Bytes     int64
}

// block is a piece of the file. Block 3 of 64 KB has start 196,608.
type block struct {
	start int64
	data  []byte
}

// File is an open book. Readers for ZIP and other formats ask for many tiny pieces, often 4 KB. File reads whole blocks instead and remembers the
// last ones, so most pieces need no question to the storage.
type File struct {
	src    source.File
	ctx    context.Context
	cancel context.CancelFunc
	size   int64
	limits Limits

	// mu guards everything below. It is also held while the storage is asked, so there is one question at a time.
	mu sync.Mutex
	// failure is the first thing that went wrong, or fs.ErrClosed after Close. Every later read gives it again.
	// A ZIP reader that hides an error therefore cannot hide it from us.
	failure error
	usage   Usage
	// blocks finds a block by its start. recent has the same blocks in order, the one that was used last in front.
	blocks map[int64]*list.Element
	recent list.List
}

// Open opens a book. tag is the change tag from the folder list. The caller closes the File.
func Open(ctx context.Context, src source.Source, name, tag string, limits Limits) (*File, error) {
	if limits.Read <= 0 || limits.Time <= 0 || limits.Block <= 0 || limits.Blocks <= 0 ||
		limits.Entries <= 0 || limits.Directory <= 0 || limits.Unpacked <= 0 ||
		limits.Part <= 0 || limits.Ratio <= 0 || limits.RatioFrom <= 0 ||
		limits.XML <= 0 || limits.Depth <= 0 || limits.Tokens <= 0 ||
		limits.Items <= 0 || limits.Line <= 0 || limits.Text <= 0 ||
		limits.Steps <= 0 || limits.Nesting <= 0 || limits.Piece <= 0 || limits.Tables <= 0 ||
		limits.TableSize <= 0 || limits.PackSize <= 0 {
		return nil, errors.New("every limit for books must be more than zero")
	}

	// This context lives as long as the File. After 2 minutes, context.Cause gives ErrTooSlow for it.
	ctx, cancel := context.WithTimeoutCause(ctx, limits.Time, ErrTooSlow)
	opened, err := src.Open(ctx, name)

	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}

		cancel()
		return nil, err
	}

	if opened.Tag() != tag {
		cancel()
		opened.Close()
		return nil, ErrReplaced
	}

	return &File{
		src: opened, ctx: ctx, cancel: cancel, size: opened.Size(), limits: limits, blocks: make(map[int64]*list.Element),
	}, nil
}

// Size is the length of the file in bytes.
func (f *File) Size() int64 {
	return f.size
}

// Limits gives a copy of the limits that apply to this book.
func (f *File) Limits() Limits {
	return f.limits
}

// Usage says what the book cost until now.
func (f *File) Usage() Usage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.usage
}

// ReadAt follows the rules of io.ReaderAt, so ready-made readers can use a File. Several goroutines may call it.
func (f *File) ReadAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.failure != nil {
		return 0, f.failure
	}

	// This also stops a reader that works for minutes on remembered blocks only.
	if cause := context.Cause(f.ctx); cause != nil {
		f.failure = cause
		return 0, cause
	}

	if off < 0 {
		return 0, fmt.Errorf("cannot read at the negative place %d", off)
	}

	// n is the number of bytes that are in p already.
	n := 0
	blockSize := int64(f.limits.Block)
	// A file of 200,000 bytes has 3 full blocks of 65,536 and a rest of 3,392. The last block begins at 131,072 and takes the rest with it. So the end of
	// a file, where a ZIP has its table of contents, is always one question.
	lastStart := max(0, (f.size/blockSize-1)*blockSize)

	for n < len(p) && off < f.size {
		// Place 70,000 is in the block that starts at 65,536, and there it is byte 4,464. Place 199,000 of that file is in the last block.
		start := min(off-off%blockSize, lastStart)
		within := off - start
		data, err := f.readBlock(start)

		if err != nil {
			f.failure = err
			return n, err
		}

		copied := copy(p[n:], data[within:])
		n += copied
		off += int64(copied)
	}

	if n < len(p) {
		// The file ended before p was full.
		return n, io.EOF
	}

	return n, nil
}

// readBlock gives the block that begins at start, from memory or from the storage. The caller holds mu and remembers the failure.
func (f *File) readBlock(start int64) ([]byte, error) {
	if hit := f.blocks[start]; hit != nil {
		f.recent.MoveToFront(hit)
		// A list can hold anything. .(block) says that this value is a block.
		return hit.Value.(block).data, nil
	}

	// From the start of the last block, fewer than two blocks are left. It takes everything. All others have the full length and no more.
	length := f.size - start
	blockSize := int64(f.limits.Block)

	if length/blockSize >= 2 {
		length = blockSize
	}

	if f.usage.Bytes+length > f.limits.Read {
		return nil, &BookError{Kind: ErrLimit, Detail: fmt.Sprintf("more than %d bytes would have to be read", f.limits.Read)}
	}

	data := make([]byte, length)
	n, err := f.src.ReadAt(data, start)
	f.usage.Questions++
	f.usage.Bytes += int64(n)

	// The storage says only "cancelled". The cause says whether somebody cancelled or the time was over.
	if cause := context.Cause(f.ctx); cause != nil {
		return nil, cause
	}

	ended := err == nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)

	if !ended {
		return nil, err
	}

	// The storage said that the file is longer. So somebody replaced it with a shorter one just now.
	if int64(n) < length {
		return nil, ErrReplaced
	}

	if f.recent.Len() == f.limits.Blocks {
		// The last block in the list was not used for the longest time. It makes room.
		oldest := f.recent.Remove(f.recent.Back()).(block)
		delete(f.blocks, oldest.start)
	}

	f.blocks[start] = f.recent.PushFront(block{start: start, data: data})
	return data, nil
}

// readFailure gives the remembered failure, or nil.
func (f *File) readFailure() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.failure
}

// Close gives the file back to the storage.
func (f *File) Close() error {
	// First cancel, then wait for mu. A read that hangs in the storage holds mu, and cancel ends it.
	f.cancel()
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.failure == fs.ErrClosed {
		return fs.ErrClosed
	}

	f.failure = fs.ErrClosed
	// A closed File may stay in memory for a while. Its blocks, 1 MB and more, need not.
	f.blocks = nil
	f.recent.Init()
	return f.src.Close()
}
