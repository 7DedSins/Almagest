package tests

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// libraryTest is a service with a fake source for each folder.
type libraryTest struct {
	dataDir string
	db      *sql.DB
	c       *store.Catalog
	cfg     config.Config
	fakes   map[string]*fakeSource
	opened  map[string]config.Storage // What New gave to the opener.
	service *library.Service
}

// twoLibraries has "novels" on the disk, and "listening" with one folder on the disk and two on the storage "cloud".
func twoLibraries() config.Config {
	return config.Config{
		Libraries: []config.Library{
			{ID: "novels", Name: "Novels", Kind: format.Ebook, TextFiles: true, Folders: []config.Folder{{ID: "novels", Path: "/n"}}},
			{ID: "listening", Name: "Audiobooks", Kind: format.Audiobook, Folders: []config.Folder{
				{ID: "listening", Path: "/a"}, {ID: "listening/one", Path: "/c/1", Storage: "cloud"}, {ID: "listening/two", Path: "/c/2", Storage: "cloud"},
			}},
		},
		Storages: map[string]config.Storage{"cloud": {Profile: source.ProfileSlow}},
	}
}

func newLibraryTest(t *testing.T, dataDir string, cfg config.Config) *libraryTest {
	t.Helper()
	db, c := storeTestDB(t, dataDir)
	t.Cleanup(func() { db.Close() })
	l := &libraryTest{dataDir: dataDir, db: db, c: c, cfg: cfg, fakes: map[string]*fakeSource{}, opened: map[string]config.Storage{}}
	service, err := library.New(t.Context(), cfg, c, dataDir, library.Options{Open: func(folder config.Folder, storage config.Storage) (source.Source, error) {
		l.opened[folder.ID] = storage
		fake := newFakeSource()
		fake.write("a.epub", "x", sourceStamp)
		fake.write("a.mp3", "x", sourceStamp)
		fake.write("a.txt", "x", sourceStamp)
		l.fakes[folder.ID] = fake
		return namedSource{fake, folder.ID}, nil
	}})
	storeOK(t, err)
	l.service = service
	return l
}

// scanned gives the ids of the folders in the order in which their results came.
func (l *libraryTest) scanned(t *testing.T, request library.Request) ([]string, []library.Result, error) {
	t.Helper()
	var ids []string
	var results []library.Result
	err := l.service.Scan(t.Context(), request, library.Watch{Scanned: func(r library.Result) {
		ids = append(ids, r.Folder.ID)
		results = append(results, r)
	}})
	return ids, results, err
}

func TestLibraryScanAll(t *testing.T) {
	l := newLibraryTest(t, testDir(t), twoLibraries())

	for id, fake := range l.fakes {
		storeWant(t, fake.callCount("Probe", 0), 0)
		storeWant(t, len(storeFiles(t, l.c, id)), 0)
	}

	disk, cloud := config.Storage{Profile: source.ProfileLocal}, l.cfg.Storages["cloud"]
	storeWant(t, l.opened, map[string]config.Storage{"novels": disk, "listening": disk, "listening/one": cloud, "listening/two": cloud})
	l.fakes["listening/one"].unreachable = true
	ids, results, err := l.scanned(t, library.Request{})
	storeOK(t, err)
	storeWant(t, ids, []string{"novels", "listening", "listening/one", "listening/two"})
	novels, audio, away, last := results[0], results[1], results[2], results[3]

	// "novels" also takes text files, and "listening" takes only sound.
	if novels.Err != nil || novels.Report.New != 2 || novels.Report.KindSkipped != 1 || novels.Library.Name != "Novels" || novels.Folder.Path != "/n" {
		t.Errorf("novels = %+v, want a.epub and a.txt", novels)
	}

	if audio.Err != nil || audio.Report.New != 1 || audio.Report.KindSkipped != 2 {
		t.Errorf("listening = %+v, want a.mp3", audio)
	}

	if !errors.Is(away.Err, scan.ErrNoFolder) || last.Err != nil || last.Report.New != 1 {
		t.Errorf("one = %v, two = %+v, want ErrNoFolder and then one new file", away.Err, last)
	}
}

