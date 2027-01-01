package tests

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/cover"
	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// goodBook is a small EPUB without a title, so its title is the file name.
var goodBook = smallBook("", "made up")

// goodStart is how every ZIP file begins.
const goodStart = "PK\x03\x04"

// smallBook builds an EPUB with these elements in its metadata and one chapter. The parts are not compressed, so two texts of the same length give two
// books of the same size.
func smallBook(metadata, text string) string {
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)

	for _, part := range [][2]string{{"mimetype", "application/epub+zip"}, {"META-INF/container.xml", container}, {"OEBPS/content.opf", opf(metadata)}, {"OEBPS/a.xhtml", text}} {
		out, err := w.CreateHeader(&zip.FileHeader{Name: part[0], Method: zip.Store})

		if err == nil {
			_, err = io.WriteString(out, part[1])
		}

		// Writing into memory cannot fail. If it does, a test must not go on with half a book.
		if err != nil {
			panic(err)
		}
	}

	if err := w.Close(); err != nil {
		panic(err)
	}

	return archive.String()
}

// readTest is a source with books behind a real door, and the catalog that a scan of it fills.
type readTest struct {
	db   *sql.DB
	c    *store.Catalog
	fake *fakeSource
	gate source.Source
	kind format.Kind
	// covers is beside the database.
	covers *cover.Folder
}

// newReadTest makes the source "memory" with these files. dir comes from outside, because a test with a pretended clock cannot make it.
func newReadTest(t *testing.T, dir string, kind format.Kind, limits mountio.Limits, names ...string) *readTest {
	t.Helper()
	db, c := storeTestDB(t, dir)
	library, err := c.AddLibrary(t.Context(), "Library", kind)
	storeOK(t, err)
	storeTestSource(t, c, library.ID, "memory")
	fake := newFakeSource()

	for _, name := range names {
		fake.write(name, goodBook, sourceStamp)
	}

	covers, err := cover.Open(dir)
	storeOK(t, err)

	return &readTest{db: db, c: c, fake: fake, gate: mustDoor(t, limits).Source(fake), kind: kind, covers: covers}
}

// fiveBooks gives a.epub to e.epub, already listed by a scan.
func fiveBooks(t *testing.T, dir string, limits mountio.Limits) *readTest {
	t.Helper()
	r := newReadTest(t, dir, format.Ebook, limits, "a.epub", "b.epub", "c.epub", "d.epub", "e.epub")
	r.list(t)

	return r
}

func slowDoor() mountio.Limits { return mountio.LimitsFor(source.ProfileSlow) }

// list is the first half of a scan: only the names.
func (r *readTest) list(t *testing.T) {
	t.Helper()
	_, err := scan.Run(t.Context(), r.c, r.gate, scan.Options{Kind: r.kind})
	storeOK(t, err)
}

// wantBooks compares the files that have a book.
func (r *readTest) wantBooks(t *testing.T, want ...string) {
	t.Helper()
	var lines []string

	for _, name := range want {
		f, _ := format.ByName(name)
		lines = append(lines, fmt.Sprintf("%s %s 1 %s", format.Title(name), f.Name, name))
	}

	snapshotValue(t, r.db.QueryRow(booksWithFiles), strings.Join(lines, "; "))
	snapshotValue(t, r.db.QueryRow("SELECT COUNT(*) FROM books"), len(want))
}

func problemPaths(problems []scan.Problem) string {
	var paths []string

	for _, problem := range problems {
		paths = append(paths, problem.Path)
	}

	return strings.Join(paths, " ")
}

// wantRead compares a report. bad and later are paths with a space between them.
func wantRead(t *testing.T, got scan.ReadReport, total, opened int, bad, later string) {
	t.Helper()

	if got.Total != total || got.Opened != opened || problemPaths(got.Bad) != bad || problemPaths(got.Later) != later {
		t.Errorf("report = %+v, want %d in total, %d opened, bad %q, later %q", got, total, opened, bad, later)
	}
}

