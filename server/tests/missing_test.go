package tests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// missingTest is one source with its own files in the database of catalogDB. Several cases can share the database.
type missingTest struct {
	db   *sql.DB
	c    *store.Catalog
	fake *fakeSource
	id   string
}

// newMissing makes a source with these files and scans it once.
func newMissing(t *testing.T, db *sql.DB, id string, files ...string) *missingTest {
	t.Helper()
	m := &missingTest{db: db, c: store.NewCatalog(db), fake: newFakeSource(), id: id}
	storeTestSource(t, m.c, "l", id)

	for _, name := range files {
		m.fake.write(name, "x", sourceStamp)
	}

	report := m.run(t, scanEbooks)
	storeWant(t, report.New, len(files))
	return m
}

// numbered gives "f000.epub", "f001.epub" and so on.
func numbered(count int) []string {
	names := make([]string, count)

	for i := range names {
		names[i] = fmt.Sprintf("f%03d.epub", i)
	}

	return names
}

func (m *missingTest) source() namedSource {
	return namedSource{m.fake, m.id}
}

// run wants a scan without an error. StartedAt is taken out of the report, so that a test can compare the rest.
func (m *missingTest) run(t *testing.T, options scan.Options) scan.Report {
	t.Helper()
	// Scans within ten minutes count as one. Most tests want the next step.
	m.setLastScan(t, scan.RestTime+time.Second)
	report, err := scan.Run(t.Context(), m.c, m.source(), options)
	storeOK(t, err)
	report.StartedAt = time.Time{}
	return report
}

func (m *missingTest) remove(names ...string) {
	for _, name := range names {
		delete(m.fake.nodes, name)
	}
}

// wantPresence compares the state of the files. Names that are not in want must be PRESENT.
func (m *missingTest) wantPresence(t *testing.T, want map[string]string) {
	t.Helper()

	for _, file := range storeFiles(t, m.c, m.id) {
		wish := want[file.Path]

		if wish == "" {
			wish = "PRESENT"
		}

		if file.Presence != wish {
			t.Errorf("%s is %s, want %s", file.Path, file.Presence, wish)
		}
	}
}

func (m *missingTest) state(t *testing.T) store.Source {
	t.Helper()
	sources, err := m.c.Sources(t.Context(), "l")
	storeOK(t, err)

	for _, s := range sources {
		if s.ID == m.id {
			return s
		}
	}

	t.Fatalf("source %q is not in the catalog", m.id)
	return store.Source{}
}

func (m *missingTest) wantState(t *testing.T, state, detail string) {
	t.Helper()

	if got := m.state(t); got.State != state || got.StateDetail != detail {
		t.Errorf("source is %s %q, want %s %q", got.State, got.StateDetail, state, detail)
	}
}

func TestMissingBorders(t *testing.T) {
	db := catalogDB(t)

	for _, row := range []struct {
		count, lost int
		suspect     bool
	}{
		{100, 21, true}, {100, 20, false}, {100, 19, false}, {5, 4, false}, {6, 5, true}, {25, 5, false}, {24, 5, true},
	} {
		t.Run(fmt.Sprintf("%d of %d", row.lost, row.count), func(t *testing.T) {
			names := numbered(row.count)
			m := newMissing(t, db, t.Name(), names...)
			m.remove(names[:row.lost]...)
			want := scan.Report{Folders: 1, Same: row.count - row.lost, Lost: row.lost, Suspect: row.suspect, Complete: true}
			presence := map[string]string{}

			if !row.suspect {
				want.Absent = row.lost

				for _, name := range names[:row.lost] {
					presence[name] = "ABSENT_ONCE"
				}
			}

			storeWant(t, m.run(t, scanEbooks), want)
			m.wantPresence(t, presence)

			if row.suspect {
				m.wantState(t, "STALE", fmt.Sprintf("%d of %d known files were not found", row.lost, row.count))
			} else {
				m.wantState(t, "OK", "")
			}
		})
	}
}

