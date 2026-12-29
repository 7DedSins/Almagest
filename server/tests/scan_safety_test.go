package tests

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

var scanEbooks = scan.Options{Kind: format.Ebook}

// hookSource calls before with the folder name right before each listing. A test can then break something at an exact place.
type hookSource struct {
	source.Source
	before func(dir string)
}

func (h hookSource) List(ctx context.Context, dir string, page func([]source.Entry) error) error {
	h.before(dir)
	return h.Source.List(ctx, dir, page)
}

// scanShelves makes the folders a, b, c and d with one book each and scans them once.
func scanShelves(t *testing.T) (*store.Catalog, *fakeSource, []store.File) {
	t.Helper()
	c, f := scanSetup(t, format.Ebook)

	for _, dir := range []string{"a", "b", "c", "d"} {
		f.write(dir+"/book.epub", dir, sourceStamp)
	}

	report, err := scan.Run(t.Context(), c, f, scanEbooks)
	storeOK(t, err)
	report.StartedAt = time.Time{}
	storeWant(t, report, scan.Report{Folders: 5, New: 4, Complete: true})
	f.listed = nil
	return c, f, storeFiles(t, c, "memory")
}

// wantStopped checks a scan that ended in folder "b": "a" was seen again, and nothing else in the catalog changed.
func wantStopped(t *testing.T, c *store.Catalog, before []store.File, report scan.Report, problems int) {
	t.Helper()

	if report.Complete || report.Folders != 2 || report.Same != 1 || report.New != 0 || report.Changed != 0 || len(report.Problems) != problems {
		t.Errorf("report = %+v, want 2 folders, 1 same file, %d problems and not complete", report, problems)
	}

	after := storeFiles(t, c, "memory")
	// "a/book.epub" is the only file that this scan saw.
	before[0].LastSeenAt = after[0].LastSeenAt
	storeWant(t, after, before)
}

func TestScanStopsWhenDoorCloses(t *testing.T) {
	c, f, before := scanShelves(t)
	limits := testLimits(1)
	limits.Failures = 1
	f.setFolder("b", fakePlan{err: errStorage, remaining: -1})
	// The failure in "b" closes the door. The next folder, "c", is refused and never reaches the storage.
	report, err := scan.Run(t.Context(), c, mustDoor(t, limits).Source(f), scanEbooks)

	if !errors.Is(err, mountio.ErrUnreachable) {
		t.Errorf("Run = %v, want ErrUnreachable", err)
	}

	storeWant(t, f.listedDirs(), []string{".", "a", "b"})
	wantStopped(t, c, before, report, 1)
}

func TestScanStopsWhenNotMounted(t *testing.T) {
	c, f, before := scanShelves(t)
	f.setFolder("b", fakePlan{err: source.ErrNotMounted, remaining: -1})
	report, err := scan.Run(t.Context(), c, f, scanEbooks)

	if !errors.Is(err, source.ErrNotMounted) {
		t.Errorf("Run = %v, want ErrNotMounted", err)
	}

	storeWant(t, f.listedDirs(), []string{".", "a", "b"})
	wantStopped(t, c, before, report, 0)
}

func TestScanStopsWhenCancelled(t *testing.T) {
	c, f, before := scanShelves(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	src := hookSource{f, func(dir string) {
		if dir == "b" {
			cancel()
		}
	}}
	report, err := scan.Run(ctx, c, src, scanEbooks)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v, want context.Canceled", err)
	}

	storeWant(t, f.listedDirs(), []string{".", "a", "b"})
	wantStopped(t, c, before, report, 0)
}