func TestReadMakesBooks(t *testing.T) {
	var names []string

	// 250 files are three pages of the catalog.
	for i := range 250 {
		names = append(names, fmt.Sprintf("shelf%d/Book %03d.epub", i%7, i))
	}

	r := newReadTest(t, testDir(t), format.Ebook, slowDoor(), names...)
	r.list(t)
	var steps []int
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, func(done, total int) {
		steps = append(steps, done)

		if total != 250 {
			t.Errorf("progress says %d in total, want 250", total)
		}
	})

	storeOK(t, err)
	wantRead(t, report, 250, 250, "", "")
	slices.Sort(names)
	r.wantBooks(t, names...)

	// The first call is 0, before any book was opened.
	if len(steps) != 251 || !slices.IsSorted(steps) || steps[0] != 0 || steps[250] != 250 {
		t.Errorf("progress = %v, want 0 to 250", steps)
	}

	if opened, read := r.fake.callCount("Open", 0), r.fake.callCount("ReadAt", 0); opened != 250 || read != 250 || r.fake.callCount("Close", 0) != 250 {
		t.Errorf("opened %d files with %d reads, want 250 with one read each, all closed", opened, read)
	}

	// Nothing is new. The storage is not asked, and nobody is told about progress.
	probes := r.fake.callCount("Probe", 0)
	report, err = scan.Read(t.Context(), r.c, r.gate, r.covers, func(int, int) { t.Error("progress without a book") })
	storeOK(t, err)
	wantRead(t, report, 0, 0, "", "")

	if r.fake.callCount("Open", 0) != 250 || r.fake.callCount("Probe", 0) != probes {
		t.Error("the storage was asked although nothing is new")
	}

	// One file changes, and one is new.
	r.fake.write(names[3], goodBook+"!", sourceStamp)
	r.fake.write("new.pdf", "%PDF-1.7", sourceStamp)
	r.list(t)
	report, err = scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 2, 2, "", "")
	snapshotValue(t, r.db.QueryRow("SELECT COUNT(*) FROM books"), 251)
}

func TestReadBadBooks(t *testing.T) {
	r := newReadTest(t, testDir(t), format.Ebook, slowDoor(), "z good.epub")
	page := "<!doctype html><html>" + strings.Repeat("error ", 2000)

	for name, content := range map[string]string{
		"empty.epub": "", "empty.txt": "", "page.epub": page, "page.mobi": page, "zeros.pdf": strings.Repeat("\x00", 100_000), "late zeros.pdf": "%PDF-1.7" + strings.Repeat("\x00", 100_000),
	} {
		r.fake.write(name, content, sourceStamp)
	}

	_, err := scan.Run(t.Context(), r.c, r.gate, scan.Options{Kind: format.Ebook, TextFiles: true})
	storeOK(t, err)
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 7, 7, "empty.epub empty.txt page.epub page.mobi zeros.pdf", "")
	want := map[string]string{
		"empty.epub": "the file is empty", "empty.txt": "the file is empty", "page.epub": "the content is not EPUB",
		"page.mobi": "the content is not MOBI", "zeros.pdf": "the content is not PDF", "late zeros.pdf": "", "z good.epub": "",
	}

	for _, problem := range report.Bad {
		if problem.Err == nil || problem.Err.Error() != want[problem.Path] {
			t.Errorf("%s: %v, want %q", problem.Path, problem.Err, want[problem.Path])
		}
	}

	for _, file := range storeFiles(t, r.c, "memory") {
		if file.MetaError != want[file.Path] {
			t.Errorf("%s has the saved reason %q, want %q", file.Path, file.MetaError, want[file.Path])
		}
	}

	// All seven are listed as books, and the bad ones are left alone until they change.
	snapshotValue(t, r.db.QueryRow("SELECT COUNT(*) FROM books"), 7)
	report, err = scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 0, 0, "", "")
	r.fake.write("page.epub", goodBook, sourceStamp)
	r.list(t)
	report, err = scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 1, 1, "", "")
	storeWant(t, fileAt(t, r.c, "memory", "page.epub").MetaError, "")
}

func TestReadAudiobooksWait(t *testing.T) {
	r := newReadTest(t, testDir(t), format.Audiobook, slowDoor(), "Dune/01.mp3", "Dune/02.mp3", "Emma.m4b")
	r.list(t)
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 0, 0, "", "")
	r.wantBooks(t)
	storeWant(t, r.fake.callCount("Open", 0), 0)
}