func TestLibraryScanRequest(t *testing.T) {
	l := newLibraryTest(t, testDir(t), twoLibraries())
	const all = `there is no library or folder "x" to scan. There are: novels, listening, listening/one, listening/two`

	for _, row := range []struct {
		request library.Request
		want    []string
		err     string
	}{
		{library.Request{ID: "novels"}, []string{"novels"}, ""},
		{library.Request{ID: "listening"}, []string{"listening", "listening/one", "listening/two"}, ""},
		{library.Request{ID: "listening/two"}, []string{"listening/two"}, ""},
		{library.Request{ID: "novels", Accept: 1}, []string{"novels"}, ""},
		{library.Request{ID: "listening/one", Accept: 1}, []string{"listening/one"}, ""},
		// With a number, "listening" can only be the folder without an own id.
		{library.Request{ID: "listening", Accept: 1}, []string{"listening"}, ""},
		{library.Request{Accept: 1}, nil, "--accept needs exactly one folder: novels, listening, listening/one, listening/two"},
		{library.Request{ID: "x"}, nil, all},
		{library.Request{ID: "x", Accept: 1}, nil, all},
	} {
		ids, _, err := l.scanned(t, row.request)

		if !slices.Equal(ids, row.want) || row.err == "" && err != nil || row.err != "" && (err == nil || err.Error() != row.err) {
			t.Errorf("%+v: scanned %v, error %v, want %v and %q", row.request, ids, err, row.want, row.err)
		}
	}

	if ids, _, err := l.scanned(t, library.Request{ID: "novels", Accept: -1}); err == nil || ids != nil {
		t.Error("Accept -1 was accepted")
	}

	l.fakes["novels"].lost = "a.epub"
	_, results, err := l.scanned(t, library.Request{ID: "novels", Accept: 1})
	storeOK(t, err)
	storeWant(t, results[0].Report.Missing, 1)
}

func TestLibraryAcceptNeedsOneFolder(t *testing.T) {
	cfg := twoLibraries()
	cfg.Libraries[1].Folders = cfg.Libraries[1].Folders[1:]
	l := newLibraryTest(t, testDir(t), cfg)
	const want = "--accept needs exactly one folder: listening/one, listening/two"

	if ids, _, err := l.scanned(t, library.Request{ID: "listening", Accept: 1}); err == nil || err.Error() != want || ids != nil {
		t.Errorf("scanned %v, error %v, want %q", ids, err, want)
	}
}

func TestLibraryOneScanAtATime(t *testing.T) {
	l := newLibraryTest(t, testDir(t), twoLibraries())
	unlock, err := store.LockScans(t.Context(), l.dataDir)
	storeOK(t, err)

	if ids, _, err := l.scanned(t, library.Request{}); !errors.Is(err, store.ErrScanRunning) || ids != nil {
		t.Errorf("scanned %v, error %v, want ErrScanRunning", ids, err)
	}

	storeOK(t, unlock())
	held := 0
	check := func() {
		if _, err := store.LockScans(t.Context(), l.dataDir); errors.Is(err, store.ErrScanRunning) {
			held++
		}
	}

	storeOK(t, l.service.Scan(t.Context(), library.Request{ID: "novels"}, library.Watch{
		Scanned: func(library.Result) { check() }, Opening: func(library.OpenProgress) { check() }, Opened: func(library.OpenResult) { check() },
	}))

	// One scan, two books with one call before them, and the end.
	if held != 5 {
		t.Errorf("the lock was held in %d of 5 calls", held)
	}

	// It is free again now, also after a scan that failed.
	unlock, err = store.LockScans(t.Context(), l.dataDir)
	storeOK(t, err)
	storeOK(t, unlock())
}

func TestLibraryCancel(t *testing.T) {
	l := newLibraryTest(t, testDir(t), twoLibraries())
	ctx, cancel := context.WithCancel(t.Context())
	var ids []string
	err := l.service.Scan(ctx, library.Request{}, library.Watch{Scanned: func(r library.Result) {
		ids = append(ids, r.Folder.ID)
		cancel()
	}, Opened: func(library.OpenResult) { t.Error("a book was opened after the cancel") }})

	if !errors.Is(err, context.Canceled) || !slices.Equal(ids, []string{"novels"}) {
		t.Errorf("scanned %v, error %v, want only novels and context.Canceled", ids, err)
	}
}

// threeFolders has three libraries of ebooks, "one", "two" and "three", each on its own storage.
func threeFolders() config.Config {
	cfg := config.Config{Storages: map[string]config.Storage{}}

	for _, id := range []string{"one", "two", "three"} {
		cfg.Storages[id] = config.Storage{Profile: source.ProfileSlow}
		cfg.Libraries = append(cfg.Libraries, config.Library{ID: id, Name: id, Kind: format.Ebook, Folders: []config.Folder{{ID: id, Path: "/" + id, Storage: id}}})
	}

	return cfg
}

// watched writes down everything that a scan tells, for example "scanned one", "opening one 0/1" and "opened one 1/1".
func (l *libraryTest) watched(ctx context.Context) ([]string, []library.OpenResult, error) {
	var lines []string
	var results []library.OpenResult
	err := l.service.Scan(ctx, library.Request{}, library.Watch{
		Scanned: func(r library.Result) { lines = append(lines, "scanned "+r.Folder.ID) },
		Opening: func(p library.OpenProgress) {
			lines = append(lines, fmt.Sprintf("opening %s%s %d/%d", p.Library.ID, strings.TrimPrefix(p.Folder.Path, "/"+p.Library.ID), p.Done, p.Total))
		},
		Opened: func(r library.OpenResult) {
			lines = append(lines, fmt.Sprintf("opened %s%s %d/%d", r.Library.ID, strings.TrimPrefix(r.Folder.Path, "/"+r.Library.ID), r.Report.Opened, r.Report.Total))
			results = append(results, r)
		},
	})

	return lines, results, err
}

