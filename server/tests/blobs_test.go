package tests

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/blobs"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// savedHashes remembers what SaveHash was told.
type savedHashes struct {
	mu   sync.Mutex
	seen map[string]string // File id to SHA-256.
	err  error
}

func (s *savedHashes) SaveHash(_ context.Context, fileID, _, sha, _ string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.err != nil {
		return "", s.err
	}

	s.seen[fileID] = sha

	return fileID, nil
}

func (s *savedHashes) of(fileID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.seen[fileID]
}

// slowFake is a fake source that says it is a cloud folder.
type slowFake struct{ *fakeSource }

func (slowFake) Profile() string { return source.ProfileSlow }

// copyTest is a cache in front of a fake source behind a real door.
type copyTest struct {
	dir    string
	fake   *fakeSource
	gate   *mountio.Gate
	hashes *savedHashes
	cache  *blobs.Cache
	cancel context.CancelFunc
	free   atomic.Int64
	// capacity, when not 0, makes Free answer capacity minus all bytes below blobs/.
	capacity atomic.Int64
	noSource atomic.Bool
}

type copySettings struct {
	max, min int64
	stall    time.Duration
}

func newCopyTest(t *testing.T, settings copySettings) *copyTest {
	t.Helper()
	c := &copyTest{dir: testDir(t), fake: newFakeSource(), hashes: &savedHashes{seen: map[string]string{}}}
	limits := mountio.LimitsFor(source.ProfileLocal)

	if settings.stall != 0 {
		limits.Stall = settings.stall
	}

	c.gate = mustDoor(t, limits).Source(c.fake)
	c.free.Store(1 << 40)
	c.start(t, settings)

	return c
}

// start makes a new Cache on the same data folder, as after a restart.
func (c *copyTest) start(t *testing.T, settings copySettings) {
	t.Helper()

	if settings.max == 0 {
		settings.max = 1 << 30
	}

	ctx, cancel := context.WithCancel(context.Background())
	cache, err := blobs.New(ctx, blobs.Options{
		DataDir: c.dir, Hashes: c.hashes, MaxSize: settings.max, MinFree: settings.min,
		Source: func(id string) (source.Source, bool) {
			if id != "s" || c.noSource.Load() {
				return nil, false
			}

			return c.gate, true
		},
		Free: func(string) (int64, error) {
			if capacity := c.capacity.Load(); capacity != 0 {
				return capacity - treeSize(filepath.Join(c.dir, "blobs")), nil
			}

			return c.free.Load(), nil
		},
	})

	if err != nil {
		cancel()
		t.Fatalf("blobs.New: %v", err)
	}

	c.cache, c.cancel = cache, cancel
	t.Cleanup(func() {
		cancel()
		cache.Wait()
	})
}

func treeSize(dir string) int64 {
	var total int64
	filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}

		return nil
	})

	return total
}

// book writes a file into the fake source and gives it the way the catalog would.
func (c *copyTest) book(name, content string) store.File {
	c.fake.change(func() { c.fake.write(name, content, time.Now()) })

	return store.File{ID: "id-" + name, SourceID: "s", Path: name, Size: int64(len(content)), Tag: c.fake.nodes[name].entry.Tag, Presence: "PRESENT"}
}

// content gives text of n bytes that differs for each letter, so a piece in the wrong place is seen.
func content(letter byte, n int) string {
	data := make([]byte, n)

	for i := range data {
		data[i] = letter + byte(i%23)
	}

	return string(data)
}

func shaOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func (c *copyTest) blob(text string) string {
	sha := shaOf(text)
	return filepath.Join(c.dir, "blobs", "sha256", sha[:2], sha[2:4], sha)
}

func (c *copyTest) hasBlob(text string) bool {
	info, err := os.Stat(c.blob(text))
	return err == nil && info.Size() == int64(len(text))
}

func (c *copyTest) tmpFiles(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(c.dir, "blobs", "tmp"))
	storeOK(t, err)

	return len(entries)
}

// download reads a whole book, as one request would.
func (c *copyTest) download(file store.File) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	reader, err := c.cache.Open(ctx, file)

	if err != nil {
		return "", err
	}

	defer reader.Close()
	data, err := io.ReadAll(reader)

	return string(data), err
}