// TestReadStopAnywhere stops after the first book, after the second one and so on. The next scan opens exactly the rest.
func TestReadStopAnywhere(t *testing.T) {
	for stop := range 6 {
		t.Run(fmt.Sprint(stop), func(t *testing.T) {
			r := fiveBooks(t, testDir(t), slowDoor())
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			report, err := scan.Read(ctx, r.c, r.gate, r.covers, func(done, _ int) {
				if done == stop {
					cancel()
				}
			})

			// After the fifth book everything is done, and the stop comes too late to matter.
			if stop < 5 && !errors.Is(err, context.Canceled) {
				t.Errorf("error = %v, want context.Canceled", err)
			}

			wantRead(t, report, 5, stop, "", "")
			storeWant(t, r.fake.callCount("Open", 0), stop)
			report, err = scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
			storeOK(t, err)
			wantRead(t, report, 5-stop, 5-stop, "", "")
			storeWant(t, r.fake.callCount("Open", 0), 5)
			r.wantBooks(t, "a.epub", "b.epub", "c.epub", "d.epub", "e.epub")
		})
	}
}

// TestReadStopInsideBook stops while the storage hangs in the middle of a book.
func TestReadStopInsideBook(t *testing.T) {
	dir := testDir(t)

	synctest.Test(t, func(t *testing.T) {
		r := fiveBooks(t, dir, slowDoor())
		release := make(chan struct{})
		r.fake.setSequence("ReadAt", fakePlan{}, fakePlan{hang: release})
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(5*time.Second, cancel)
		report, err := scan.Read(ctx, r.c, r.gate, r.covers, nil)

		if !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v, want context.Canceled", err)
		}

		wantRead(t, report, 5, 1, "", "")
		wantUnread(t, r.c, "memory", firstReaders, "b.epub", "c.epub", "d.epub", "e.epub")
		close(release)
		synctest.Wait()
	})
}

// TestReadStorageFails has single errors of the storage. No book is blamed, and every other book is opened.
func TestReadStorageFails(t *testing.T) {
	for _, op := range []string{"Open", "ReadAt"} {
		r := fiveBooks(t, testDir(t), slowDoor())
		r.fake.setSequence(op, fakePlan{}, fakePlan{err: errStorage, remaining: 1}, fakePlan{})
		report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
		storeOK(t, err)
		wantRead(t, report, 5, 4, "", "b.epub")

		if len(report.Later) == 1 && !errors.Is(report.Later[0].Err, errStorage) {
			t.Errorf("%s: the reason is %v, want the error of the storage", op, report.Later[0].Err)
		}

		r.wantBooks(t, "a.epub", "c.epub", "d.epub", "e.epub")
		storeWant(t, fileAt(t, r.c, "memory", "b.epub").MetaError, "")
		report, err = scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
		storeOK(t, err)
		wantRead(t, report, 1, 1, "", "")
	}
}

// TestReadTriesEachFileOnce has two pages of files. The second file of the first page fails, and it must not come again on the next page.
func TestReadTriesEachFileOnce(t *testing.T) {
	var names []string

	for i := range 150 {
		names = append(names, fmt.Sprintf("%03d.epub", i))
	}

	r := newReadTest(t, testDir(t), format.Ebook, slowDoor(), names...)
	r.list(t)
	r.fake.setSequence("Open", fakePlan{}, fakePlan{err: errStorage, remaining: 1}, fakePlan{})
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 150, 149, "", "001.epub")
	storeWant(t, r.fake.callCount("Open", 0), 150)
}

// TestReadStorageGoesAway: after three failures in a row the door closes, and the other books are not even tried.
func TestReadStorageGoesAway(t *testing.T) {
	var names []string

	for i := range 50 {
		names = append(names, fmt.Sprintf("%02d.epub", i))
	}

	r := newReadTest(t, testDir(t), format.Ebook, slowDoor(), names...)
	r.list(t)
	r.fake.setSequence("Open", fakePlan{}, fakePlan{}, fakePlan{err: errStorage, remaining: -1})
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)

	if !errors.Is(err, mountio.ErrUnreachable) {
		t.Errorf("error = %v, want ErrUnreachable", err)
	}

	wantRead(t, report, 50, 2, "", "02.epub 03.epub 04.epub")
	storeWant(t, r.fake.callCount("Open", 0), 5)
}

