package tests

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"reflect"
	"slices"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// scanSetup gives an empty library of one kind, with one source called "memory".
func scanSetup(t *testing.T, kind format.Kind) (*store.Catalog, *fakeSource) {
	t.Helper()
	db, catalog := storeTestDB(t, t.TempDir())
	t.Cleanup(func() { db.Close() })
	library, err := catalog.AddLibrary(t.Context(), "Library", kind)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := catalog.AddSource(t.Context(), store.Source{ID: "memory", LibraryID: library.ID, Driver: "memory", DisplayName: "Memory"}); err != nil {
		t.Fatal(err)
	}

	return catalog, newFakeSource()
}

func scanRun(t *testing.T, c *store.Catalog, f *fakeSource, options scan.Options) (scan.Report, error) {
	t.Helper()
	return scan.Run(t.Context(), c, f, options)
}

func TestScanWalkSavesAllAndSecondScanIsSame(t *testing.T) {
	c, f := scanSetup(t, format.Ebook)
	wantPaths := make([]string, 0, 500)

	for i := range 25 {
		for j := range 20 {
			name := fmt.Sprintf("shelf%02d/sub%02d/book%02d.epub", i, j, j)
			f.write(name, "book", sourceStamp)
			wantPaths = append(wantPaths, name)
		}
	}

	first, err := scanRun(t, c, f, scan.Options{Kind: format.Ebook})

	if err != nil || first.New != 500 || first.Folders != 526 || first.Changed != 0 || first.Same != 0 || !first.Complete {
		t.Fatalf("first report = %+v, %v; want 500 new in 526 folders, complete", first, err)
	}

	before := storeFiles(t, c, "memory")
	gotPaths := make([]string, len(before))

	for i, row := range before {
		gotPaths[i] = row.Path
	}

	slices.Sort(wantPaths)

	if !slices.Equal(gotPaths, wantPaths) {
		t.Errorf("saved paths = %v, want %v", gotPaths, wantPaths)
	}

	second, err := scanRun(t, c, f, scan.Options{Kind: format.Ebook})

	if err != nil || second.New != 0 || second.Folders != 526 || second.Changed != 0 || second.Same != 500 || !second.Complete {
		t.Fatalf("second report = %+v, %v; want 500 same, complete", second, err)
	}

	after := storeFiles(t, c, "memory")

	for i := range before {
		before[i].LastSeenAt = after[i].LastSeenAt
	}

	if !reflect.DeepEqual(before, after) {
		t.Errorf("catalog rows changed beyond LastSeenAt: got %+v, want %+v", after, before)
	}

	if got := f.callCount("Open", 0); got != 0 {
		t.Errorf("Open calls = %d, want 0", got)
	}
}

func TestScanChangedAndAdded(t *testing.T) {
	c, f := scanSetup(t, format.Ebook)
	f.write("a.epub", "a", sourceStamp)
	f.write("b.epub", "b", sourceStamp)

	if _, err := scanRun(t, c, f, scan.Options{Kind: format.Ebook}); err != nil {
		t.Fatal(err)
	}

	f.write("a.epub", "changed", sourceStamp)
	f.write("c.epub", "c", sourceStamp)
	r, err := scanRun(t, c, f, scan.Options{Kind: format.Ebook})

	if err != nil || r.Changed != 1 || r.New != 1 || r.Same != 1 {
		t.Fatalf("report = %+v, %v; want Changed 1, New 1, Same 1", r, err)
	}
}

func TestScanSubfolderProblemsKeepOtherFiles(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
	}{{"error", errors.New("broken")}, {"missing", fs.ErrNotExist}, {"stalled", mountio.ErrStalled}} {
		t.Run(test.name, func(t *testing.T) {
			c, f := scanSetup(t, format.Ebook)

			for _, dir := range []string{"a", "b", "c"} {
				f.write(dir+"/book.epub", dir, sourceStamp)
			}

			f.setFolder("b", fakePlan{err: test.err, remaining: -1})
			r, err := scanRun(t, c, f, scan.Options{Kind: format.Ebook})

			if err != nil || r.Complete || len(r.Problems) != 1 || r.Problems[0].Path != "b" || !errors.Is(r.Problems[0].Err, test.err) {
				t.Fatalf("report = %+v, %v; want one b problem %v and nil Run error", r, err, test.err)
			}

			if got := len(storeFiles(t, c, "memory")); got != 2 {
				t.Errorf("saved rows = %d, want 2", got)
			}
		})
	}
}

func TestScanDepthFirstFolderOrder(t *testing.T) {
	c, f := scanSetup(t, format.Ebook)

	for _, dir := range []string{"z/k", "b/d", "b/a", "b", "z"} {
		f.mkdir(dir)
	}

	_, err := scanRun(t, c, f, scan.Options{Kind: format.Ebook})

	if err != nil {
		t.Fatal(err)
	}

	want := []string{".", "b", "b/a", "b/d", "z", "z/k"}

	if got := f.listedDirs(); !slices.Equal(got, want) {
		t.Errorf("listed dirs = %v, want depth first %v", got, want)
	}
}

func TestScanRootFailureAndUnknownSource(t *testing.T) {
	c, f := scanSetup(t, format.Ebook)
	f.unreachable = true
	r, err := scanRun(t, c, f, scan.Options{Kind: format.Ebook})

	if !errors.Is(err, scan.ErrNoFolder) || len(f.listedDirs()) != 0 || r.Complete {
		t.Errorf("unreachable = %+v, %v, listed %v; want ErrNoFolder and no list", r, err, f.listedDirs())
	}

	f.unreachable = false
	f.setFolder(".", fakePlan{err: fs.ErrNotExist, remaining: -1})
	r, err = scanRun(t, c, f, scan.Options{Kind: format.Ebook})

	if !errors.Is(err, fs.ErrNotExist) || len(storeFiles(t, c, "memory")) != 0 || r.Complete {
		t.Errorf("root failure = %+v, %v; want fs.ErrNotExist and no files", r, err)
	}

	stranger := newFakeSource()
	stranger.write("book.epub", "x", sourceStamp)
	_, err = scan.Run(t.Context(), c, namedSource{stranger, "nobody"}, scan.Options{Kind: format.Ebook})

	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown source error = %v, want store.ErrNotFound", err)
	}
}

func TestScanWrongKindDoesNotProbe(t *testing.T) {
	c, f := scanSetup(t, format.Ebook)
	_, err := scanRun(t, c, f, scan.Options{Kind: format.Kind("wrong")})

	if err == nil || f.callCount("Probe", 0) != 0 {
		t.Errorf("wrong kind error = %v, Probe calls = %d; want error before Probe", err, f.callCount("Probe", 0))
	}
}

func TestScanFoldersAtDepthLimit(t *testing.T) {
	c, f := scanSetup(t, format.Ebook)
	f.mkdir(path.Join("a", "b"))
	f.mkdir(path.Join("a", "b", "c"))
	r, err := scanRun(t, c, f, scan.Options{Kind: format.Ebook, MaxDepth: 2})

	if err != nil || !slices.Equal(f.listedDirs(), []string{".", "a", "a/b"}) || len(r.Problems) != 1 || r.Problems[0].Path != "a/b/c" || !errors.Is(r.Problems[0].Err, scan.ErrTooDeep) {
		t.Errorf("depth report = %+v, %v; dirs %v; want depth 2 visited and depth 3 problem", r, err, f.listedDirs())
	}
}