func (c *copyTest) mustDownload(t *testing.T, file store.File, want string) {
	t.Helper()
	got, err := c.download(file)

	if err != nil || got != want {
		t.Fatalf("download %s = %d bytes, error %v; want %d bytes", file.Path, len(got), err, len(want))
	}

	c.wantState(t, file, blobs.Ready)
}

func (c *copyTest) wantState(t *testing.T, file store.File, want blobs.State) blobs.Status {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)

	for {
		status := c.cache.Status(file)

		if status.State == want {
			return status
		}

		if time.Now().After(deadline) {
			t.Fatalf("Status(%s) = %+v, want %s", file.Path, status, want)
		}

		time.Sleep(time.Millisecond)
	}
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)

	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("never happened: %s", what)
		}

		time.Sleep(time.Millisecond)
	}
}

// used sets the time of the last use of a blob to some hours ago.
func (c *copyTest) used(t *testing.T, text string, hoursAgo int) {
	t.Helper()
	at := time.Now().Add(-time.Duration(hoursAgo) * time.Hour)
	storeOK(t, os.Chtimes(c.blob(text), at, at))
}

func TestCopyOnceAndServeFromTheCopy(t *testing.T) {
	c := newCopyTest(t, copySettings{})
	text := content('a', 400_000)
	file := c.book("dune.epub", text)

	if status := c.cache.Status(file); status.State != blobs.None {
		t.Fatalf("before the copy: %+v", status)
	}

	c.mustDownload(t, file, text)

	if !c.hasBlob(text) || c.tmpFiles(t) != 0 || c.hashes.of(file.ID) != shaOf(text) {
		t.Fatalf("blob %v, tmp %d, hash %q", c.hasBlob(text), c.tmpFiles(t), c.hashes.of(file.ID))
	}

	if status := c.cache.Status(file); status.Copied != file.Size || status.Err != nil {
		t.Fatalf("after the copy: %+v", status)
	}

	opens, reads := c.fake.callCount("Open", 0), c.fake.callCount("ReadAt", 0)
	c.mustDownload(t, file, text)

	if c.fake.callCount("Open", 0) != opens || c.fake.callCount("ReadAt", 0) != reads {
		t.Fatal("the second download asked the storage")
	}

	// Without the hash in the row, this Cache still knows its own copy.
	storeOK(t, c.cache.Start(file))

	if c.fake.callCount("Open", 0) != opens {
		t.Fatal("Start copied a ready book again")
	}
}

func TestCopiedBookNeedsNoStorage(t *testing.T) {
	c := newCopyTest(t, copySettings{})
	text := content('b', 200_000)
	file := c.book("book.pdf", text)
	c.mustDownload(t, file, text)
	c.cancel()
	c.cache.Wait()

	// After a restart the row has the hash. The folder is gone and the file is missing.
	c.noSource.Store(true)
	c.start(t, copySettings{})
	file.SHA256, file.Presence = shaOf(text), "MISSING"
	c.mustDownload(t, file, text)

	other := c.book("other.pdf", "xy")

	if _, err := c.download(other); !errors.Is(err, blobs.ErrStorageOff) {
		t.Fatalf("a book without a copy and without storage: %v", err)
	}

	if status := c.cache.Status(other); status.State != blobs.Failed || !errors.Is(status.Err, blobs.ErrStorageOff) {
		t.Fatalf("its status: %+v", status)
	}

	// A copy of the wrong size is no copy.
	storeOK(t, os.Truncate(c.blob(text), 10))

	if _, err := c.download(file); err == nil {
		t.Fatal("a short copy was served")
	}
}