// TestLibraryOpensAfterAllLists: first the names of all folders, then the books.
func TestLibraryOpensAfterAllLists(t *testing.T) {
	l := newLibraryTest(t, testDir(t), threeFolders())
	lines, results, err := l.watched(t.Context())
	storeOK(t, err)
	storeWant(t, lines, []string{"scanned one", "scanned two", "scanned three",
		"opening one 0/1", "opening one 1/1", "opened one 1/1", "opening two 0/1", "opening two 1/1", "opened two 1/1",
		"opening three 0/1", "opening three 1/1", "opened three 1/1"})

	for _, r := range results {
		storeOK(t, r.Err)
	}

	lines, _, err = l.watched(t.Context())
	storeOK(t, err)
	storeWant(t, lines, []string{"scanned one", "scanned two", "scanned three", "opened one 0/0", "opened two 0/0", "opened three 0/0"})

	// Without anybody who watches, the scan works too.
	l.fakes["one"].write("b.epub", "x", sourceStamp)
	storeOK(t, l.service.Scan(t.Context(), library.Request{}, library.Watch{}))
	storeWant(t, unreadPaths(t, l.c, "one", firstReaders, "", 10), []string{})
}

// TestLibraryOpensNothingAfterBadScan: "one" cannot be reached and "two" is suspect, for example because another disk is in its place.
func TestLibraryOpensNothingAfterBadScan(t *testing.T) {
	l := newLibraryTest(t, testDir(t), threeFolders())

	for i := range 10 {
		l.fakes["two"].write(fmt.Sprintf("old%d.epub", i), "x", sourceStamp)
	}

	_, _, err := l.watched(t.Context())
	storeOK(t, err)

	for _, fake := range l.fakes {
		fake.write("new.epub", "x", sourceStamp)
	}

	l.fakes["one"].unreachable = true

	for i := range 10 {
		delete(l.fakes["two"].nodes, fmt.Sprintf("old%d.epub", i))
	}

	lines, _, err := l.watched(t.Context())
	storeOK(t, err)
	storeWant(t, lines, []string{"scanned one", "scanned two", "scanned three", "opening three 0/1", "opening three 1/1", "opened three 1/1"})
	storeWant(t, unreadPaths(t, l.c, "two", firstReaders, "", 10), []string{"new.epub"})
}

// TestLibraryOpeningFails: the storage of "one" breaks while its book is opened. The others go on, and the scan itself is no failure.
func TestLibraryOpeningFails(t *testing.T) {
	l := newLibraryTest(t, testDir(t), threeFolders())

	for i := range 5 {
		l.fakes["one"].write(fmt.Sprintf("b%d.epub", i), "x", sourceStamp)
	}

	l.fakes["one"].setPlan("Open", 0, fakePlan{err: errStorage, remaining: -1})
	lines, results, err := l.watched(t.Context())
	storeOK(t, err)

	if len(results) != 3 || !errors.Is(results[0].Err, mountio.ErrUnreachable) || len(results[0].Report.Later) != 3 || results[1].Err != nil || results[2].Report.Opened != 1 {
		t.Errorf("lines = %q\nresults = %+v, want ErrUnreachable for one, and two and three opened", lines, results)
	}
}

func TestLibraryCancelWhileOpening(t *testing.T) {
	l := newLibraryTest(t, testDir(t), threeFolders())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var ends []string
	err := l.service.Scan(ctx, library.Request{}, library.Watch{
		Opening: func(library.OpenProgress) { cancel() },
		Opened: func(r library.OpenResult) {
			ends = append(ends, fmt.Sprint(r.Folder.ID, " ", r.Report.Opened, " ", r.Err))
		},
	})

	if !errors.Is(err, context.Canceled) || !slices.Equal(ends, []string{"one 0 context canceled"}) {
		t.Errorf("ends = %q, error = %v, want only one, and context.Canceled", ends, err)
	}
}

