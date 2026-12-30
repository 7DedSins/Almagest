package tests

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"math/rand"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/source"
)

// smallLimits has blocks of 4 bytes and remembers 2 of them, so a test can count every question to the storage.
func smallLimits() bookfile.Limits {
	limits := bookfile.DefaultLimits()
	limits.Block = 4
	limits.Blocks = 2

	return limits
}

// fakeBook is a slow storage with one file "book" on it.
func fakeBook(content string) *fakeSource {
	fake := newFakeSource()
	fake.write("book", content, sourceStamp)

	return fake
}

// openBook opens "book" as a scan does it: through a door for slow storage and with the tag from the folder list.
func openBook(t *testing.T, ctx context.Context, fake *fakeSource, limits bookfile.Limits) *bookfile.File {
	t.Helper()
	gate := mustDoor(t, mountio.LimitsFor(source.ProfileSlow)).Source(fake)
	file, err := bookfile.Open(ctx, gate, "book", fake.nodes["book"].entry.Tag, limits)

	if err != nil {
		t.Fatalf("Open = %v, want nil", err)
	}

	t.Cleanup(func() { file.Close() })

	return file
}

// readBook reads count bytes at off and gives the text that arrived.
func readBook(file *bookfile.File, off int64, count int) (string, error) {
	p := make([]byte, count)
	n, err := file.ReadAt(p, off)

	return string(p[:n]), err
}

func wantBook(t *testing.T, file *bookfile.File, off int64, count int, want string, wantErr error) {
	t.Helper()
	got, err := readBook(file, off, count)

	if got != want || !errors.Is(err, wantErr) || wantErr == nil && err != nil {
		t.Errorf("ReadAt(%d bytes at %d) = %q, %v, want %q, %v", count, off, got, err, want, wantErr)
	}
}

func wantQuestions(t *testing.T, file *bookfile.File, questions int, size int64) {
	t.Helper()

	if got, want := file.Usage(), (bookfile.Usage{Questions: questions, Bytes: size}); got != want {
		t.Errorf("Usage = %+v, want %+v", got, want)
	}
}

// wantBookError checks that the book is blamed, and for the right reason.
func wantBookError(t *testing.T, err, kind error) {
	t.Helper()
	var bookError *bookfile.BookError

	if !errors.As(err, &bookError) || !errors.Is(err, kind) {
		t.Errorf("error = %v, want a BookError of the kind %q", err, kind)
	}
}

// wantNoBlame checks that the storage or the caller stopped the work, and that nobody can mistake it for a broken book.
func wantNoBlame(t *testing.T, err, want error) {
	t.Helper()
	var bookError *bookfile.BookError

	if errors.As(err, &bookError) || !errors.Is(err, want) {
		t.Errorf("error = %v, want %q and no BookError", err, want)
	}
}

func TestBookDefaultLimits(t *testing.T) {
	want := bookfile.Limits{
		Read: 64 << 20, Time: 2 * time.Minute, Block: 64 << 10, Blocks: 16, Entries: 20_000,
		Directory: 4 << 20, Unpacked: 2 << 30, Part: 256 << 20, Ratio: 200, RatioFrom: 1 << 20,
		XML: 2 << 20, Depth: 100, Tokens: 100_000, Items: 100, Line: 1000, Text: 20_000, Picture: 16 << 20, Pixels: 16_000_000, PictureTime: 20 * time.Second,
		Steps: 100, Nesting: 50, Piece: 64 << 10, Tables: 50, TableSize: 16 << 20, PackSize: 8 << 20,
	}

	if got := bookfile.DefaultLimits(); got != want {
		t.Errorf("DefaultLimits = %+v, want %+v", got, want)
	}
}