func TestTwoReadersOneCopy(t *testing.T) {
	c := newCopyTest(t, copySettings{})
	text := content('c', 400_000)
	file := c.book("same.epub", text)
	release := make(chan struct{})
	c.fake.setSequence("ReadAt", fakePlan{}, fakePlan{hang: release}, fakePlan{})

	ctx := t.Context()
	first, err := c.cache.Open(ctx, file)
	storeOK(t, err)
	defer first.Close()
	second, err := c.cache.Open(ctx, file)
	storeOK(t, err)
	defer second.Close()

	if status := c.cache.Status(file); status.State != blobs.Copying || status.Copied != 128<<10 {
		t.Fatalf("while copying: %+v", status)
	}

	if first.SHA256() != "" {
		t.Fatal("a hash before the copy is complete")
	}

	results := make(chan string, 2)

	for _, reader := range []*blobs.Reader{first, second} {
		go func() {
			data, _ := io.ReadAll(reader)
			results <- string(data)
		}()
	}

	close(release)

	for range 2 {
		if got := <-results; got != text {
			t.Fatalf("a reader got %d bytes", len(got))
		}
	}

	c.wantState(t, file, blobs.Ready)

	// One Open for the copy, one for the check after it.
	if opens := c.fake.callCount("Open", 0); opens != 2 {
		t.Fatalf("the storage was opened %d times, want 2", opens)
	}

	// The same reader still works after the file has its final name, also from the middle.
	_, err = first.Seek(300_000, io.SeekStart)
	storeOK(t, err)
	rest, err := io.ReadAll(first)

	if err != nil || string(rest) != text[300_000:] {
		t.Fatalf("after the copy: %d bytes, %v", len(rest), err)
	}

	end, err := second.Seek(0, io.SeekEnd)

	if err != nil || end != file.Size {
		t.Fatalf("Seek to the end = %d, %v", end, err)
	}
}

func TestLastByteOnlyAfterTheCheck(t *testing.T) {
	for _, changed := range []bool{false, true} {
		c := newCopyTest(t, copySettings{})
		text := content('d', 300_000)
		file := c.book("late.epub", text)
		release := make(chan struct{})
		// The first Open is for the copy. The second one is the check after all bytes are there.
		c.fake.setSequence("Open", fakePlan{}, fakePlan{hang: release}, fakePlan{})

		reader, err := c.cache.Open(t.Context(), file)
		storeOK(t, err)

		start := make([]byte, len(text)-1)
		_, err = io.ReadFull(reader, start)

		if err != nil || string(start) != text[:len(text)-1] {
			t.Fatalf("all but the last byte: %v", err)
		}

		type answer struct {
			data []byte
			err  error
		}

		last := make(chan answer, 1)

		go func() {
			data, err := io.ReadAll(reader)
			last <- answer{data, err}
		}()

		select {
		case got := <-last:
			t.Fatalf("the last byte came before the check: %q %v", got.data, got.err)
		case <-time.After(100 * time.Millisecond):
		}

		if changed {
			c.book("late.epub", content('e', 300_000))
		}

		close(release)
		got := <-last
		reader.Close()

		if !changed {
			if got.err != nil || string(got.data) != text[len(text)-1:] {
				t.Fatalf("after a good check: %q %v", got.data, got.err)
			}

			continue
		}

		if len(got.data) != 0 || !errors.Is(got.err, blobs.ErrChanged) {
			t.Fatalf("after a changed file: %q %v", got.data, got.err)
		}

		status := c.wantState(t, file, blobs.Failed)

		if !errors.Is(status.Err, blobs.ErrChanged) || c.tmpFiles(t) != 0 || c.hasBlob(text) || c.hashes.of(file.ID) != "" {
			t.Fatalf("status %+v, tmp %d, blob %v", status, c.tmpFiles(t), c.hasBlob(text))
		}
	}
}

func TestStalledCopyFailsAndWorksAgain(t *testing.T) {
	c := newCopyTest(t, copySettings{stall: 100 * time.Millisecond})
	text := content('f', 400_000)
	file := c.book("throttled.epub", text)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	c.fake.setSequence("ReadAt", fakePlan{}, fakePlan{hang: release}, fakePlan{})

	got, err := c.download(file)

	if err == nil || errors.Is(err, context.DeadlineExceeded) || len(got) >= len(text) {
		t.Fatalf("a stalled copy gave %d bytes, error %v", len(got), err)
	}

	status := c.wantState(t, file, blobs.Failed)

	if !errors.Is(status.Err, blobs.ErrStorageOff) {
		t.Fatalf("status %+v", status)
	}

	eventually(t, "the tmp file is gone", func() bool { return c.tmpFiles(t) == 0 })
	c.fake.setSequence("ReadAt", fakePlan{})
	c.mustDownload(t, file, text)
}