// goneSource is a folder whose files vanish, one by one or all at once.
type goneSource struct {
	*fakeSource
	missing func(name string) bool
	err     error
}

func (s *goneSource) Open(ctx context.Context, name string) (source.File, error) {
	if s.missing(name) {
		return nil, s.err
	}

	return s.fakeSource.Open(ctx, name)
}

func TestReadFileVanishes(t *testing.T) {
	r := fiveBooks(t, testDir(t), slowDoor())
	gone := &goneSource{fakeSource: r.fake, missing: func(name string) bool { return name == "b.epub" }, err: fmt.Errorf("open: %w", fs.ErrNotExist)}
	report, err := scan.Read(t.Context(), r.c, gone, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 5, 4, "", "b.epub")

	// A fault of the book itself is saved, also when it shows only while the file is opened.
	gone.err = &bookfile.BookError{Kind: bookfile.ErrBroken, Detail: "no end"}
	report, err = scan.Read(t.Context(), r.c, gone, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 1, 1, "b.epub", "")
	storeWant(t, fileAt(t, r.c, "memory", "b.epub").MetaError, "damaged: no end")
	gone.err = fmt.Errorf("open: %w", fs.ErrNotExist)

	// Now the whole folder is gone. Every other file would be "not there" too, so the reading ends at the first one.
	r = fiveBooks(t, testDir(t), slowDoor())
	tried := 0
	gone.fakeSource, gone.missing = r.fake, func(string) bool {
		tried++
		r.fake.unreachable = tried > 2

		return tried > 2
	}

	report, err = scan.Read(t.Context(), r.c, gone, r.covers, nil)

	if !errors.Is(err, scan.ErrNoFolder) || tried != 3 {
		t.Errorf("error = %v after %d files, want ErrNoFolder after 3", err, tried)
	}

	if report.Opened != 2 || len(report.Bad) != 0 {
		t.Errorf("report = %+v, want 2 opened and none bad", report)
	}

	// The mount is gone, and only an ordinary folder is left in its place.
	r = fiveBooks(t, testDir(t), slowDoor())
	gone.fakeSource, gone.missing, gone.err = r.fake, func(string) bool { return true }, fmt.Errorf("open: %w", source.ErrNotMounted)
	report, err = scan.Read(t.Context(), r.c, gone, r.covers, nil)

	if !errors.Is(err, source.ErrNotMounted) || report.Opened != 0 {
		t.Errorf("report = %+v, error = %v, want ErrNotMounted", report, err)
	}
}

// TestReadFileReplaced replaces a file after the names were listed. The catalog has the old change tag.
func TestReadFileReplaced(t *testing.T) {
	r := fiveBooks(t, testDir(t), slowDoor())
	r.fake.write("c.epub", "%PDF-1.7", sourceStamp)
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 5, 4, "", "c.epub")

	if len(report.Later) == 1 && !errors.Is(report.Later[0].Err, bookfile.ErrReplaced) {
		t.Errorf("the reason is %v, want ErrReplaced", report.Later[0].Err)
	}
}

// TestReadTagChangesInCatalog: somebody else saves another tag for a file while it is open. What was read belongs to the old file.
func TestReadTagChangesInCatalog(t *testing.T) {
	r := fiveBooks(t, testDir(t), slowDoor())
	change := &goneSource{fakeSource: r.fake, missing: func(name string) bool {
		if name == "b.epub" {
			catalogExec(t, r.db, "UPDATE files SET change_tag = 'other' WHERE path = 'b.epub'")
		}

		if name == "d.epub" {
			catalogExec(t, r.db, "DELETE FROM files WHERE path = 'd.epub'")
		}

		return false
	}}
	report, err := scan.Read(t.Context(), r.c, change, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 5, 3, "", "b.epub d.epub")
	r.wantBooks(t, "a.epub", "c.epub", "e.epub")
}