// TestMissingOtherDisk puts another disk with as many books in the same place. The total number stays the same.
func TestMissingOtherDisk(t *testing.T) {
	names := numbered(100)
	m := newMissing(t, catalogDB(t), "disk", names...)
	m.remove(names...)

	for _, name := range names {
		m.fake.write("other-"+name, "x", sourceStamp)
	}

	storeWant(t, m.run(t, scanEbooks), scan.Report{Folders: 1, New: 100, Lost: 100, Suspect: true, Complete: true})
	m.wantPresence(t, nil)
	storeWant(t, len(storeFiles(t, m.c, "disk")), 200)
}

func TestMissingStepByStep(t *testing.T) {
	db := catalogDB(t)
	m := newMissing(t, db, "steps", "Dune.epub", "Emma.epub")
	file := storeFiles(t, m.c, "steps")[0]
	catalogBook(t, db, "dune")
	catalogEdition(t, db, "dune", "dune", "EPUB")
	storeOK(t, m.c.LinkFile(t.Context(), "dune", file.ID, 1))
	catalogExec(t, db, catalogInsertProgress, "ann", "dune", "ORIGINAL", "{}", 0.25, 1)
	// The clock of this file is far in the future. Only a scan that compares paths and not times sees that it is gone.
	catalogExec(t, db, "UPDATE files SET last_seen_at = '2099-01-01T00:00:00.000Z' WHERE id = ?", file.ID)
	m.remove("Dune.epub")
	base := scan.Report{Folders: 1, Same: 1, Complete: true}
	first, second, third := base, base, base
	first.Lost, first.Absent = 1, 1
	second.Lost, second.Missing = 1, 1

	for i, step := range []struct {
		want     scan.Report
		presence string
	}{{first, "ABSENT_ONCE"}, {second, "MISSING"}, {third, "MISSING"}} {
		t.Logf("scan %d without the file", i+1)
		storeWant(t, m.run(t, scanEbooks), step.want)
		m.wantPresence(t, map[string]string{"Dune.epub": step.presence})
	}

	storeWant(t, m.state(t).LastFileCount, 1)
	m.fake.write("Dune.epub", "x", sourceStamp)
	report := m.run(t, scanEbooks)
	storeWant(t, report.New, 0)
	m.wantPresence(t, nil)
	storeWant(t, storeFiles(t, m.c, "steps")[0].ID, file.ID)
	storeWant(t, m.state(t).LastFileCount, 2)
	snapshotValue(t, db.QueryRow("SELECT total_progression FROM progress WHERE user_id = 'ann' AND edition_id = 'dune'"), 0.25)
}

// TestMissingUnseenPlaces has one row for each reason why a scan cannot see a place. "shelf2" only looks as if it were in "shelf".
func TestMissingUnseenPlaces(t *testing.T) {
	db := catalogDB(t)
	broken := errors.New("broken link")

	for _, row := range []struct {
		name    string
		depth   int
		breakIt func(*fakeSource)
		problem scan.Problem
		lost    []string
	}{
		{"failed folder", 0, func(f *fakeSource) { f.setFolder("shelf", fakePlan{err: errStorage, remaining: -1}) },
			scan.Problem{Path: "shelf", Err: errStorage}, nil},
		{"folder is a bad link", 0, func(f *fakeSource) { f.nodes["shelf"] = memoryNode{entry: source.Entry{Name: "shelf", Err: broken}} },
			scan.Problem{Path: "shelf", Err: broken}, nil},
		{"file is a bad link", 0, func(f *fakeSource) {
			f.nodes["shelf/deep/y.epub"] = memoryNode{entry: source.Entry{Name: "y.epub", Err: broken}}
		}, scan.Problem{Path: "shelf/deep/y.epub", Err: broken}, []string{"shelf/x.epub"}},
		{"too deep", 1, func(*fakeSource) {}, scan.Problem{Path: "shelf/deep", Err: scan.ErrTooDeep}, []string{"shelf/x.epub"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			m := newMissing(t, db, t.Name(), "shelf/x.epub", "shelf/stay.epub", "shelf/deep/y.epub", "shelf2/x.epub", "shelf2/stay.epub", "stay.epub")
			m.remove("shelf/x.epub", "shelf/deep/y.epub", "shelf2/x.epub")
			row.breakIt(m.fake)
			lost := append([]string{"shelf2/x.epub"}, row.lost...)
			presence := map[string]string{}

			for _, name := range lost {
				presence[name] = "ABSENT_ONCE"
			}

			report := m.run(t, scan.Options{Kind: format.Ebook, MaxDepth: row.depth})

			if report.Lost != len(lost) || report.Absent != len(lost) || report.Missing != 0 || report.Suspect || report.Complete {
				t.Errorf("report = %+v, want %d lost and marked", report, len(lost))
			}

			storeWant(t, report.Problems, []scan.Problem{row.problem})
			m.wantPresence(t, presence)
			m.wantState(t, "DEGRADED", fmt.Sprintf("places that could not be seen: 1. The first is %s: %v", row.problem.Path, row.problem.Err))

			if got := m.state(t); got.LastGoodScanAt.IsZero() || got.LastFileCount != 6-len(lost) {
				t.Errorf("source = %+v, want a good scan with %d files", got, 6-len(lost))
			}
		})
	}
}