func TestBrokenCopyIsNeverWhole(t *testing.T) {
	c := newCopyTest(t, copySettings{})
	text := content('g', 400_000)
	file := c.book("broken.epub", text)
	c.fake.setSequence("ReadAt", fakePlan{}, fakePlan{}, fakePlan{err: errors.New("transport endpoint is not connected"), remaining: -1})

	got, err := c.download(file)

	if err == nil || errors.Is(err, io.EOF) || len(got) >= len(text) || got != text[:len(got)] {
		t.Fatalf("got %d bytes, error %v", len(got), err)
	}

	c.wantState(t, file, blobs.Failed)

	if c.tmpFiles(t) != 0 || c.hasBlob(text) || c.hashes.of(file.ID) != "" {
		t.Fatal("something of a broken copy stayed")
	}
}

func TestCopyRefusesAnotherFile(t *testing.T) {
	c := newCopyTest(t, copySettings{})
	file := c.book("new.epub", "the new content")
	old := file
	old.Tag = "old"

	if _, err := c.download(old); !errors.Is(err, blobs.ErrChanged) {
		t.Fatalf("another tag: %v", err)
	}

	short := file
	short.Size--

	if _, err := c.download(short); !errors.Is(err, blobs.ErrChanged) {
		t.Fatalf("another size: %v", err)
	}

	gone := file
	gone.ID, gone.Path = "id-gone", "gone.epub"

	if _, err := c.download(gone); !errors.Is(err, blobs.ErrMissing) {
		t.Fatalf("no such file: %v", err)
	}

	missing := file
	missing.Presence = "MISSING"

	if err := c.cache.Start(missing); !errors.Is(err, blobs.ErrMissing) {
		t.Fatalf("a missing file: %v", err)
	}

	c.hashes.err = store.ErrChanged

	if _, err := c.download(file); !errors.Is(err, blobs.ErrChanged) {
		t.Fatalf("the catalog has another tag: %v", err)
	}
}

func TestEmptyAndOneByteBooks(t *testing.T) {
	c := newCopyTest(t, copySettings{})

	for _, text := range []string{"", "x"} {
		file := c.book("small"+text+".txt", text)
		c.mustDownload(t, file, text)
	}
}

func TestNoSpaceBelowTheFloor(t *testing.T) {
	c := newCopyTest(t, copySettings{min: 1000})
	c.free.Store(1500)
	file := c.book("big.epub", content('h', 600))

	if _, err := c.download(file); !errors.Is(err, blobs.ErrNoSpace) {
		t.Fatalf("error = %v, want ErrNoSpace", err)
	}

	if c.fake.callCount("Open", 0) != 0 || c.tmpFiles(t) != 0 {
		t.Fatal("a copy was started without space")
	}

	c.free.Store(1600)
	c.mustDownload(t, file, content('h', 600))
}

func TestFullDiskStopsACopy(t *testing.T) {
	c := newCopyTest(t, copySettings{min: 1000})
	text := content('i', 20<<20)
	file := c.book("huge.pdf", text)
	release := make(chan struct{})
	c.fake.setSequence("ReadAt", fakePlan{}, fakePlan{hang: release}, fakePlan{})
	c.free.Store(30 << 20)

	reader, err := c.cache.Open(t.Context(), file)
	storeOK(t, err)
	defer reader.Close()

	// Something else filled the disk while the copy ran.
	c.free.Store(10)
	close(release)
	data, err := io.ReadAll(reader)

	if !errors.Is(err, blobs.ErrNoSpace) || len(data) >= len(text) {
		t.Fatalf("got %d bytes, error %v", len(data), err)
	}

	c.wantState(t, file, blobs.Failed)
	eventually(t, "the tmp file is gone", func() bool { return c.tmpFiles(t) == 0 })
}

func TestOldestCopyGoesFirst(t *testing.T) {
	c := newCopyTest(t, copySettings{max: 2500})
	a, b, d := content('j', 1000), content('k', 1000), content('l', 1000)
	fileA, fileB, fileD := c.book("a", a), c.book("b", b), c.book("d", d)
	c.mustDownload(t, fileA, a)
	c.mustDownload(t, fileB, b)
	c.used(t, a, 1)
	c.used(t, b, 5)
	c.mustDownload(t, fileD, d)

	if !c.hasBlob(a) || c.hasBlob(b) || !c.hasBlob(d) {
		t.Fatalf("a %v, b %v, d %v; b was used longest ago", c.hasBlob(a), c.hasBlob(b), c.hasBlob(d))
	}

	// Opening a copy is a use.
	c.used(t, a, 9)
	c.used(t, d, 1)
	c.mustDownload(t, fileA, a)
	c.mustDownload(t, fileB, b)

	if !c.hasBlob(a) || !c.hasBlob(b) || c.hasBlob(d) {
		t.Fatalf("a %v, b %v, d %v; a was opened a moment ago", c.hasBlob(a), c.hasBlob(b), c.hasBlob(d))
	}
}