func TestLibraryPrintOpened(t *testing.T) {
	folder := config.Folder{ID: "novels", Path: "/library/No\x1bvels"}
	problems := func(count int, err error) []scan.Problem {
		var list []scan.Problem

		for i := range count {
			list = append(list, scan.Problem{Path: fmt.Sprintf("b%d.epub", i), Err: err})
		}

		return list
	}

	empty := errors.New("the file is empty")

	for name, row := range map[string]struct {
		report scan.ReadReport
		err    error
		want   string
	}{
		"nothing new": {scan.ReadReport{}, nil, ""},
		"all good":    {scan.ReadReport{Total: 512, Opened: 512}, nil, "  512 books opened\n"},
		"two bad": {scan.ReadReport{Total: 512, Opened: 512, Bad: []scan.Problem{{Path: "a\n.epub", Err: errors.New("bad\tnews")}, {Path: "b.pdf", Err: empty}}}, nil,
			"  512 books opened, 2 with a problem\n    \"a\\n.epub\": \"bad\\tnews\"\n    b.pdf: the file is empty\n"},
		"many bad": {scan.ReadReport{Total: 12, Opened: 12, Bad: problems(12, empty)}, nil,
			"  12 books opened, 12 with a problem\n" + strings.Repeat("    b#.epub: the file is empty\n", 10) + "    and 2 more\n"},
		"some later": {scan.ReadReport{Total: 5, Opened: 3, Later: problems(2, mountio.ErrStalled)}, nil,
			"  3 books opened\n  2 books could not be opened now. The next scan tries again\n" + strings.Repeat("    b#.epub: the storage gave no answer in time\n", 2)},
		"stopped": {scan.ReadReport{Total: 512, Opened: 120, Bad: problems(1, empty), Later: problems(3, errStorage)}, mountio.ErrUnreachable,
			"  120 of 512 books opened, 1 with a problem\n    b#.epub: the file is empty\n  3 books could not be opened now. The next scan tries again\n" +
				strings.Repeat("    b#.epub: input/output error\n", 3) + "  STOPPED: the storage is not reachable. The next scan goes on from here\n"},
		"cancelled":      {scan.ReadReport{Total: 512, Opened: 120}, context.Canceled, "  120 of 512 books opened\n  STOPPED. The next scan goes on from here\n"},
		"cannot count":   {scan.ReadReport{}, errStorage, "  STOPPED: input/output error. The next scan goes on from here\n"},
		"nothing worked": {scan.ReadReport{Total: 2, Later: problems(2, errStorage)}, nil, "  0 books opened\n  2 books could not be opened now. The next scan tries again\n" + strings.Repeat("    b#.epub: input/output error\n", 2)},
	} {
		var out bytes.Buffer
		library.WriteOpened(&out, library.OpenResult{Folder: folder, Report: row.report, Err: row.err})

		// "b#" stands for b0, b1 and so on.
		if got := bookNumber.ReplaceAllString(out.String(), "b#.epub"); got != row.want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got, row.want)
		}
	}
}

var bookNumber = regexp.MustCompile(`b[0-9]+\.epub`)

func TestLibraryProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		write := library.ProgressWriter(&out)
		step := func(id string, done, total int) {
			write(library.OpenProgress{Folder: config.Folder{ID: id, Path: "/" + id}, Done: done, Total: total})
		}

		step("novels", 0, 30)

		// One book in a second. Lines come after 10 and after 20 seconds, and none at the end.
		for done := 1; done <= 30; done++ {
			time.Sleep(time.Second)
			step("novels", done, 30)
		}

		step("sc\x1bifi", 0, 2)
		time.Sleep(9 * time.Second)
		step("sc\x1bifi", 1, 2)
		time.Sleep(time.Hour)
		step("sc\x1bifi", 2, 2)
		storeWant(t, out.String(), "  opening 30 new or changed books in /novels\n  10 of 30\n  20 of 30\n  opening 2 new or changed books in \"/sc\\x1bifi\"\n")
	})
}

func TestLibraryCompareProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		write := library.CompareWriter(&out)

		for done := range 31 {
			write(library.OpenProgress{Folder: config.Folder{ID: "novels", Path: "/no\x1bvels"}, Done: done, Total: 30})
			time.Sleep(time.Second)
		}

		storeWant(t, out.String(), "Looking for renamed files in \"/no\\x1bvels\": 10 of 30\nLooking for renamed files in \"/no\\x1bvels\": 20 of 30\n")
	})
}

// TestLibraryComparing: the service passes the progress on, and it comes before the result of the folder.
func TestLibraryComparing(t *testing.T) {
	l := newLibraryTest(t, testDir(t), threeFolders())
	_, _, err := l.watched(t.Context())
	storeOK(t, err)
	delete(l.fakes["two"].nodes, "a.epub")
	l.fakes["two"].write("b.epub", "x", sourceStamp)
	nextMillisecond()
	var lines []string
	storeOK(t, l.service.Scan(t.Context(), library.Request{ID: "two"}, library.Watch{
		Comparing: func(p library.OpenProgress) {
			lines = append(lines, fmt.Sprintf("comparing %s %s %d/%d", p.Library.ID, p.Folder.Path, p.Done, p.Total))
		},
		Scanned: func(r library.Result) { lines = append(lines, fmt.Sprintf("scanned %d renamed", r.Report.Renamed)) },
	}))
	storeWant(t, lines, []string{"comparing two /two 0/1", "comparing two /two 1/1", "scanned 1 renamed"})
}