func TestReadSlowStorage(t *testing.T) {
	// The door waits longer here than usual. Then the 2 minutes for one book are what counts.
	patient := slowDoor()
	patient.Stall = time.Hour
	// A question that nobody waits for any more stays inside until the storage answers. With one place, the next book would have to wait for it.
	patient.Parallel, patient.Stuck = 10, 10
	slow, fast := fakePlan{wait: 3 * time.Minute}, fakePlan{}

	for name, row := range map[string]struct {
		plans  []fakePlan
		opened int
		later  string
		stops  bool
	}{
		"three in a row":      {[]fakePlan{fast, slow, slow, slow}, 1, "b.epub c.epub d.epub", true},
		"not in a row":        {[]fakePlan{slow, slow, fast, slow, slow}, 1, "a.epub b.epub d.epub e.epub", false},
		"an error in between": {[]fakePlan{slow, slow, {err: errStorage, remaining: 1}, slow, slow}, 0, "a.epub b.epub c.epub d.epub e.epub", false},
	} {
		dir := testDir(t)

		synctest.Test(t, func(t *testing.T) {
			r := fiveBooks(t, dir, patient)
			r.fake.setSequence("Open", row.plans...)
			report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)

			if row.stops != errors.Is(err, scan.ErrSlowStorage) || !row.stops && err != nil {
				t.Errorf("%s: error = %v, want ErrSlowStorage: %v", name, err, row.stops)
			}

			wantRead(t, report, 5, row.opened, "", row.later)
			time.Sleep(time.Hour)
		})
	}
}

// TestReadHangingStorage has a storage that gives no answer at all. After 60 seconds a question is over, and after three of them the door is closed.
func TestReadHangingStorage(t *testing.T) {
	dir := testDir(t)

	synctest.Test(t, func(t *testing.T) {
		r := fiveBooks(t, dir, slowDoor())
		release := make(chan struct{})
		r.fake.setPlan("Open", 0, fakePlan{hang: release})
		start := time.Now()
		report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)

		if !errors.Is(err, mountio.ErrUnreachable) || time.Since(start) != 3*time.Minute {
			t.Errorf("error = %v after %v, want ErrUnreachable after 3m0s", err, time.Since(start))
		}

		wantRead(t, report, 5, 0, "", "a.epub b.epub c.epub")
		close(release)
		synctest.Wait()
	})
}

// TestReadDatabaseFails: when the catalog cannot be written, every other book would fail too.
func TestReadDatabaseFails(t *testing.T) {
	r := fiveBooks(t, testDir(t), slowDoor())
	catalogExec(t, r.db, "CREATE TRIGGER stop BEFORE UPDATE OF read_version ON files WHEN old.path = 'b.epub' BEGIN SELECT RAISE(ABORT, 'disk full'); END")
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)

	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("error = %v, want the one of the database", err)
	}

	wantRead(t, report, 5, 1, "", "")
	storeWant(t, r.fake.callCount("Open", 0), 2)
}

// TestReadRealFolder opens books on a real disk, also with names that only some systems allow.
func TestReadRealFolder(t *testing.T) {
	folder := newFolderSourceCase(t, source.ProfileLocal)
	r := newReadTest(t, testDir(t), format.Ebook, slowDoor())
	names := []string{"Émile Zola/Germinal.epub", "a/b/c/Dune.kepub.epub", "x'y; DROP TABLE books.epub"}

	for _, name := range names {
		folder.mkdir(path.Dir(name))
		folder.write(name, goodBook, sourceStamp)
	}

	src := namedSource{folder.src, "memory"}
	_, err := scan.Run(t.Context(), r.c, src, scan.Options{Kind: format.Ebook})
	storeOK(t, err)
	report, err := scan.Read(t.Context(), r.c, src, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 3, 3, "", "")
	slices.Sort(names)
	r.wantBooks(t, names...)
}