func TestCopyInUseStays(t *testing.T) {
	c := newCopyTest(t, copySettings{max: 2500})
	a, b, d := content('m', 1000), content('n', 1000), content('o', 1000)
	fileA, fileB, fileD := c.book("a", a), c.book("b", b), c.book("d", d)
	c.mustDownload(t, fileA, a)
	c.mustDownload(t, fileB, b)

	reader, err := c.cache.Open(t.Context(), fileA)
	storeOK(t, err)
	c.used(t, a, 9)
	c.used(t, b, 1)
	c.mustDownload(t, fileD, d)

	if !c.hasBlob(a) || c.hasBlob(b) {
		t.Fatalf("a %v, b %v; a is being read", c.hasBlob(a), c.hasBlob(b))
	}

	data, err := io.ReadAll(reader)

	if err != nil || string(data) != a {
		t.Fatalf("the open reader: %d bytes, %v", len(data), err)
	}

	storeOK(t, reader.Close())
	c.used(t, a, 9)
	c.mustDownload(t, fileB, b)

	if c.hasBlob(a) {
		t.Fatal("a is not in use any more and is the oldest")
	}
}

func TestBookLargerThanTheCacheGoesFirst(t *testing.T) {
	c := newCopyTest(t, copySettings{max: 1500})
	small, large, next := content('p', 1000), content('q', 4000), content('r', 400)
	fileSmall, fileLarge, fileNext := c.book("small", small), c.book("large", large), c.book("next", next)
	c.mustDownload(t, fileSmall, small)
	c.mustDownload(t, fileLarge, large)

	if c.hasBlob(small) || !c.hasBlob(large) {
		t.Fatalf("small %v, large %v", c.hasBlob(small), c.hasBlob(large))
	}

	c.mustDownload(t, fileSmall, small)
	c.used(t, small, 9)
	c.mustDownload(t, fileNext, next)

	if c.hasBlob(large) || !c.hasBlob(small) || !c.hasBlob(next) {
		t.Fatalf("large %v, small %v, next %v; the large one goes first", c.hasBlob(large), c.hasBlob(small), c.hasBlob(next))
	}
}

func TestRoomForTheFloor(t *testing.T) {
	c := newCopyTest(t, copySettings{min: 500})
	a, b, d := content('s', 1000), content('t', 1000), content('u', 1000)
	fileA, fileB, fileD := c.book("a", a), c.book("b", b), c.book("d", d)
	// Room for two books and the floor.
	c.capacity.Store(2600)
	c.mustDownload(t, fileA, a)
	c.mustDownload(t, fileB, b)
	c.used(t, a, 5)
	c.used(t, b, 1)
	c.mustDownload(t, fileD, d)

	if c.hasBlob(a) || !c.hasBlob(b) || !c.hasBlob(d) {
		t.Fatalf("a %v, b %v, d %v", c.hasBlob(a), c.hasBlob(b), c.hasBlob(d))
	}

	// Deleting everything would not be enough for this one, so nothing is deleted.
	tooBig := c.book("big", content('v', 5000))

	if _, err := c.download(tooBig); !errors.Is(err, blobs.ErrNoSpace) {
		t.Fatalf("error = %v", err)
	}

	if !c.hasBlob(b) || !c.hasBlob(d) {
		t.Fatal("copies were deleted for a book that does not fit anyway")
	}
}

func TestSameContentTwiceIsOneCopy(t *testing.T) {
	c := newCopyTest(t, copySettings{})
	text := content('w', 5000)
	one, two := c.book("here/one.epub", text), c.book("there/two.epub", text)
	c.mustDownload(t, one, text)
	c.mustDownload(t, two, text)

	if size := treeSize(filepath.Join(c.dir, "blobs")); size != int64(len(text)) {
		t.Fatalf("the copies take %d bytes, want %d", size, len(text))
	}
}