func TestBookOpenRefusesBadLimits(t *testing.T) {
	changes := map[string]func(*bookfile.Limits){
		"Read":      func(l *bookfile.Limits) { l.Read = 0 },
		"Time":      func(l *bookfile.Limits) { l.Time = 0 },
		"Block":     func(l *bookfile.Limits) { l.Block = 0 },
		"Blocks":    func(l *bookfile.Limits) { l.Blocks = 0 },
		"Entries":   func(l *bookfile.Limits) { l.Entries = 0 },
		"Directory": func(l *bookfile.Limits) { l.Directory = 0 },
		"Unpacked":  func(l *bookfile.Limits) { l.Unpacked = 0 },
		"Part":      func(l *bookfile.Limits) { l.Part = -1 },
		"Ratio":     func(l *bookfile.Limits) { l.Ratio = 0 },
		"RatioFrom": func(l *bookfile.Limits) { l.RatioFrom = 0 },
		"XML":       func(l *bookfile.Limits) { l.XML = 0 },
		"Depth":     func(l *bookfile.Limits) { l.Depth = 0 },
		"Tokens":    func(l *bookfile.Limits) { l.Tokens = 0 },
		"Items":     func(l *bookfile.Limits) { l.Items = 0 },
		"Line":      func(l *bookfile.Limits) { l.Line = 0 },
		"Text":      func(l *bookfile.Limits) { l.Text = 0 },
		"Steps":     func(l *bookfile.Limits) { l.Steps = 0 },
		"Nesting":   func(l *bookfile.Limits) { l.Nesting = 0 },
		"Piece":     func(l *bookfile.Limits) { l.Piece = 0 },
		"Tables":    func(l *bookfile.Limits) { l.Tables = 0 },
		"TableSize": func(l *bookfile.Limits) { l.TableSize = 0 },
		"PackSize":  func(l *bookfile.Limits) { l.PackSize = 0 },
	}

	for name, change := range changes {
		fake := fakeBook("abc")
		limits := bookfile.DefaultLimits()
		change(&limits)
		file, err := bookfile.Open(t.Context(), fake, "book", "v1", limits)

		if err == nil || file != nil {
			t.Errorf("Open with %s of zero or less = %v, %v, want nil and an error", name, file, err)
		}

		if calls := fake.callCount("Open", 0); calls != 0 {
			t.Errorf("Open with a bad %s asked the storage %d times, want 0", name, calls)
		}
	}
}

// TestBookReadAtLikeGo compares many reads with bytes.Reader, which follows the rules of io.ReaderAt.
func TestBookReadAtLikeGo(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	content := make([]byte, 1000)
	random.Read(content)
	limits := smallLimits()
	limits.Block = 64
	limits.Blocks = 3
	limits.Read = 1 << 30
	file := openBook(t, t.Context(), fakeBook(string(content)), limits)
	want := bytes.NewReader(content)

	if file.Size() != 1000 {
		t.Errorf("Size = %d, want 1000", file.Size())
	}

	for range 5000 {
		// Reads of 1 to 300 bytes at 0 to 1099, so some begin or end behind the end of the file.
		off, count := random.Int63n(1100), 1+random.Intn(300)
		got, wanted := make([]byte, count), make([]byte, count)
		n, err := file.ReadAt(got, off)
		wantN, wantErr := want.ReadAt(wanted, off)

		if n != wantN || err != wantErr || !bytes.Equal(got, wanted) {
			t.Fatalf("ReadAt(%d bytes at %d) = %d, %v, want %d, %v with the same bytes", count, off, n, err, wantN, wantErr)
		}
	}
}

func TestBookReadAtBorders(t *testing.T) {
	file := openBook(t, t.Context(), fakeBook("abcdefghij"), smallLimits())

	if _, err := readBook(file, -1, 2); err == nil {
		t.Error("a negative place gave no error")
	}

	// The mistake with the negative place belongs to the caller, and the file still works.
	wantBook(t, file, 0, 0, "", nil)
	wantBook(t, file, 50, 0, "", nil)
	wantBook(t, file, 10, 1, "", io.EOF)
	wantBook(t, file, 11, 1, "", io.EOF)
	wantQuestions(t, file, 0, 0)
	wantBook(t, file, 8, 2, "ij", nil)
	wantBook(t, file, 8, 3, "ij", io.EOF)
	// Blocks have 4 bytes, and the last one also takes the rest: "efghij".
	wantQuestions(t, file, 1, 6)
	wantBook(t, file, 4, 6, "efghij", nil)
	wantQuestions(t, file, 1, 6)
	wantBook(t, file, 3, 1, "d", nil)
	wantQuestions(t, file, 2, 10)

	// A file with fewer than two full blocks is one block, and one with exactly two has two.
	for content, questions := range map[string]int{"abc": 1, "abcd": 1, "abcdefg": 1, "abcdefgh": 2, "abcdefghi": 2} {
		file := openBook(t, t.Context(), fakeBook(content), smallLimits())
		wantBook(t, file, 0, len(content), content, nil)
		wantQuestions(t, file, questions, int64(len(content)))
	}

	empty := openBook(t, t.Context(), fakeBook(""), smallLimits())
	wantBook(t, empty, 0, 1, "", io.EOF)
	wantQuestions(t, empty, 0, 0)
}