// TestMissingJudgesOnlyWhatItSaw: 100 files are out of sight, and 6 of the 10 others are gone. That is much, not 6 of 110.
func TestMissingJudgesOnlyWhatItSaw(t *testing.T) {
	db := catalogDB(t)

	for name, hide := range map[string]func(*missingTest){
		"folder fails": func(m *missingTest) { m.fake.setFolder("away", fakePlan{err: errStorage, remaining: -1}) },
		"folder emptied": func(m *missingTest) {
			for _, name := range numbered(100) {
				m.remove("away/" + name)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			names := numbered(10)

			for _, name := range numbered(100) {
				names = append(names, "away/"+name)
			}

			m := newMissing(t, db, t.Name(), names...)
			m.remove(names[:6]...)
			hide(m)
			report := m.run(t, scanEbooks)

			if !report.Suspect || report.Absent != 0 || report.Missing != 0 {
				t.Errorf("report = %+v, want suspect and nothing marked", report)
			}

			m.wantPresence(t, nil)

			if got := m.state(t).State; got != "STALE" {
				t.Errorf("state = %s, want STALE", got)
			}
		})
	}
}

// TestMissingOldLossesDoNotCount: 30 files are missing for a long time. 5 of the other 24 are too much, although 5 of 54 would not be.
func TestMissingOldLossesDoNotCount(t *testing.T) {
	names := numbered(54)
	m := newMissing(t, catalogDB(t), "old", names...)
	m.remove(names[:30]...)
	storeWant(t, m.run(t, scan.Options{Kind: format.Ebook, Accept: 30}).Missing, 30)
	m.remove(names[30:35]...)
	report := m.run(t, scanEbooks)

	if !report.Suspect || report.Lost != 5 || report.Absent != 0 {
		t.Errorf("report = %+v, want 5 lost and suspect", report)
	}

	m.wantState(t, "STALE", "5 of 24 known files were not found")
}

// TestMissingEmptiedAbove: the only known file is two folders down, and the upper folder is empty now.
func TestMissingEmptiedAbove(t *testing.T) {
	m := newMissing(t, catalogDB(t), "above", "shelf/deep/a.epub", "b.epub")
	m.remove("shelf/deep/a.epub", "shelf/deep")
	storeWant(t, m.run(t, scanEbooks), scan.Report{Folders: 1, Same: 1, Problems: []scan.Problem{{Path: "shelf", Err: scan.ErrEmptied}}, Lost: 1})
	m.wantPresence(t, nil)
}