// TestScanHangingFolder uses a pretend clock. "b" gives no answer for 60 seconds, and the scan goes on with "c" and "d".
func TestScanHangingFolder(t *testing.T) {
	dir := t.TempDir()

	synctest.Test(t, func(t *testing.T) {
		db, c := storeTestDB(t, dir)
		defer db.Close()
		library, err := c.AddLibrary(t.Context(), "Library", format.Ebook)
		storeOK(t, err)
		storeTestSource(t, c, library.ID, "memory")
		f := newFakeSource()

		for _, dir := range []string{"a", "b", "c", "d"} {
			f.write(dir+"/book.epub", dir, sourceStamp)
		}

		release := make(chan struct{})
		defer close(release)
		f.setFolder("b", fakePlan{hang: release})
		started := time.Now()
		report, err := scan.Run(t.Context(), c, mustDoor(t, testLimits(1)).Source(f), scanEbooks)
		storeOK(t, err)

		if took := time.Since(started); took != 60*time.Second {
			t.Errorf("the scan took %s of pretend time, want 60 seconds", took)
		}

		if report.New != 3 || report.Folders != 4 || report.Complete || len(report.Problems) != 1 ||
			report.Problems[0].Path != "b" || !errors.Is(report.Problems[0].Err, mountio.ErrStalled) {
			t.Errorf("report = %+v, want 3 new files, 4 folders and ErrStalled for b", report)
		}
	})
}

// TestScanFolderBreaksOff checks that half a folder is never saved, not even the page that did arrive.
func TestScanFolderBreaksOff(t *testing.T) {
	c, f := scanSetup(t, format.Ebook)

	for i := range 5 {
		f.write(fmt.Sprintf("shelf/book-%d.epub", i), "x", sourceStamp)
	}

	_, err := scan.Run(t.Context(), c, f, scanEbooks)
	storeOK(t, err)
	before := storeFiles(t, c, "memory")
	f.write("shelf/book-0.epub", "changed", sourceStamp)
	f.write("shelf/new.epub", "x", sourceStamp)
	f.write("shelf/cover.jpg", "x", sourceStamp)
	f.setPlan("List", 2, fakePlan{err: errStorage, remaining: -1})
	report, err := scan.Run(t.Context(), c, f, scanEbooks)
	storeOK(t, err)
	report.StartedAt = time.Time{}
	storeWant(t, report, scan.Report{Folders: 1, Problems: []scan.Problem{{Path: "shelf", Err: errStorage}}})
	storeWant(t, storeFiles(t, c, "memory"), before)
}

func TestScanProbeFails(t *testing.T) {
	c, f, before := scanShelves(t)
	f.setPlan("Probe", 0, fakePlan{err: errStorage, remaining: -1})
	report, err := scan.Run(t.Context(), c, f, scanEbooks)

	if !errors.Is(err, errStorage) || report.Complete || len(f.listedDirs()) != 0 {
		t.Errorf("Run = %+v, %v after listing %v, want the storage error and no listing", report, err, f.listedDirs())
	}

	storeWant(t, storeFiles(t, c, "memory"), before)
}

// TestScanRealFolderPulledAway scans a real folder and renames it while the scan is inside.
func TestScanRealFolderPulledAway(t *testing.T) {
	c, _ := scanSetup(t, format.Ebook)
	root := filepath.Join(t.TempDir(), "library")

	for _, dir := range []string{"a", "b", "c"} {
		storeOK(t, os.MkdirAll(filepath.Join(root, dir), 0o755))
		storeOK(t, os.WriteFile(filepath.Join(root, dir, "book.epub"), []byte(dir), 0o644))
	}

	folder, err := source.NewFS("memory", root, source.ProfileSlow)
	storeOK(t, err)
	gate := mustDoor(t, mountio.LimitsFor(source.ProfileSlow)).Source(folder)
	report, err := scan.Run(t.Context(), c, gate, scanEbooks)
	storeOK(t, err)

	if report.New != 3 || report.Folders != 4 || !report.Complete {
		t.Fatalf("first report = %+v, want 3 new files in 4 folders and complete", report)
	}

	before := storeFiles(t, c, "memory")
	report, err = scan.Run(t.Context(), c, hookSource{gate, func(dir string) {
		if dir == "b" {
			storeOK(t, os.Rename(root, root+"-away"))
		}
	}}, scanEbooks)
	storeOK(t, err)

	if report.Complete || report.Same != 1 || len(report.Problems) != 2 || !errors.Is(report.Problems[0].Err, fs.ErrNotExist) {
		t.Errorf("report = %+v, want 1 same file, 2 folders that could not be seen and not complete", report)
	}

	after := storeFiles(t, c, "memory")
	before[0].LastSeenAt = after[0].LastSeenAt
	storeWant(t, after, before)

	if report, err = scan.Run(t.Context(), c, gate, scanEbooks); !errors.Is(err, scan.ErrNoFolder) || report.Complete {
		t.Errorf("Run without the folder = %+v, %v, want ErrNoFolder", report, err)
	}

	storeWant(t, storeFiles(t, c, "memory"), after)
}