// TestTimetableOpeningStops: the log says why no more books are opened, and the time of the next scan does not move.
func TestTimetableOpeningStops(t *testing.T) {
	dir := testDir(t)

	synctest.Test(t, func(t *testing.T) {
		cfg := threeFolders()
		cfg.Libraries = cfg.Libraries[:1]
		cfg.Scan = config.Schedule{Every: time.Hour}
		l := newLibraryTest(t, dir, cfg)

		for i := range 5 {
			l.fakes["one"].write(fmt.Sprintf("b%d.epub", i), "x", sourceStamp)
		}

		l.fakes["one"].setPlan("Open", 0, fakePlan{wait: 5 * time.Second, err: errStorage, remaining: -1})
		tt := &timetableTest{libraryTest: l, log: &lockedBuffer{}}
		tt.start(t)
		time.Sleep(time.Hour + time.Minute)
		storeWant(t, tt.scans(t, "one"), "1 00:00, 1 01:00")
		tt.stop()

		if log := tt.log.String(); !strings.Contains(log, `level=WARN msg="opening books stopped" folder=one opened=0 later=3 error="open \"b2.epub\": the storage is not reachable: input/output error"`) {
			t.Errorf("log = %s\nwant a line about the storage", log)
		}
	})
}

// TestLibrarySharedDoor: two folders on one storage share its door, and the disk has its own. One failure closes a door here for the next folder.
func TestLibrarySharedDoor(t *testing.T) {
	l := newLibraryTest(t, testDir(t), twoLibraries())
	first := l.fakes["listening/one"]

	// Three broken folders in a row close the door of the cloud.
	for _, dir := range []string{"x", "y", "z"} {
		first.mkdir(dir)
		first.setFolder(dir, fakePlan{err: errStorage, remaining: -1})
	}

	_, results, err := l.scanned(t, library.Request{ID: "listening"})
	storeOK(t, err)

	if results[0].Err != nil || len(results[1].Report.Problems) != 3 || !errors.Is(results[2].Err, mountio.ErrUnreachable) {
		t.Errorf("disk %v, one %d problems, two %v, want nil, 3 and ErrUnreachable", results[0].Err, len(results[1].Report.Problems), results[2].Err)
	}

	storeWant(t, l.fakes["listening/two"].callCount("Probe", 0), 0)
	_, results, err = l.scanned(t, library.Request{ID: "novels"})
	storeOK(t, err)
	storeOK(t, results[0].Err)
}

func TestLibraryNewFails(t *testing.T) {
	_, c := storeTestDB(t, testDir(t))
	_, err := library.New(t.Context(), twoLibraries(), c, testDir(t), library.Options{Open: func(folder config.Folder, _ config.Storage) (source.Source, error) {
		return nil, errStorage
	}})

	if !errors.Is(err, errStorage) || !strings.HasPrefix(err.Error(), `folder "novels": `) {
		t.Errorf("New = %v, want the reason with the folder", err)
	}
}

func TestLibraryOpenFolder(t *testing.T) {
	src, err := library.OpenFolder(config.Folder{ID: "novels", Path: testDir(t)}, config.Storage{Profile: source.ProfileLocal})
	storeOK(t, err)
	storeWant(t, [2]string{src.ID(), src.Profile()}, [2]string{"novels", "local"})
	probe, err := src.Probe(t.Context())

	if err != nil || !probe.Reachable || !probe.Empty {
		t.Errorf("Probe = %+v, %v, want an empty folder", probe, err)
	}

	// On Linux the temporary folder is on another kind of storage. Elsewhere the kind cannot be checked at all.
	src, err = library.OpenFolder(config.Folder{ID: "novels", Path: testDir(t)}, config.Storage{Profile: source.ProfileSlow, Type: "fuse.nothing"})

	if err == nil {
		_, err = src.Probe(t.Context())
	}

	if err == nil {
		t.Error("a folder on the wrong kind of storage was accepted")
	}
}