// TestMissingTwoProblems: a yes to lost files does not hide the folders that could not be read.
func TestMissingTwoProblems(t *testing.T) {
	m := newMissing(t, catalogDB(t), "two", "a/x.epub", "b/x.epub", "c/x.epub", "d.epub")
	m.remove("a/x.epub")
	m.fake.setFolder("b", fakePlan{err: errStorage, remaining: -1})
	m.fake.setFolder("c", fakePlan{err: mountio.ErrStalled, remaining: -1})
	m.run(t, scanEbooks)
	m.wantState(t, "DEGRADED", "places that could not be seen: 3. The first is a: "+scan.ErrEmptied.Error())
	report := m.run(t, scan.Options{Kind: format.Ebook, Accept: 1})
	storeWant(t, report.Missing, 1)
	m.wantState(t, "DEGRADED", "places that could not be seen: 2. The first is b: "+errStorage.Error())
	m.wantPresence(t, map[string]string{"a/x.epub": "MISSING"})
}

func TestMissingEmptiedFolder(t *testing.T) {
	db := catalogDB(t)
	files := []string{"shelf/a.epub", "shelf/deep/b.epub", "c.epub", "d.epub"}

	for _, rest := range []string{"", "shelf/.DS_Store", "shelf/@eaDir/x.epub"} {
		t.Run("with "+rest, func(t *testing.T) {
			m := newMissing(t, db, t.Name(), files...)
			m.remove("shelf/a.epub", "shelf/deep/b.epub", "shelf/deep", "c.epub")

			if rest != "" {
				m.fake.write(rest, "x", sourceStamp)
			}

			emptied := []scan.Problem{{Path: "shelf", Err: scan.ErrEmptied}}
			storeWant(t, m.run(t, scanEbooks), scan.Report{Folders: 1, Same: 1, Problems: emptied, Lost: 3, Absent: 1})
			m.wantPresence(t, map[string]string{"c.epub": "ABSENT_ONCE"})
			m.wantState(t, "DEGRADED", "places that could not be seen: 1. The first is shelf: "+scan.ErrEmptied.Error())

			// The owner says that all three are really gone.
			accepted := m.run(t, scan.Options{Kind: format.Ebook, Accept: 3})
			storeWant(t, accepted, scan.Report{Folders: 1, Same: 1, Problems: emptied, Lost: 3, Missing: 3})
			m.wantPresence(t, map[string]string{"shelf/a.epub": "MISSING", "shelf/deep/b.epub": "MISSING", "c.epub": "MISSING"})
			m.wantState(t, "OK", "")

			// From now on the empty folder is an ordinary empty folder.
			storeWant(t, m.run(t, scanEbooks), scan.Report{Folders: 2, Same: 1, Complete: true})
		})
	}
}

func TestMissingEmptiedLibrary(t *testing.T) {
	db := catalogDB(t)

	// Two files are fewer than five. The empty library folder is suspect all the same.
	for _, count := range []int{2, 100} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			m := newMissing(t, db, t.Name(), numbered(count)...)
			m.fake.empty = true
			want := scan.Report{Problems: []scan.Problem{{Path: ".", Err: scan.ErrEmptied}}, Lost: count, Suspect: true}

			for range 3 {
				storeWant(t, m.run(t, scanEbooks), want)
				m.wantPresence(t, nil)
			}

			m.wantState(t, "STALE", fmt.Sprintf("%d of %d known files were not found", count, count))
			storeWant(t, m.state(t).LastFileCount, count)
		})
	}
}

func TestMissingAccept(t *testing.T) {
	names := numbered(10)
	m := newMissing(t, catalogDB(t), "accept", names...)
	m.remove(names[:8]...)

	// The yes was for 7 lost files. Now there are 8, so it does not count.
	storeWant(t, m.run(t, scan.Options{Kind: format.Ebook, Accept: 7}), scan.Report{Folders: 1, Same: 2, Lost: 8, Suspect: true, Complete: true})
	m.wantPresence(t, nil)

	if _, err := scan.Run(t.Context(), m.c, m.source(), scan.Options{Kind: format.Ebook, Accept: -1}); err == nil {
		t.Error("Accept -1 gave no error")
	}

	m.fake.unreachable = true

	if _, err := scan.Run(t.Context(), m.c, m.source(), scan.Options{Kind: format.Ebook, Accept: 100}); !errors.Is(err, scan.ErrNoFolder) {
		t.Errorf("Run without the folder = %v, want ErrNoFolder", err)
	}

	m.wantPresence(t, nil)
	m.fake.unreachable = false
	storeWant(t, m.run(t, scan.Options{Kind: format.Ebook, Accept: 8}), scan.Report{Folders: 1, Same: 2, Lost: 8, Missing: 8, Complete: true})
	presence := map[string]string{}

	for _, name := range names[:8] {
		presence[name] = "MISSING"
	}

	m.wantPresence(t, presence)
	m.wantState(t, "OK", "")
}