func TestBookRemembersBlocks(t *testing.T) {
	file := openBook(t, t.Context(), fakeBook("aaaabbbbccccdddd"), smallLimits())
	wantBook(t, file, 1, 2, "aa", nil)
	wantQuestions(t, file, 1, 4)
	wantBook(t, file, 0, 4, "aaaa", nil)
	wantQuestions(t, file, 1, 4)
	wantBook(t, file, 3, 2, "ab", nil)
	wantQuestions(t, file, 2, 8)
	// Use block a again, so b is now the one that was not used for the longest time. c takes its place.
	wantBook(t, file, 0, 1, "a", nil)
	wantBook(t, file, 8, 1, "c", nil)
	wantQuestions(t, file, 3, 12)
	wantBook(t, file, 0, 1, "a", nil)
	wantQuestions(t, file, 3, 12)
	wantBook(t, file, 4, 1, "b", nil)
	wantQuestions(t, file, 4, 16)
}

func TestBookReadLimit(t *testing.T) {
	limits := smallLimits()
	limits.Read = 8
	fake := fakeBook("aaaabbbbccccdddd")
	file := openBook(t, t.Context(), fake, limits)
	// Exactly 8 bytes are allowed.
	wantBook(t, file, 0, 8, "aaaabbbb", nil)
	got, err := readBook(file, 6, 4)

	if got != "bb" {
		t.Errorf("the bytes before the limit = %q, want bb", got)
	}

	wantBookError(t, err, bookfile.ErrLimit)

	if calls := fake.callCount("ReadAt", 0); calls != 2 {
		t.Errorf("the storage was asked %d times, want 2", calls)
	}

	// A remembered block is refused too. Otherwise a reader could go on with half a file.
	_, again := readBook(file, 0, 1)
	wantBookError(t, again, bookfile.ErrLimit)
}

func TestBookReplaced(t *testing.T) {
	fake := fakeBook("abc")
	gate := mustDoor(t, mountio.LimitsFor(source.ProfileSlow)).Source(fake)
	file, err := bookfile.Open(t.Context(), gate, "book", "another tag", bookfile.DefaultLimits())

	if file != nil {
		t.Error("Open gave a file with another tag")
	}

	wantNoBlame(t, err, bookfile.ErrReplaced)

	if opened, closed := fake.callCount("Open", 0), fake.callCount("Close", 0); opened != 1 || closed != 1 {
		t.Errorf("opened %d and closed %d times, want 1 and 1", opened, closed)
	}
}

func TestBookOpenErrors(t *testing.T) {
	fake := fakeBook("abc")
	gate := mustDoor(t, mountio.LimitsFor(source.ProfileSlow)).Source(fake)
	_, err := bookfile.Open(t.Context(), gate, "other", "v1", bookfile.DefaultLimits())
	wantNoBlame(t, err, fs.ErrNotExist)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = bookfile.Open(ctx, gate, "book", "v1", bookfile.DefaultLimits())
	wantNoBlame(t, err, context.Canceled)
}

// oddFile answers reads in ways that io.ReaderAt allows, and in ways that it forbids.
type oddFile struct {
	*memorySourceFile
	read func(p []byte, off int64) (int, error)
}

func (f *oddFile) ReadAt(p []byte, off int64) (int, error) { return f.read(p, off) }

type oddSource struct {
	*memorySource
	read func(p []byte, off int64) (int, error)
}

func (s *oddSource) Open(ctx context.Context, name string) (source.File, error) {
	file, err := s.memorySource.Open(ctx, name)

	if err != nil {
		return nil, err
	}

	return &oddFile{memorySourceFile: file.(*memorySourceFile), read: s.read}, nil
}

// TestBookOddAnswers asks the driver directly, because the door would already change some of these answers.
func TestBookOddAnswers(t *testing.T) {
	broken := errors.New("input/output error")
	cases := []struct {
		name string
		n    int
		err  error
		want error
	}{
		{"all bytes and EOF", 4, io.EOF, nil},
		{"too few bytes and EOF", 3, io.EOF, bookfile.ErrReplaced},
		{"too few bytes and unexpected EOF", 3, io.ErrUnexpectedEOF, bookfile.ErrReplaced},
		{"too few bytes and no error", 3, nil, bookfile.ErrReplaced},
		{"no bytes and EOF", 0, io.EOF, bookfile.ErrReplaced},
		{"some bytes and an error", 2, broken, broken},
		{"all bytes and an error", 4, broken, broken},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			calls := 0
			odd := &oddSource{memorySource: fakeBook("abcdefgh").memorySource, read: func(p []byte, off int64) (int, error) {
				calls++

				return copy(p[:c.n], "abcdefgh"[off:]), c.err
			}}
			file, err := bookfile.Open(t.Context(), odd, "book", "v1", smallLimits())

			if err != nil {
				t.Fatal(err)
			}

			if c.want == nil {
				wantBook(t, file, 0, 8, "abcdefgh", nil)
				return
			}

			got, err := readBook(file, 0, 4)

			if got != "" {
				t.Errorf("half a block gave the bytes %q, want none", got)
			}

			wantNoBlame(t, err, c.want)
			// The storage works again, but this file has a hole now. The first failure stays, and nothing is asked any more.
			c.n, c.err = 4, nil
			_, err = readBook(file, 4, 4)
			wantNoBlame(t, err, c.want)

			if calls != 1 {
				t.Errorf("the storage was asked %d times, want 1", calls)
			}
		})
	}
}