func TestLibraryPrint(t *testing.T) {
	result := library.Result{Library: config.Library{ID: "novels", Name: "Novels"}, Folder: config.Folder{ID: "novels/disk", Path: "/library/Novels"}}
	failed := func(err error) library.Result {
		r := result
		r.Err, r.Report.New = err, 5
		return r
	}
	full := result
	full.Report = scan.Report{New: 3, Changed: 1, Same: 496, TextSkipped: 2, KindSkipped: 5, OtherSkipped: 14, Absent: 3, Missing: 4, TooSoon: 2, Lost: 9}
	renamed := result
	renamed.Report = scan.Report{New: 1, Same: 500, Renamed: 12, OtherSkipped: 1, Moved: 3}
	suspect := result
	suspect.Report = scan.Report{Same: 300, OtherSkipped: 1, Lost: 200, Suspect: true}

	for i := range 12 {
		suspect.Report.Problems = append(suspect.Report.Problems, scan.Problem{Path: fmt.Sprintf("shelf%d", i), Err: errStorage})
	}

	evil := result
	evil.Library.Name = "No\x1b[2Jvels"
	evil.Report.Problems = []scan.Problem{{Path: "caf\xe9\n", Err: errors.New("bad\tnews")}}
	places := ""

	for i := range 10 {
		places += fmt.Sprintf("    shelf%d: input/output error\n", i)
	}

	for name, row := range map[string]struct {
		result library.Result
		header bool
		want   string
	}{
		"nothing": {result, true, "Novels\n  folder /library/Novels\n  0 files: 0 new, 0 changed, 0 the same\n"},
		"full": {full, false, `  folder /library/Novels
  500 files: 3 new, 1 changed, 496 the same
  left out: 2 text files, 5 files of the other kind, 14 other files
  3 files were not found. If the next scan does not find them either, they are missing
  4 files are missing now. Their books and reading places stay
  2 files were not found again. The last scan was less than 10 minutes ago, so this does not count yet
`},
		"renamed": {renamed, false, `  folder /library/Novels
  513 files: 1 new, 0 changed, 500 the same, 12 renamed
  left out: 1 other files
  3 files are in another folder of the library now. Their books went with them
`},
		"suspect": {suspect, false, `  folder /library/Novels
  300 files: 0 new, 0 changed, 300 the same
  left out: 1 other files
  SUSPECT: 200 known files were not found. Nothing was marked. Check the folder first
  If they are really gone: almagest scan novels/disk --accept 200
  places that could not be seen: 12
` + places + "    and 2 more\n"},
		"evil": {evil, true, `"No\x1b[2Jvels"
  folder /library/Novels
  0 files: 0 new, 0 changed, 0 the same
  places that could not be seen: 1
    "caf\xe9\n": "bad\tnews"
`},
		"not connected": {failed(fmt.Errorf("list: %w", source.ErrNotMounted)), false, "  folder /library/Novels\n  NOT CONNECTED: list: storage is not connected. Nothing was marked\n"},
		"closed":        {failed(mountio.ErrUnreachable), false, "  folder /library/Novels\n  NOT REACHABLE: the storage is not reachable. Nothing was marked\n"},
		"stalled":       {failed(mountio.ErrStalled), false, "  folder /library/Novels\n  NOT REACHABLE: the storage gave no answer in time. Nothing was marked\n"},
		"no folder":     {failed(scan.ErrNoFolder), false, "  folder /library/Novels\n  NOT REACHABLE: the library folder is not there. Nothing was marked\n"},
		"other":         {failed(errStorage), false, "  folder /library/Novels\n  FAILED: input/output error. Nothing was marked\n"},
	} {
		var out bytes.Buffer
		library.WriteResult(&out, row.result, row.header)

		if out.String() != row.want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, out.String(), row.want)
		}
	}

	var out bytes.Buffer
	library.WriteFiles(&out, []store.File{{Path: "a/Émile.epub", Presence: "PRESENT"}, {Path: "gone.epub", Presence: "ABSENT_ONCE"}, {Path: "b\x07.epub", Presence: "PRESENT"},
		{Path: "caf\xe9.epub", Presence: "PRESENT"}})
	storeWant(t, out.String(), "    a/Émile.epub\n    \"b\\a.epub\"\n    \"caf\\xe9.epub\"\n")
}

// timetableTest runs a timetable inside a bubble with a pretend clock, which starts at midnight UTC on 1 January 2000.
type timetableTest struct {
	*libraryTest
	log  *lockedBuffer
	stop func()
}

// lockedBuffer can be written and read by two goroutines.
type lockedBuffer struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.String()
}

func startTimetable(t *testing.T, dataDir string, cfg config.Config) *timetableTest {
	t.Helper()
	tt := &timetableTest{libraryTest: newLibraryTest(t, dataDir, cfg), log: &lockedBuffer{}}
	tt.start(t)
	return tt
}

func (tt *timetableTest) start(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)
		tt.service.RunTimetable(ctx, slog.New(slog.NewTextHandler(tt.log, nil)))
	}()

	tt.stop = func() {
		cancel()
		<-done
	}

	synctest.Wait()
}

// scans gives the hours and minutes at which a folder was scanned, oldest first.
func (tt *timetableTest) scans(t *testing.T, id string) string {
	t.Helper()
	synctest.Wait()
	runs, err := tt.c.Runs(t.Context(), id, 100)
	storeOK(t, err)
	var times []string

	for _, run := range slices.Backward(runs) {
		times = append(times, run.StartedAt.Format("2 15:04"))
	}

	return strings.Join(times, ", ")
}