// TestMissingAcceptTooFew: 2 lost files are not suspect. A yes for only 1 changes nothing, and the usual two steps apply.
func TestMissingAcceptTooFew(t *testing.T) {
	names := numbered(20)
	m := newMissing(t, catalogDB(t), "few", names...)
	m.remove(names[:2]...)
	storeWant(t, m.run(t, scan.Options{Kind: format.Ebook, Accept: 1}), scan.Report{Folders: 1, Same: 18, Lost: 2, Absent: 2, Complete: true})
}

func TestMissingSkippedFilesStay(t *testing.T) {
	m := newMissing(t, catalogDB(t), "skipped", "book.epub")
	m.fake.write("story.txt", "x", sourceStamp)
	m.fake.write("song.mp3", "x", sourceStamp)
	m.fake.write("old.xyz", "x", sourceStamp)
	storeWant(t, m.run(t, scan.Options{Kind: format.Ebook, TextFiles: true}).New, 1)
	// Files that an older program or another setting listed. The scan does not want them, but they are on the disk.
	storeSave(t, m.c, "skipped", []store.FoundFile{{Path: "song.mp3", Tag: "x", Format: "MP3"}, {Path: "old.xyz", Tag: "x", Format: "EPUB"}}, store.SaveResult{New: 2})
	storeWant(t, m.run(t, scanEbooks), scan.Report{Folders: 1, Same: 1, TextSkipped: 1, KindSkipped: 1, OtherSkipped: 1, Complete: true})
	m.wantPresence(t, nil)
}

// TestMissingSecondLook checks the question at the end: is the storage still there?
func TestMissingSecondLook(t *testing.T) {
	db := catalogDB(t)

	for name, plan := range map[string]fakePlan{"fails": {err: errStorage, remaining: -1}, "not mounted": {err: source.ErrNotMounted, remaining: -1}} {
		t.Run(name, func(t *testing.T) {
			m := newMissing(t, db, t.Name(), "a.epub", "b.epub")
			m.remove("a.epub")
			// The first plan is for the scan of newMissing. The second scan asks twice.
			m.fake.setSequence("Probe", fakePlan{}, fakePlan{}, plan)
			report, err := scan.Run(t.Context(), m.c, m.source(), scanEbooks)

			if !errors.Is(err, plan.err) || report.Absent != 0 || report.Complete {
				t.Errorf("Run = %+v, %v, want %v and nothing marked", report, err, plan.err)
			}

			m.wantPresence(t, nil)

			if got := m.state(t); got.State != "UNREACHABLE" || !strings.Contains(got.StateDetail, plan.err.Error()) {
				t.Errorf("source = %+v, want UNREACHABLE with the reason", got)
			}
		})
	}

	m := newMissing(t, db, "folder gone", "a.epub", "b.epub")
	m.remove("a.epub")
	src := hookSource{m.source(), func(string) { m.fake.unreachable = true }}

	if _, err := scan.Run(t.Context(), m.c, src, scanEbooks); !errors.Is(err, scan.ErrNoFolder) {
		t.Errorf("Run = %v, want ErrNoFolder", err)
	}

	m.wantPresence(t, nil)

	// With nothing lost there is nothing to ask. A slow storage is spared the work.
	m = newMissing(t, db, "nothing lost", "a.epub")
	storeWant(t, m.fake.callCount("Probe", 0), 1)
}