func TestScanSavesWhatItSaw(t *testing.T) {
	c, f := scanSetup(t, format.Ebook)
	f.write("Herbert/Dune.PDF", "hello", sourceStamp)
	begin := time.Now().UTC().Truncate(time.Millisecond)
	report, err := scan.Run(t.Context(), c, f, scanEbooks)
	storeOK(t, err)
	row := storeFiles(t, c, "memory")[0]

	if row.Path != "Herbert/Dune.PDF" || row.Size != 5 || !row.ModTime.Equal(sourceStamp) || row.Tag != "v1" || row.Format != "PDF" || row.Presence != "PRESENT" {
		t.Errorf("saved file = %+v, want what the folder said", row)
	}

	// The next step finds files that were not seen by comparing these two times.
	if report.StartedAt.Before(begin) || row.LastSeenAt.Before(report.StartedAt) {
		t.Errorf("begin %s, StartedAt %s, LastSeenAt %s, want this order", begin, report.StartedAt, row.LastSeenAt)
	}
}

// namedSource is another source under the id that a test needs.
type namedSource struct {
	source.Source
	id string
}

func (n namedSource) ID() string { return n.id }

func TestScanKeepsReadingPlace(t *testing.T) {
	db := catalogDB(t)
	c := store.NewCatalog(db)
	f := newFakeSource()
	f.write("Dune.epub", "old", sourceStamp)
	src := namedSource{f, "s"}
	_, err := scan.Run(t.Context(), c, src, scanEbooks)
	storeOK(t, err)
	catalogBook(t, db, "dune")
	catalogEdition(t, db, "dune-epub", "dune", "EPUB")
	storeOK(t, c.LinkFile(t.Context(), "dune-epub", storeFiles(t, c, "s")[0].ID, 1))
	catalogExec(t, db, catalogInsertProgress, "ann", "dune-epub", "ORIGINAL", "{}", 0.25, 1)
	f.write("Dune.epub", "a new and longer file", sourceStamp)
	report, err := scan.Run(t.Context(), c, src, scanEbooks)
	storeOK(t, err)
	storeWant(t, report.Changed, 1)
	snapshotValue(t, db.QueryRow(`SELECT p.total_progression FROM progress p JOIN edition_files e ON e.edition_id = p.edition_id
		JOIN files f ON f.id = e.file_id WHERE f.path = 'Dune.epub' AND p.user_id = 'ann'`), 0.25)
}

func TestScanDefaultDepth(t *testing.T) {
	c, f := scanSetup(t, format.Ebook)
	// dir becomes "d/d/d/..." with 33 folders inside each other.
	dir := "d"

	for range 32 {
		dir += "/d"
	}

	f.write(dir+"/deep.epub", "x", sourceStamp)
	report, err := scan.Run(t.Context(), c, f, scanEbooks)
	storeOK(t, err)
	report.StartedAt = time.Time{}
	// The library folder and 32 more are listed.
	storeWant(t, report, scan.Report{Folders: 33, Problems: []scan.Problem{{Path: dir, Err: scan.ErrTooDeep}}})
}

// wideSource has count empty folders in the library folder.
type wideSource struct {
	*fakeSource
	count int
}

func (w wideSource) List(_ context.Context, dir string, page func([]source.Entry) error) error {
	if dir != "." {
		return nil
	}

	entries := make([]source.Entry, w.count)

	for i := range entries {
		entries[i] = source.Entry{Name: fmt.Sprintf("%06d", i), Dir: true}
	}

	return page(entries)
}

func TestScanDefaultFolderLimit(t *testing.T) {
	c, f := scanSetup(t, format.Ebook)

	// The library folder itself counts too.
	for count, want := range map[int]error{99_999: nil, 100_000: scan.ErrTooManyFolders} {
		report, err := scan.Run(t.Context(), c, wideSource{f, count}, scanEbooks)

		if !errors.Is(err, want) || report.Folders != 100_000 || report.Complete != (want == nil) {
			t.Errorf("%d folders: %d listed, complete %v, error %v, want 100000 and %v", count, report.Folders, report.Complete, err, want)
		}
	}
}