// TestReadTitles: the title comes from inside the book, whatever the file is called, and a book without one keeps its file name.
func TestReadTitles(t *testing.T) {
	r := newReadTest(t, testDir(t), format.Ebook, slowDoor())
	protected := epub(t, opf("<dc:title>Locked</dc:title>"), zipPart{name: "META-INF/sinf.xml", data: "x"})

	for name, content := range map[string]string{
		"dune_v2.epub":    smallBook("<dc:title>Dune</dc:title><dc:language>en</dc:language><dc:publisher>Ace</dc:publisher><dc:date>1965</dc:date><dc:description>Sand</dc:description><dc:identifier>9780441172719</dc:identifier>", ""),
		"x.kepub.epub":    smallBook("<dc:title>The Hobbit</dc:title>", ""),
		"No Title.epub":   smallBook("", ""),
		"locked.epub":     protected,
		"broken.epub":     goodStart + " made up",
		"Not Inside.pdf":  "%PDF-1.7",
		"book of dune.7z": "x",
	} {
		r.fake.write(name, content, sourceStamp)
	}

	r.list(t)
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 6, 6, "broken.epub locked.epub", "")
	titles, err := r.c.Titles(t.Context(), "memory")
	storeOK(t, err)
	storeWant(t, titles, []store.TitledFile{
		{Title: "broken", Path: "broken.epub", Authors: []string{}}, {Title: "Dune", Path: "dune_v2.epub", Authors: []string{}}, {Title: "The Hobbit", Path: "x.kepub.epub", Authors: []string{}}, {Title: "Locked", Path: "locked.epub", Authors: []string{}},
		{Title: "No Title", Path: "No Title.epub", Authors: []string{}}, {Title: "Not Inside", Path: "Not Inside.pdf", Authors: []string{}},
	})

	snapshotValue(t, r.db.QueryRow("SELECT json_array(sort_title, language, publisher, published, description, identifiers) FROM books WHERE title = 'Dune'"),
		`["Dune","en","Ace","1965","Sand","{\"isbn\":\"9780441172719\"}"]`)
	storeWant(t, fileAt(t, r.c, "memory", "locked.epub").MetaError, "protected: only an app of the shop can open it")
	storeWant(t, []int{fileAt(t, r.c, "memory", "x.kepub.epub").ReadVersion, fileAt(t, r.c, "memory", "dune_v2.epub").ReadVersion, fileAt(t, r.c, "memory", "Not Inside.pdf").ReadVersion}, []int{4, 4, 4})

	// Files that the reader before this one has seen are opened once more. The protected book learns its title then, too, and a broken one is called like its file.
	catalogExec(t, r.db, "UPDATE files SET read_version = 1")
	catalogExec(t, r.db, "UPDATE books SET title = 'old', sort_title = 'old'")
	report, err = scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 6, 6, "broken.epub locked.epub", "")
	snapshotValue(t, r.db.QueryRow("SELECT group_concat(title, '; ') FROM (SELECT b.title FROM books b JOIN editions e ON e.book_id = b.id JOIN edition_files ef ON ef.edition_id = e.id JOIN files f ON f.id = ef.file_id ORDER BY f.path)"),
		"No Title; Not Inside; broken; Dune; Locked; The Hobbit")

	if _, err := r.c.Titles(t.Context(), "nothing"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Titles of an unknown source = %v, want ErrNotFound", err)
	}
}

// TestReadStorageFailsInsideBook: the storage fails while the text with the title is read. The book is tried again and keeps no wrong title.
func TestReadStorageFailsInsideBook(t *testing.T) {
	r := newReadTest(t, testDir(t), format.Ebook, slowDoor())
	r.fake.write("large.epub", bigEPUB(t), sourceStamp)
	r.list(t)
	// The start, the end, and then the package document in the middle.
	r.fake.setSequence("ReadAt", fakePlan{}, fakePlan{}, fakePlan{err: errStorage, remaining: 1}, fakePlan{})
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 1, 0, "", "large.epub")
	r.wantBooks(t)
	before := r.fake.callCount("ReadAt", 0)
	report, err = scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 1, 1, "", "")
	snapshotValue(t, r.db.QueryRow("SELECT title FROM books"), "Large")
	// A book of 2 MB costs three questions.
	storeWant(t, r.fake.callCount("ReadAt", 0)-before, 3)
}