func TestBookTimeIsOver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := fakeBook("aaaabbbbccccdddd")
		// 50 seconds for each block are slow, but the storage is alive. After 2 minutes the third block is not there yet.
		fake.setPlan("ReadAt", 0, fakePlan{wait: 50 * time.Second})
		file := openBook(t, t.Context(), fake, smallLimits())
		start := time.Now()
		got, err := readBook(file, 0, 16)

		if got != "aaaabbbb" || time.Since(start) != 2*time.Minute {
			t.Errorf("got %q after %v, want aaaabbbb after 2m0s", got, time.Since(start))
		}

		wantNoBlame(t, err, bookfile.ErrTooSlow)
		_, err = readBook(file, 0, 1)
		wantNoBlame(t, err, bookfile.ErrTooSlow)
		// The storage is still busy with the last question. A test with a pretended clock must not end before that.
		time.Sleep(time.Minute)
	})
}

// TestBookOpenIsTooSlow checks that the time also counts while the storage opens the file.
func TestBookOpenIsTooSlow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := fakeBook("aaaa")
		fake.setPlan("Open", 0, fakePlan{wait: 50 * time.Second})
		limits := smallLimits()
		limits.Time = 20 * time.Second
		gate := mustDoor(t, mountio.LimitsFor(source.ProfileSlow)).Source(fake)
		_, err := bookfile.Open(t.Context(), gate, "book", "v1", limits)
		wantNoBlame(t, err, bookfile.ErrTooSlow)
		time.Sleep(time.Minute)
	})
}

// TestBookTimeIsOverWithoutReading is for a reader that works for minutes on remembered bytes.
func TestBookTimeIsOverWithoutReading(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		file := openBook(t, t.Context(), fakeBook("aaaa"), smallLimits())
		wantBook(t, file, 0, 4, "aaaa", nil)
		time.Sleep(2*time.Minute - time.Second)
		wantBook(t, file, 0, 4, "aaaa", nil)
		time.Sleep(time.Second)
		synctest.Wait()
		_, err := readBook(file, 0, 4)
		wantNoBlame(t, err, bookfile.ErrTooSlow)
	})
}

func TestBookStorageHangs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := fakeBook("aaaabbbb")
		release := make(chan struct{})
		fake.setSequence("ReadAt", fakePlan{}, fakePlan{hang: release})
		file := openBook(t, t.Context(), fake, smallLimits())
		got, err := readBook(file, 0, 8)

		if got != "aaaa" {
			t.Errorf("the bytes before the hanging read = %q, want aaaa", got)
		}

		wantNoBlame(t, err, mountio.ErrStalled)
		close(release)
		synctest.Wait()
	})
}

func TestBookCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := fakeBook("aaaabbbb")
		release := make(chan struct{})
		fake.setPlan("ReadAt", 0, fakePlan{hang: release})
		ctx, cancel := context.WithCancel(t.Context())
		file := openBook(t, ctx, fake, smallLimits())
		time.AfterFunc(10*time.Second, cancel)
		start := time.Now()
		_, err := readBook(file, 0, 4)
		wantNoBlame(t, err, context.Canceled)

		if waited := time.Since(start); waited != 10*time.Second {
			t.Errorf("the read ended after %v, want 10s", waited)
		}

		close(release)
		synctest.Wait()
	})
}