func TestLeavingDoesNotStopTheCopy(t *testing.T) {
	c := newCopyTest(t, copySettings{})
	text := content('x', 300_000)
	file := c.book("left.epub", text)
	release := make(chan struct{})
	c.fake.setSequence("ReadAt", fakePlan{hang: release}, fakePlan{})

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	if _, err := c.cache.Open(ctx, file); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v", err)
	}

	close(release)
	c.wantState(t, file, blobs.Ready)

	if !c.hasBlob(text) {
		t.Fatal("no copy")
	}
}

func TestStopEndsCopiesAndStartTidies(t *testing.T) {
	c := newCopyTest(t, copySettings{})
	file := c.book("open.epub", content('y', 300_000))
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	c.fake.setSequence("ReadAt", fakePlan{}, fakePlan{hang: release})
	storeOK(t, c.cache.Start(file))
	eventually(t, "the copy reads", func() bool { return c.fake.callCount("ReadAt", 0) == 2 })

	c.cancel()
	done := make(chan struct{})

	go func() {
		c.cache.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Wait did not return")
	}

	if c.tmpFiles(t) != 0 {
		t.Fatal("a half copy stayed")
	}

	// A killed program leaves its half copy. The next start removes it.
	leftover := filepath.Join(c.dir, "blobs", "tmp", "half")
	storeOK(t, os.WriteFile(leftover, bytes.Repeat([]byte("z"), 10), 0600))
	c.start(t, copySettings{})

	if c.tmpFiles(t) != 0 {
		t.Fatal("the half copy of a killed program stayed")
	}
}

func TestOneCopyAtATimeFromACloud(t *testing.T) {
	c := newCopyTest(t, copySettings{})
	// This door lets 4 calls in at once, so only the cache keeps the second copy waiting.
	c.gate = mustDoor(t, mountio.LimitsFor(source.ProfileLocal)).Source(slowFake{c.fake})
	one := c.book("one", content('1', 300_000))
	two := c.book("two", content('2', 300_000))
	release := make(chan struct{})
	c.fake.setSequence("ReadAt", fakePlan{hang: release}, fakePlan{})
	storeOK(t, c.cache.Start(one))
	eventually(t, "the first copy reads", func() bool { return c.fake.callCount("ReadAt", 0) == 1 })
	storeOK(t, c.cache.Start(two))
	time.Sleep(100 * time.Millisecond)

	if status := c.cache.Status(two); status.State != blobs.Copying || status.Copied != 0 {
		t.Fatalf("the second copy: %+v", status)
	}

	if opens := c.fake.callCount("Open", 0); opens != 1 {
		t.Fatalf("the cloud was opened %d times while the first copy ran", opens)
	}

	close(release)
	c.wantState(t, one, blobs.Ready)
	c.wantState(t, two, blobs.Ready)
}

// TestLargeCopyDoesNotBlockOthers: a book larger than the cache copies slowly, and another book is asked for.
func TestLargeCopyDoesNotBlockOthers(t *testing.T) {
	c := newCopyTest(t, copySettings{max: 2500})
	large := c.book("large", content('A', 9000))
	small := content('B', 1000)
	fileSmall := c.book("small", small)
	release := make(chan struct{})
	c.fake.setSequence("ReadAt", fakePlan{hang: release}, fakePlan{})
	storeOK(t, c.cache.Start(large))
	eventually(t, "the large copy reads", func() bool { return c.fake.callCount("ReadAt", 0) == 1 })
	c.mustDownload(t, fileSmall, small)
	close(release)
	c.wantState(t, large, blobs.Ready)
}

// After the folder was gone, the next try must reach it again, without a scan in between.
func TestStorageComesBack(t *testing.T) {
	c := newCopyTest(t, copySettings{})
	text := content('C', 1000)
	file := c.book("back.epub", text)
	c.fake.change(func() { c.fake.unreachable = true })
	_, err := c.gate.Probe(t.Context())
	storeOK(t, err)

	if status := c.cache.Status(file); status.State != blobs.Failed || !errors.Is(status.Err, blobs.ErrStorageOff) {
		t.Fatalf("while the folder is gone: %+v", status)
	}

	c.fake.change(func() { c.fake.unreachable = false })
	c.mustDownload(t, file, text)
}