func TestTimetable(t *testing.T) {
	dir := testDir(t)
	// "daily 02:00" uses the clock of the computer. Everywhere in the world, this test must see the same times.
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })

	synctest.Test(t, func(t *testing.T) {
		cfg := twoLibraries()
		cfg.Scan = config.Schedule{Every: 6 * time.Hour}
		cfg.Storages["cloud"] = config.Storage{Profile: source.ProfileSlow, Scan: &config.Schedule{Daily: true, Hour: 2}}
		tt := startTimetable(t, dir, cfg)
		// A folder that was never scanned is due at once with "every", and at 2:00 with "daily".
		storeWant(t, tt.scans(t, "novels"), "1 00:00")
		storeWant(t, tt.scans(t, "listening/one"), "")
		time.Sleep(26*time.Hour + time.Minute)
		storeWant(t, tt.scans(t, "novels"), "1 00:00, 1 06:00, 1 12:00, 1 18:00, 2 00:00")
		storeWant(t, tt.scans(t, "listening"), "1 00:00, 1 06:00, 1 12:00, 1 18:00, 2 00:00")
		storeWant(t, tt.scans(t, "listening/one"), "1 02:00, 2 02:00")
		storeWant(t, tt.scans(t, "listening/two"), "1 02:00, 2 02:00")

		// The server stops at 2:01 and starts again at 5:01. Nothing is scanned twice, and nothing earlier than planned.
		tt.stop()
		time.Sleep(3 * time.Hour)
		tt.start(t)
		storeWant(t, tt.scans(t, "novels"), "1 00:00, 1 06:00, 1 12:00, 1 18:00, 2 00:00")
		time.Sleep(time.Hour)
		storeWant(t, tt.scans(t, "novels"), "1 00:00, 1 06:00, 1 12:00, 1 18:00, 2 00:00, 2 06:00")
		storeWant(t, tt.scans(t, "listening/one"), "1 02:00, 2 02:00")

		// Off from 6:01 to 3:01 the next day. "every" catches up at once, and "daily" waits for the next night.
		tt.stop()
		time.Sleep(21 * time.Hour)
		tt.start(t)
		storeWant(t, strings.HasSuffix(tt.scans(t, "novels"), "2 06:00, 3 03:01"), true)
		storeWant(t, tt.scans(t, "listening/one"), "1 02:00, 2 02:00")
		tt.stop()

		if log := tt.log.String(); !strings.Contains(log, `msg="scan finished" folder=novels new=2 changed=0 same=0 lost=0 missing=0 problems=0 renamed=0 moved=0`) {
			t.Errorf("log = %s\nwant a line for the first scan", log)
		}

		// The first scan opens a.epub, which has nonsense in it, and a.txt. The later scans find nothing new, and the audiobooks wait.
		if log := tt.log.String(); strings.Count(log, `level=INFO msg="books opened" folder=novels opened=2 bad=1 later=0`) != 1 || strings.Count(log, "books opened") != 1 {
			t.Errorf("log = %s\nwant one line about opened books", log)
		}
	})
}

func TestTimetableOff(t *testing.T) {
	dir := testDir(t)

	synctest.Test(t, func(t *testing.T) {
		l := newLibraryTest(t, dir, twoLibraries())
		ctx, cancel := context.WithTimeout(t.Context(), 30*24*time.Hour)
		defer cancel()
		// Nothing has a time, so a month goes by without a scan. It keeps running, because a library with a time could be added.
		l.service.RunTimetable(ctx, slog.New(slog.DiscardHandler))
		storeWant(t, l.fakes["novels"].callCount("Probe", 0), 0)
	})
}

// TestTimetableNewLibrary adds a library while the timetable runs. It gets its own time, and the others keep theirs.
func TestTimetableNewLibrary(t *testing.T) {
	dir, root := testDir(t), testDir(t)
	storeOK(t, os.WriteFile(filepath.Join(root, "dune.epub"), []byte(goodBook), 0o644))

	synctest.Test(t, func(t *testing.T) {
		cfg := twoLibraries()
		cfg.Libraries = cfg.Libraries[:1]
		cfg.LibraryRoots = []string{root}
		cfg.Scan = config.Schedule{Every: 6 * time.Hour}
		l := newLibraryTest(t, dir, cfg)
		tt := &timetableTest{libraryTest: l, log: &lockedBuffer{}}
		tt.start(t)
		time.Sleep(2 * time.Hour)
		id, err := l.service.Add(t.Context(), "New", format.Ebook, root, false)
		storeOK(t, err)
		var folder string
		storeOK(t, l.db.QueryRow("SELECT id FROM sources WHERE library_id = ?", id).Scan(&folder))
		time.Sleep(time.Second)
		storeWant(t, tt.scans(t, "novels"), "1 00:00")
		storeWant(t, tt.scans(t, folder), "1 02:00")
		time.Sleep(6*time.Hour + time.Minute)
		storeWant(t, tt.scans(t, "novels"), "1 00:00, 1 06:00")
		storeWant(t, tt.scans(t, folder), "1 02:00, 1 08:00")
		// A removed library is not scanned any more, and a new name changes no time.
		storeOK(t, l.service.Remove(t.Context(), id))
		time.Sleep(12 * time.Hour)
		storeWant(t, tt.scans(t, "novels"), "1 00:00, 1 06:00, 1 12:00, 1 18:00")
		storeWant(t, tt.scans(t, folder), "1 02:00, 1 08:00")
		tt.stop()
	})
}