func TestBookClose(t *testing.T) {
	fake := fakeBook("aaaabbbb")
	file := openBook(t, t.Context(), fake, smallLimits())
	wantBook(t, file, 0, 4, "aaaa", nil)

	if err := file.Close(); err != nil {
		t.Errorf("Close = %v, want nil", err)
	}

	if err := file.Close(); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("second Close = %v, want fs.ErrClosed", err)
	}

	wantBook(t, file, 0, 4, "", fs.ErrClosed)
	wantBook(t, file, -1, 4, "", fs.ErrClosed)
	wantQuestions(t, file, 1, 4)

	if closed := fake.callCount("Close", 0); closed != 1 {
		t.Errorf("the file of the storage was closed %d times, want 1", closed)
	}

	// The door above refuses a second Close too. Without it, File must do that alone.
	direct := fakeBook("aaaa")
	file, err := bookfile.Open(t.Context(), direct, "book", "v1", smallLimits())

	if err != nil {
		t.Fatal(err)
	}

	first, second := file.Close(), file.Close()

	if first != nil || !errors.Is(second, fs.ErrClosed) || direct.callCount("Close", 0) != 1 {
		t.Errorf("two times Close = %v and %v with %d questions, want nil, fs.ErrClosed and 1", first, second, direct.callCount("Close", 0))
	}
}

// TestBookCloseEndsHangingRead checks that Close does not wait for a storage that gives no answer.
func TestBookCloseEndsHangingRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := fakeBook("aaaabbbb")
		release := make(chan struct{})
		fake.setPlan("ReadAt", 0, fakePlan{hang: release})
		file := openBook(t, t.Context(), fake, smallLimits())
		done := make(chan error, 1)
		go func() {
			_, err := readBook(file, 0, 4)
			done <- err
		}()

		synctest.Wait()
		start := time.Now()

		if err := file.Close(); err != nil {
			t.Errorf("Close = %v, want nil", err)
		}

		if waited := time.Since(start); waited != 0 {
			t.Errorf("Close waited %v for the hanging read", waited)
		}

		if err := <-done; err == nil {
			t.Error("the hanging read gave no error after Close")
		}

		close(release)
		synctest.Wait()
	})
}

func TestBookQuickHash(t *testing.T) {
	hash := func(content string) string {
		t.Helper()
		file := openBook(t, t.Context(), fakeBook(content), bookfile.DefaultLimits())
		got, err := file.QuickHash()
		storeOK(t, err)

		// One question for a small file and two for all others, however large they are.
		if want := 1 + len(content)/(128<<10); content != "" && file.Usage().Questions != min(want, 2) {
			t.Errorf("%d bytes needed %d questions, want %d", len(content), file.Usage().Questions, min(want, 2))
		}

		return got
	}
	// The sums come from the rule in words, worked out here a second time: the size in 8 bytes, then the two ends or everything.
	sum := func(size int, parts ...string) string {
		all := sha256.Sum256(append(binary.BigEndian.AppendUint64(nil, uint64(size)), strings.Join(parts, "")...))
		return hex.EncodeToString(all[:])
	}
	random := rand.New(rand.NewSource(1))
	data := make([]byte, 1_000_000)
	random.Read(data)
	text := string(data)
	storeWant(t, hash(""), "")
	storeWant(t, hash("abc"), sum(3, "abc"))
	storeWant(t, hash(text[:131_072]), sum(131_072, text[:131_072]))
	storeWant(t, hash(text[:131_073]), sum(131_073, text[:65_536], text[131_073-65_536:131_073]))
	storeWant(t, hash(text), sum(1_000_000, text[:65_536], text[1_000_000-65_536:]))
	storeWant(t, hash(text[:131_071]), sum(131_071, text[:131_071]))

	// The storage fails at the second end. Half a fingerprint is none.
	fake := fakeBook(text)
	fake.setSequence("ReadAt", fakePlan{}, fakePlan{err: errStorage, remaining: -1})
	got, err := openBook(t, t.Context(), fake, bookfile.DefaultLimits()).QuickHash()
	storeWant(t, got, "")
	wantNoBlame(t, err, errStorage)
}

// TestBookParallelReads is mostly for the race detector.
func TestBookParallelReads(t *testing.T) {
	content := bytes.Repeat([]byte("0123456789abcdef"), 200)
	limits := smallLimits()
	limits.Block = 100
	limits.Blocks = 4
	file := openBook(t, t.Context(), fakeBook(string(content)), limits)
	var group sync.WaitGroup

	for worker := range 8 {
		group.Go(func() {
			random := rand.New(rand.NewSource(int64(worker)))

			for range 300 {
				off := random.Intn(len(content) - 250)
				count := 1 + random.Intn(250)
				got, err := readBook(file, int64(off), count)

				if err != nil || got != string(content[off:off+count]) {
					t.Errorf("a parallel read of %d bytes at %d gave wrong bytes or %v", count, off, err)
					return
				}
			}
		})
	}

	group.Wait()
}