func TestMissingSourceState(t *testing.T) {
	db := catalogDB(t)
	begin := time.Now().UTC().Truncate(time.Millisecond)
	m := newMissing(t, db, "state", "a/x.epub", "b/x.epub", "c.epub")
	good := m.state(t)

	if good.State != "OK" || good.StateDetail != "" || good.LastFileCount != 3 || good.LastGoodScanAt.Before(begin) || time.Since(good.LastGoodScanAt) > time.Minute {
		t.Fatalf("source = %+v, want OK with 3 files and the time of the scan", good)
	}

	limits := testLimits(1)
	limits.Failures = 1
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	// Each row breaks something and says what the source must show then. The time and the number stay those of the last good scan.
	for _, row := range []struct {
		name    string
		ctx     context.Context
		src     source.Source
		plans   map[string]fakePlan
		probe   fakePlan
		options scan.Options
		err     error
		state   string
	}{
		{name: "probe fails", probe: fakePlan{err: errStorage, remaining: -1}, err: errStorage, state: "UNREACHABLE"},
		{name: "library folder fails", plans: map[string]fakePlan{".": {err: errStorage, remaining: -1}}, err: errStorage, state: "UNREACHABLE"},
		{name: "not mounted", plans: map[string]fakePlan{"a": {err: source.ErrNotMounted, remaining: -1}}, err: source.ErrNotMounted, state: "UNREACHABLE"},
		{name: "door closes", src: mustDoor(t, limits).Source(m.source()), plans: map[string]fakePlan{"a": {err: errStorage, remaining: -1}}, err: mountio.ErrUnreachable, state: "UNREACHABLE"},
		{name: "too many folders", options: scan.Options{Kind: format.Ebook, MaxFolders: 2}, err: scan.ErrTooManyFolders, state: "DEGRADED"},
		{name: "cancelled", ctx: ctx, src: hookSource{m.source(), func(string) { cancel() }}, err: context.Canceled, state: "OK"},
	} {
		t.Run(row.name, func(t *testing.T) {
			// Start from a good state each time.
			storeOK(t, m.c.FinishScan(t.Context(), "state", store.ScanEnd{State: "OK", Good: true, At: good.LastGoodScanAt}))
			clear(m.fake.folders)

			for dir, plan := range row.plans {
				m.fake.setFolder(dir, plan)
			}

			m.fake.setPlan("Probe", 0, row.probe)

			if row.ctx == nil {
				row.ctx = t.Context()
			}

			if row.src == nil {
				row.src = m.source()
			}

			if row.options.Kind == "" {
				row.options = scanEbooks
			}

			_, err := scan.Run(row.ctx, m.c, row.src, row.options)

			if !errors.Is(err, row.err) {
				t.Errorf("Run = %v, want %v", err, row.err)
			}

			got, want := m.state(t), good
			want.State = row.state

			if row.state != "OK" {
				want.StateDetail = err.Error()
			}

			storeWant(t, got, want)
			m.wantPresence(t, nil)
		})
	}
}

// TestMissingDatabaseFails lets the database refuse the second of three marks.
func TestMissingDatabaseFails(t *testing.T) {
	db := catalogDB(t)
	names := numbered(20)
	m := newMissing(t, db, "trigger", names...)
	m.remove(names[:3]...)
	catalogExec(t, db, `CREATE TRIGGER refuse BEFORE UPDATE OF presence ON files WHEN NEW.presence = 'ABSENT_ONCE' AND OLD.path = 'f001.epub'
		BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	before := m.state(t)
	report, err := scan.Run(t.Context(), m.c, m.source(), scanEbooks)

	if err == nil || !strings.Contains(err.Error(), "disk full") || report.Absent != 0 || report.Missing != 0 || report.Complete {
		t.Errorf("Run = %+v, %v, want the database error and nothing marked", report, err)
	}

	m.wantPresence(t, nil)
	storeWant(t, m.state(t), before)
}

func TestMissingUnknownSource(t *testing.T) {
	c := store.NewCatalog(catalogDB(t))
	f := newFakeSource()

	if _, err := scan.Run(t.Context(), c, namedSource{f, "nobody"}, scanEbooks); !errors.Is(err, store.ErrNotFound) || f.callCount("Probe", 0) != 0 {
		t.Errorf("Run = %v after %d questions, want ErrNotFound and no question", err, f.callCount("Probe", 0))
	}
}