// A drive that is off can leave no folder at all, or an empty one. A book is then not "missing".
func TestGoneFolderIsNotAMissingBook(t *testing.T) {
	for _, gone := range []string{"no folder", "empty folder"} {
		c := newCopyTest(t, copySettings{})
		file := c.book("here.epub", "content")
		c.fake.change(func() {
			if gone == "no folder" {
				c.fake.unreachable = true
			} else {
				c.fake.memorySource.nodes = map[string]memoryNode{".": c.fake.memorySource.nodes["."]}
			}
		})
		c.fake.setSequence("Open", fakePlan{err: fs.ErrNotExist, remaining: -1})

		if _, err := c.download(file); !errors.Is(err, blobs.ErrStorageOff) || errors.Is(err, blobs.ErrMissing) {
			t.Fatalf("%s: %v", gone, err)
		}
	}
}

func TestStartingTwiceIsOneCopy(t *testing.T) {
	c := newCopyTest(t, copySettings{})
	file := c.book("twice.epub", content('D', 300_000))
	release := make(chan struct{})
	c.fake.setSequence("ReadAt", fakePlan{hang: release}, fakePlan{})
	storeOK(t, c.cache.Start(file))
	eventually(t, "the copy reads", func() bool { return c.fake.callCount("ReadAt", 0) == 1 })
	storeOK(t, c.cache.Start(file))
	time.Sleep(100 * time.Millisecond)
	opens := c.fake.callCount("Open", 0)
	close(release)
	c.wantState(t, file, blobs.Ready)

	if opens != 1 || c.fake.callCount("Open", 0) != 2 {
		t.Fatalf("opened %d times while the copy ran and %d times in all, want 1 and 2", opens, c.fake.callCount("Open", 0))
	}
}

// A copy larger than the cache goes before an older small one.
func TestTooLargeCopyIsDeletedBeforeOlderOnes(t *testing.T) {
	c := newCopyTest(t, copySettings{max: 1500})
	small, large, next := content('E', 1000), content('F', 4000), content('G', 400)
	fileSmall, fileLarge, fileNext := c.book("small", small), c.book("large", large), c.book("next", next)
	held, err := c.cache.Open(t.Context(), fileLarge)
	storeOK(t, err)
	_, err = io.ReadAll(held)
	storeOK(t, err)
	// The large one is being read, so the small one can live beside it.
	c.mustDownload(t, fileSmall, small)
	storeOK(t, held.Close())
	c.used(t, small, 9)
	c.used(t, large, 1)
	c.mustDownload(t, fileNext, next)

	if c.hasBlob(large) || !c.hasBlob(small) || !c.hasBlob(next) {
		t.Fatalf("large %v, small %v, next %v", c.hasBlob(large), c.hasBlob(small), c.hasBlob(next))
	}
}

func TestClearKeepsCopiesInUse(t *testing.T) {
	c := newCopyTest(t, copySettings{})
	held := c.book("held.epub", "held")
	idle := c.book("idle.epub", "idle")
	growingText := content('g', 300_000)
	growing := c.book("growing.epub", growingText)
	c.mustDownload(t, held, "held")
	c.mustDownload(t, idle, "idle")
	reader, err := c.cache.Open(t.Context(), held)
	storeOK(t, err)
	defer reader.Close()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	before := c.fake.callCount("ReadAt", 0)
	// Completed calls still count towards the position in the fake's sequence.
	plans := make([]fakePlan, before+2)
	plans[len(plans)-1] = fakePlan{hang: release}
	c.fake.setSequence("ReadAt", plans...)
	storeOK(t, c.cache.Start(growing))
	eventually(t, "a copy has written its first piece", func() bool {
		return c.fake.callCount("ReadAt", 0) >= before+2 && c.tmpFiles(t) == 1
	})

	storeOK(t, c.cache.Clear(t.Context()))
	storeWant(t, c.hasBlob("held"), true)
	storeWant(t, c.hasBlob("idle"), false)
	storeWant(t, c.tmpFiles(t), 1)
	storeWant(t, c.cache.Status(growing).State, blobs.Copying)
}