func TestTimetableOtherScan(t *testing.T) {
	dir := testDir(t)

	synctest.Test(t, func(t *testing.T) {
		cfg := twoLibraries()
		cfg.Libraries = cfg.Libraries[:1]
		cfg.Scan = config.Schedule{Every: 6 * time.Hour}
		l := newLibraryTest(t, dir, cfg)
		unlock, err := store.LockScans(t.Context(), dir)
		storeOK(t, err)
		tt := &timetableTest{libraryTest: l, log: &lockedBuffer{}}
		tt.start(t)
		time.Sleep(4 * time.Minute)
		storeOK(t, unlock())
		storeWant(t, tt.scans(t, "novels"), "")
		time.Sleep(90 * time.Second)
		storeWant(t, tt.scans(t, "novels"), "1 00:05")
		tt.stop()

		if log := tt.log.String(); strings.Count(log, `msg="scan postponed" folder=novels`) != 1 {
			t.Errorf("log = %s\nwant one line about the postponed scan", log)
		}
	})
}

// TestTimetableHangingStorage: a planned scan hangs in a dead mount. The web server still answers, and the program can stop.
func TestTimetableHangingStorage(t *testing.T) {
	dir := testDir(t)

	synctest.Test(t, func(t *testing.T) {
		cfg := twoLibraries()
		cfg.Libraries = cfg.Libraries[1:]
		cfg.Scan = config.Schedule{Every: 24 * time.Hour}
		l := newLibraryTest(t, dir, cfg)
		release := make(chan struct{})

		for _, fake := range l.fakes {
			fake.setPlan("Probe", 0, fakePlan{hang: release})
		}

		tt := &timetableTest{libraryTest: l, log: &lockedBuffer{}}
		tt.start(t)
		storeWant(t, l.fakes["listening"].callCount("Probe", 0), 1)
		mux := http.NewServeMux()
		mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
			// Like the real one, this asks the database that the scan uses too.
			if _, err := l.c.Libraries(r.Context()); err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
			}
		})
		begin := time.Now()
		answer := httptest.NewRecorder()
		mux.ServeHTTP(answer, httptest.NewRequest("GET", "/readyz", nil))
		storeWant(t, answer.Code, http.StatusOK)
		tt.stop()

		if took := time.Since(begin); took != 0 {
			t.Errorf("the answer and the stop took %s of pretend time, want none", took)
		}

		// A stop is not worth a line in the log.
		if log := tt.log.String(); strings.Contains(log, "scan failed") {
			t.Errorf("log = %s, want nothing about the stop", log)
		}

		close(release)
	})
}

func TestTimetableLog(t *testing.T) {
	dir := testDir(t)

	synctest.Test(t, func(t *testing.T) {
		cfg := twoLibraries()
		cfg.Libraries = cfg.Libraries[:1]
		cfg.Scan = config.Schedule{Every: time.Hour}
		tt := startTimetable(t, dir, cfg)
		novels := tt.fakes["novels"]
		novels.change(func() { novels.empty = true })
		time.Sleep(time.Hour + time.Minute)
		novels.change(func() { novels.unreachable = true })
		time.Sleep(time.Hour)
		tt.stop()
		log := tt.log.String()

		for _, want := range []string{`level=WARN msg="scan needs a look" folder=novels lost=2`, `level=WARN msg="scan failed" folder=novels error="the library folder is not there"`} {
			if !strings.Contains(log, want) {
				t.Errorf("log = %s\nwant %s", log, want)
			}
		}
	})
}

// TestLibraryFolderPath keeps the path of the settings in the database, where people can see it.
func TestLibraryFolderPath(t *testing.T) {
	l := newLibraryTest(t, testDir(t), twoLibraries())
	sources, err := l.c.Sources(t.Context(), "listening")
	storeOK(t, err)
	var names []string

	for _, s := range sources {
		names = append(names, s.ID+" "+filepath.ToSlash(s.DisplayName))
	}

	storeWant(t, names, []string{"listening /a", "listening/one /c/1", "listening/two /c/2"})
}