// TestScanNames has one row for each name and says what a scan does with it in the two kinds of library.
func TestScanNames(t *testing.T) {
	const book, text, kind, other, quiet, problem = "book", "text", "kind", "other", "quiet", "problem"
	broken := errors.New("broken link")
	db, c := storeTestDB(t, t.TempDir())
	defer db.Close()
	libraries := map[format.Kind]string{}

	for _, kind := range []format.Kind{format.Ebook, format.Audiobook} {
		library, err := c.AddLibrary(t.Context(), string(kind), kind)
		storeOK(t, err)
		libraries[kind] = library.ID
	}

	for _, row := range []struct {
		name             string // A name that ends with "/" is a folder with a book for both kinds of library inside.
		err              error
		ebook, audiobook string
	}{
		{"Dune.EPUB", nil, book, kind}, {"x.kepub.epub", nil, book, kind}, {"a.mp3", nil, kind, book},
		{"readme.txt", nil, text, kind}, {"notes.md", nil, text, kind}, {"index.html", nil, text, kind},
		{"cover.jpg", nil, other, other}, {"book.cbz", nil, other, other}, {"no ending", nil, other, other},
		{"._Dune.epub", nil, quiet, quiet}, {".hidden/", nil, quiet, quiet}, {".bad.epub", broken, quiet, quiet},
		{"@eaDir/", nil, quiet, quiet}, {"@EADIR/", nil, quiet, quiet}, {"#recycle/", nil, quiet, quiet}, {"#snapshot/", nil, quiet, quiet},
		{"$RECYCLE.BIN/", nil, quiet, quiet}, {"System Volume Information/", nil, quiet, quiet}, {"lost+found/", nil, quiet, quiet},
		{"lost+found", broken, quiet, quiet}, {"lost+found", nil, other, other},
		{"bad.epub", broken, problem, problem}, {"shelf/", nil, book, book},
	} {
		for libraryKind, wish := range map[format.Kind]string{format.Ebook: row.ebook, format.Audiobook: row.audiobook} {
			for _, textFiles := range []bool{false, true} {
				id := fmt.Sprintf("%s %s %v %v", row.name, libraryKind, row.err, textFiles)

				t.Run(id, func(t *testing.T) {
					// Each case has its own source in one database.
					storeTestSource(t, c, libraries[libraryKind], id)
					f := newFakeSource()
					want := scan.Report{Folders: 1, Complete: true}
					saved := row.name

					if dir, isFolder := cutSlash(row.name); isFolder {
						f.write(dir+"/x.epub", "x", sourceStamp)
						f.write(dir+"/x.mp3", "x", sourceStamp)
						saved = dir + map[format.Kind]string{format.Ebook: "/x.epub", format.Audiobook: "/x.mp3"}[libraryKind]

						if wish == book {
							want.Folders, want.KindSkipped = 2, 1
						}
					} else {
						f.nodes[row.name] = memoryNode{entry: source.Entry{Name: row.name, Err: row.err, Tag: "v1", ModTime: sourceStamp}}
					}

					var files []string

					switch {
					case wish == book || wish == text && textFiles:
						want.New = 1
						files = []string{saved}
					case wish == text:
						want.TextSkipped = 1
					case wish == kind:
						want.KindSkipped = 1
					case wish == other:
						want.OtherSkipped = 1
					case wish == problem:
						want.Problems = []scan.Problem{{Path: row.name, Err: row.err}}
						want.Complete = false
					}

					got, err := scan.Run(t.Context(), c, namedSource{f, id}, scan.Options{Kind: libraryKind, TextFiles: textFiles})
					storeOK(t, err)
					got.StartedAt = time.Time{}
					storeWant(t, got, want)
					var paths []string

					for _, file := range storeFiles(t, c, id) {
						paths = append(paths, file.Path)
					}

					if !slices.Equal(paths, files) {
						t.Errorf("saved %v, want %v", paths, files)
					}
				})
			}
		}
	}
}

// cutSlash gives "shelf" and true for "shelf/".
func cutSlash(name string) (string, bool) {
	if last := len(name) - 1; name[last] == '/' {
		return name[:last], true
	}

	return name, false
}
