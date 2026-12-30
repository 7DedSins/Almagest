package tests

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// bookText is a small EPUB without a title. Another number gives another content of the same size.
func bookText(number int) string {
	return smallBook("", fmt.Sprintf("%-300d", number))
}

// renameTest is a library with books that somebody reads: every book has a reading place and a status.
type renameTest struct {
	*readTest
	before map[string]string // What wantKept compares, by path.
}

const readerOfFiles = `SELECT f.path, f.id || ' ' || b.id || ' ' || e.id || ' ' || p.total_progression || ' ' || s.status
	FROM files f JOIN edition_files ef ON ef.file_id = f.id JOIN editions e ON e.id = ef.edition_id JOIN books b ON b.id = e.book_id
	JOIN progress p ON p.edition_id = e.id JOIN book_state s ON s.book_id = b.id`

func newRenameTest(t *testing.T, dir string, limits mountio.Limits, names ...string) *renameTest {
	t.Helper()
	r := &renameTest{readTest: newReadTest(t, dir, format.Ebook, limits)}
	catalogExec(t, r.db, "INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('ann', 'ann', 'hash', 'owner', ?)", catalogTime)

	for i, name := range names {
		r.fake.write(name, bookText(i), sourceStamp)
	}

	r.list(t)
	r.read(t)
	r.startReading(t)

	return r
}

// startReading gives every book that has none a reading place of its own.
func (r *renameTest) startReading(t *testing.T) {
	t.Helper()
	catalogExec(t, r.db, `INSERT INTO progress (user_id, edition_id, form, locator, total_progression, version, updated_at)
		SELECT 'ann', id, 'ORIGINAL', '{}', rowid / 1000.0, 1, ? FROM editions WHERE id NOT IN (SELECT edition_id FROM progress)`, catalogTime)
	catalogExec(t, r.db, "INSERT INTO book_state (user_id, book_id, status, updated_at) SELECT 'ann', id, 'READING', ? FROM books WHERE id NOT IN (SELECT book_id FROM book_state)", catalogTime)
	r.before = r.readers(t)
}

func (r *renameTest) readers(t *testing.T) map[string]string {
	t.Helper()
	rows, err := r.db.Query(readerOfFiles)
	storeOK(t, err)
	defer rows.Close()
	readers := map[string]string{}

	for rows.Next() {
		var name, line string
		storeOK(t, rows.Scan(&name, &line))
		readers[name] = line
	}

	storeOK(t, rows.Err())
	return readers
}

func (r *renameTest) read(t *testing.T) scan.ReadReport {
	t.Helper()
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)

	return report
}

func (r *renameTest) scan(t *testing.T) scan.Report {
	t.Helper()
	nextMillisecond()
	report, err := scan.Run(t.Context(), r.c, r.gate, scan.Options{Kind: format.Ebook})
	storeOK(t, err)

	return report
}

// nextMillisecond waits until the clock shows a later time than now. The catalog keeps milliseconds, and "appeared after the last scan" needs two
// different times. Two scans of a real library are never that close.
func nextMillisecond() {
	start := time.Now().Truncate(time.Millisecond)

	for !time.Now().Truncate(time.Millisecond).After(start) {
		time.Sleep(time.Millisecond)
	}
}

// rename gives a file another path. The storage gives it a new change tag, as a cloud drive may do.
func (r *renameTest) rename(from, to string) {
	nextMillisecond()
	content := r.fake.nodes[from].content
	delete(r.fake.nodes, from)
	r.fake.write(to, content, sourceStamp.Add(time.Hour))
}

// removeFolder deletes a folder with everything in it.
func (r *renameTest) removeFolder(dir string) {
	for name := range r.fake.nodes {
		if name == dir || strings.HasPrefix(name, dir+"/") {
			delete(r.fake.nodes, name)
		}
	}
}

// wantKept checks that every file at a new path has the row, the book and the reader of its old path, and that nothing else is there.
func (r *renameTest) wantKept(t *testing.T, newPath func(old string) string) {
	t.Helper()
	want := map[string]string{}

	for old, line := range r.before {
		want[newPath(old)] = line
	}

	storeWant(t, r.readers(t), want)
	snapshotValue(t, r.db.QueryRow("SELECT COUNT(*) FROM files WHERE presence = 'PRESENT'"), len(want))
	snapshotValue(t, r.db.QueryRow("SELECT (SELECT COUNT(*) FROM files) || ' ' || (SELECT COUNT(*) FROM books) || ' ' || (SELECT COUNT(*) FROM editions)"),
		fmt.Sprintf("%[1]d %[1]d %[1]d", len(want)))
}

// wantScan compares the numbers of a scan: new, changed, same, renamed, moved, lost.
func wantScan(t *testing.T, got scan.Report, numbers ...int) {
	t.Helper()

	if have := []int{got.New, got.Changed, got.Same, got.Renamed, got.Moved, got.Lost}; !slices.Equal(have, numbers) {
		t.Errorf("new, changed, same, renamed, moved, lost = %v, want %v\n%+v", have, numbers, got)
	}
}

func TestRenameOneFile(t *testing.T) {
	r := newRenameTest(t, testDir(t), slowDoor(), "Dune.epub", "Emma.epub", "Edited.epub", "z.epub")
	catalogExec(t, r.db, "UPDATE books SET title = 'My title', locked_fields = 'title' WHERE title = 'Edited'")
	r.rename("Dune.epub", "Herbert/Dune (1965).epub")
	r.rename("Edited.epub", "Other.epub")
	opened := r.fake.callCount("Open", 0)
	report := r.scan(t)
	wantScan(t, report, 0, 0, 2, 2, 0, 0)

	if report.Absent != 0 || report.Suspect || !report.Complete {
		t.Errorf("report = %+v, want a complete scan without lost files", report)
	}

	// The two new files were opened to compare them, and no other.
	storeWant(t, r.fake.callCount("Open", 0)-opened, 2)
	newPath := func(old string) string {
		switch old {
		case "Dune.epub":
			return "Herbert/Dune (1965).epub"
		case "Edited.epub":
			return "Other.epub"
		}

		return old
	}
	r.wantKept(t, newPath)
	wantRead(t, r.read(t), 2, 2, "", "")
	r.wantKept(t, newPath)
	snapshotValue(t, r.db.QueryRow("SELECT group_concat(title, '; ') FROM (SELECT title FROM books ORDER BY title)"), "Dune (1965); Emma; My title; z")

	// Everything is quiet again.
	wantScan(t, r.scan(t), 0, 0, 4, 0, 0, 0)
	wantRead(t, r.read(t), 0, 0, "", "")
	runs, err := r.c.Runs(t.Context(), "memory", 2)
	storeOK(t, err)
	storeWant(t, []int{runs[0].Seen, runs[1].Seen, runs[1].New}, []int{4, 4, 0})
}

// TestRenameFolder renames a folder with 200 of 210 books. Before this step, such a scan was "suspect".
func TestRenameFolder(t *testing.T) {
	var names []string

	for i := range 210 {
		dir := "old"

		if i >= 200 {
			dir = "stays"
		}

		names = append(names, fmt.Sprintf("%s/shelf%d/%03d.epub", dir, i%3, i))
	}

	r := newRenameTest(t, testDir(t), slowDoor(), names...)
	newPath := func(old string) string { return strings.Replace(old, "old/", "deep/new/", 1) }

	for _, name := range names[:200] {
		r.rename(name, newPath(name))
	}

	r.removeFolder("old")
	var steps []int
	report, err := scan.Run(t.Context(), r.c, r.gate, scan.Options{Kind: format.Ebook, Comparing: func(done, total int) {
		steps = append(steps, done)
		storeWant(t, total, 200)
	}})
	storeOK(t, err)
	wantScan(t, report, 0, 0, 10, 200, 0, 0)

	if report.Suspect || !report.Complete || len(steps) != 201 || steps[0] != 0 || steps[200] != 200 {
		t.Errorf("report = %+v\nsteps = %v, want a complete scan and steps from 0 to 200", report, steps)
	}

	storeWant(t, r.fake.callCount("Close", 0), r.fake.callCount("Open", 0))

	r.wantKept(t, newPath)
}

// TestRenameLeavesEmptyFolder moves the files out of a folder, and the empty folder stays. That looks like a cloud drive that is off, but the same
// content at other places proves that it is not.
func TestRenameLeavesEmptyFolder(t *testing.T) {
	r := newRenameTest(t, testDir(t), slowDoor(), "in/a.epub", "in/b.epub", "in/c.epub", "x.epub")

	for _, name := range []string{"a.epub", "b.epub", "c.epub"} {
		r.rename("in/"+name, "sorted/"+name)
	}

	report := r.scan(t)
	wantScan(t, report, 0, 0, 1, 3, 0, 0)

	if len(report.Problems) != 0 {
		t.Errorf("problems = %+v, want none, because every file of the empty folder was found", report.Problems)
	}

	r.wantKept(t, func(old string) string { return strings.Replace(old, "in/", "sorted/", 1) })

	// One of two files is found. The other one is still unknown, so the empty folder stays a problem.
	r = newRenameTest(t, testDir(t), slowDoor(), "in/a.epub", "in/b.epub", "x.epub")
	r.rename("in/a.epub", "a.epub")
	delete(r.fake.nodes, "in/b.epub")
	report = r.scan(t)
	wantScan(t, report, 0, 0, 1, 1, 0, 1)

	if len(report.Problems) != 1 || !errors.Is(report.Problems[0].Err, scan.ErrEmptied) || report.Absent != 0 {
		t.Errorf("report = %+v, want the problem of the empty folder and nothing marked", report)
	}
}

// TestRenameNoWrongMatch has new files that look a little like the lost one.
func TestRenameNoWrongMatch(t *testing.T) {
	large := strings.Repeat("0123456789abcdef", 20_000)

	for name, row := range map[string]struct {
		path, content string
		opened        int // Only a file of the same size and format is worth a question.
	}{
		"other content":     {"new.epub", "PK\x03\x04" + large[:len(large)-1] + "x", 1},
		"other start":       {"new.epub", "PK\x03\x04x" + large[1:], 1},
		"one byte more":     {"new.epub", "PK\x03\x04" + large + "x", 0},
		"another format":    {"new.pdf", "PK\x03\x04" + large, 0},
		"kepub is not epub": {"new.kepub.epub", "PK\x03\x04" + large, 0},
	} {
		r := newRenameTest(t, testDir(t), slowDoor(), "a.epub", "b.epub")
		r.fake.write("old.epub", "PK\x03\x04"+large, sourceStamp)
		r.list(t)
		r.read(t)
		r.startReading(t)
		delete(r.fake.nodes, "old.epub")
		r.fake.write(row.path, row.content, sourceStamp)
		opened := r.fake.callCount("Open", 0)
		report := r.scan(t)
		wantScan(t, report, 1, 0, 2, 0, 0, 1)

		if got := r.fake.callCount("Open", 0) - opened; got != row.opened {
			t.Errorf("%s: opened %d files, want %d", name, got, row.opened)
		}

		storeWant(t, fileAt(t, r.c, "memory", "old.epub").Presence, "ABSENT_ONCE")
		r.read(t)
		snapshotValue(t, r.db.QueryRow("SELECT COUNT(*) FROM books"), 4)
	}
}

// TestRenameCopies: a copy beside the old file is a book of its own. When the old file goes away later, it did not move to the copy, because the copy was
// there before. Its book stays where it is, with the reader.
func TestRenameCopies(t *testing.T) {
	r := newRenameTest(t, testDir(t), slowDoor(), "a.epub", "b.epub")
	r.fake.write("copy/a.epub", bookText(0), sourceStamp)
	wantScan(t, r.scan(t), 1, 0, 2, 0, 0, 0)
	r.read(t)
	r.scan(t)
	delete(r.fake.nodes, "a.epub")
	opened := r.fake.callCount("Open", 0)
	wantScan(t, r.scan(t), 0, 0, 2, 0, 0, 1)
	storeWant(t, r.fake.callCount("Open", 0), opened)
	storeWant(t, r.readers(t), r.before)
	snapshotValue(t, r.db.QueryRow("SELECT COUNT(*) FROM books"), 3)
}

// TestRenameUsedNewPlace: the new place was scanned first, and somebody already reads the new book. Two readers are never mixed.
func TestRenameUsedNewPlace(t *testing.T) {
	l, r := twoFolders(t)
	delete(l.fakes["one/disk"].nodes, "a.epub")
	l.fakes["two"].write("moved/a.epub", bookText(1), sourceStamp)
	scanOnly(t, l, "two")
	r.startReading(t)
	before := r.before
	storeWant(t, len(before), 4)
	report := scanOnly(t, l, "one/disk").Report
	wantScan(t, report, 0, 0, 1, 0, 0, 1)
	storeWant(t, r.readers(t), before)
	storeWant(t, fileAt(t, l.c, "one/disk", "a.epub").Presence, "ABSENT_ONCE")
}

// TestRenameEqualFiles renames a folder that holds the same content three times. Each file keeps its own reader, found by its name.
func TestRenameEqualFiles(t *testing.T) {
	r := newRenameTest(t, testDir(t), slowDoor())

	for _, name := range []string{"old/1.epub", "old/2.epub", "old/3.epub"} {
		r.fake.write(name, goodBook, sourceStamp)
	}

	r.list(t)
	r.read(t)
	r.startReading(t)

	for _, name := range []string{"1.epub", "2.epub", "3.epub"} {
		r.rename("old/"+name, "new/"+name)
	}

	r.removeFolder("old")
	wantScan(t, r.scan(t), 0, 0, 0, 3, 0, 0)
	r.wantKept(t, func(old string) string { return "new/" + path.Base(old) })
}

// TestRenameUnreadablePlace: the folder of the old file cannot be read. Nobody knows whether the file is gone, so the same content elsewhere is a copy.
func TestRenameUnreadablePlace(t *testing.T) {
	r := newRenameTest(t, testDir(t), slowDoor(), "closed/a.epub", "b.epub")
	r.fake.setFolder("closed", fakePlan{err: errStorage, remaining: -1})
	r.fake.write("a.epub", bookText(0), sourceStamp)
	opened := r.fake.callCount("Open", 0)
	report := r.scan(t)
	wantScan(t, report, 1, 0, 1, 0, 0, 0)
	storeWant(t, r.fake.callCount("Open", 0), opened)
	storeWant(t, fileAt(t, r.c, "memory", "closed/a.epub").Presence, "PRESENT")
}

// TestRenameOtherDisk puts another disk with other books in the same place. The brake from Phase 3 still works.
func TestRenameOtherDisk(t *testing.T) {
	var names []string

	for i := range 20 {
		names = append(names, fmt.Sprintf("%02d.epub", i))
	}

	r := newRenameTest(t, testDir(t), slowDoor(), names...)

	for i, name := range names {
		delete(r.fake.nodes, name)
		r.fake.write("other/"+name, bookText(1000+i), sourceStamp)
	}

	report := r.scan(t)
	wantScan(t, report, 20, 0, 0, 0, 0, 20)

	if !report.Suspect {
		t.Errorf("report = %+v, want a suspect scan", report)
	}

	storeWant(t, r.readers(t), r.before)
}

// twoFolders is a library with the sources "one/disk" and "two", as they are after the first scan. The first has a.epub and b.epub, and somebody reads both.
func twoFolders(t *testing.T) (*libraryTest, *renameTest) {
	t.Helper()
	cfg := threeFolders()
	cfg.Libraries = cfg.Libraries[:1]
	// With an own id, a folder can be scanned alone. "one" would mean the whole library.
	cfg.Libraries[0].Folders[0].ID = "one/disk"
	second := cfg.Libraries[0].Folders[0]
	second.ID, second.Path, second.Storage = "two", "/two", "two"
	cfg.Libraries[0].Folders = append(cfg.Libraries[0].Folders, second)
	l := newLibraryTest(t, testDir(t), cfg)
	r := &renameTest{readTest: &readTest{c: l.c, db: l.db}}
	catalogExec(t, r.db, "INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('ann', 'ann', 'hash', 'owner', ?)", catalogTime)

	for _, fake := range l.fakes {
		delete(fake.nodes, "a.epub")
	}

	l.fakes["one/disk"].write("a.epub", bookText(1), sourceStamp)
	l.fakes["one/disk"].write("b.epub", bookText(2), sourceStamp)
	l.fakes["two"].write("c.epub", bookText(3), sourceStamp)
	_, _, err := l.watched(t.Context())
	storeOK(t, err)
	r.startReading(t)

	return l, r
}

func scanOnly(t *testing.T, l *libraryTest, id string) library.Result {
	t.Helper()
	nextMillisecond()
	_, results, err := l.scanned(t, library.Request{ID: id})
	storeOK(t, err)

	return results[0]
}

// TestRenameToOtherFolder moves a book between two folders of one library, in both directions and with both ways to scan.
func TestRenameToOtherFolder(t *testing.T) {
	for name, scans := range map[string][]string{
		"all at once":         {""},
		"the old place first": {"one/disk", "two"},
		"the new place first": {"two", "one/disk"},
	} {
		t.Run(name, func(t *testing.T) {
			l, r := twoFolders(t)
			delete(l.fakes["one/disk"].nodes, "a.epub")
			l.fakes["two"].write("moved/a.epub", bookText(1), sourceStamp)
			nextMillisecond()

			for _, id := range scans {
				if id == "" {
					_, _, err := l.watched(t.Context())
					storeOK(t, err)
				} else if report := scanOnly(t, l, id).Report; name == "the new place first" && id == "one/disk" {
					// The new place is in the other folder, so this folder has only b.epub now.
					wantScan(t, report, 0, 0, 1, 0, 1, 0)
				}
			}

			r.wantKept(t, func(old string) string { return strings.Replace(old, "a.epub", "moved/a.epub", 1) })
			storeWant(t, fileAt(t, l.c, "two", "moved/a.epub").Presence, "PRESENT")
			storeWant(t, unreadPaths(t, l.c, "two", firstReaders, "", 10), []string{"moved/a.epub"}[:unreadAfter(name)])
		})
	}
}

// unreadAfter: when the old place is scanned last, the book moves without being opened again. The next scan of the new place corrects its title.
func unreadAfter(name string) int {
	if name == "the new place first" {
		return 1
	}

	return 0
}

// TestRenameOutageWithCopies: both folders hold the same books, and the storage of one of them goes off. The copies were
// there before, so no book may go to them.
func TestRenameOutageWithCopies(t *testing.T) {
	l, r := twoFolders(t)
	l.fakes["two"].write("copy/a.epub", bookText(1), sourceStamp)
	l.fakes["two"].write("copy/b.epub", bookText(2), sourceStamp)
	scanOnly(t, l, "two")
	readers := r.readers(t)
	storeWant(t, readers, r.before)
	l.fakes["one/disk"].empty = true
	// The copies are newer than the last look at the first drive. Still, a library folder without any file is never believed.
	result := scanOnly(t, l, "one/disk")

	if !result.Report.Suspect || result.Report.Moved != 0 {
		t.Errorf("report = %+v, want a suspect scan and nothing moved", result.Report)
	}

	storeWant(t, r.readers(t), readers)
	snapshotValue(t, r.db.QueryRow("SELECT COUNT(*) FROM books"), 5)

	// It comes back, and later half of its files are gone. That is not enough for "suspect", and still nothing wanders.
	l.fakes["one/disk"].empty = false
	scanOnly(t, l, "one/disk")
	delete(l.fakes["one/disk"].nodes, "a.epub")
	storeWant(t, scanOnly(t, l, "one/disk").Report.Moved, 0)
	storeWant(t, r.readers(t), readers)

	// The same with one folder inside: "shelf" is suddenly empty, and an old copy lies elsewhere in the same source.
	s := newRenameTest(t, testDir(t), slowDoor(), "shelf/a.epub", "b.epub")
	s.fake.write("copy.epub", bookText(0), sourceStamp)
	s.list(t)
	s.read(t)
	s.list(t)
	delete(s.fake.nodes, "shelf/a.epub")
	wantScan(t, s.scan(t), 0, 0, 2, 0, 0, 1)
	storeWant(t, s.readers(t), s.before)
}

// TestRenameOtherLibrary: the same content in another library is another book.
func TestRenameOtherLibrary(t *testing.T) {
	r := newRenameTest(t, testDir(t), slowDoor(), "a.epub", "b.epub")
	other, err := r.c.AddLibrary(t.Context(), "Other", format.Ebook)
	storeOK(t, err)
	storeTestSource(t, r.c, other.ID, "elsewhere")
	fake := newFakeSource()
	fake.write("a.epub", bookText(0), sourceStamp)
	src := namedSource{fake, "elsewhere"}
	delete(r.fake.nodes, "a.epub")
	r.scan(t)
	_, err = scan.Run(t.Context(), r.c, src, scan.Options{Kind: format.Ebook})
	storeOK(t, err)
	_, err = scan.Read(t.Context(), r.c, src, r.covers, nil)
	storeOK(t, err)
	wantScan(t, r.scan(t), 0, 0, 1, 0, 0, 1)
	storeWant(t, r.readers(t), r.before)
	snapshotValue(t, r.db.QueryRow("SELECT COUNT(*) FROM books"), 3)
}

// TestRenameFailsAnywhere lets the storage fail at the first question of the scan, at the second one and so on, once and for good. At the end, after
// the storage works again, every reader is at the new path, whatever happened.
func TestRenameFailsAnywhere(t *testing.T) {
	names := []string{"old/a.epub", "old/b.epub", "x.epub"}

	for _, op := range []string{"List", "Open", "ReadAt"} {
		for _, times := range []int{1, -1} {
			for at := range 4 {
				r := newRenameTest(t, testDir(t), slowDoor(), names...)
				r.rename("old/a.epub", "new/a.epub")
				r.rename("old/b.epub", "new/b.epub")
				r.removeFolder("old")
				// The sequence counts from the first call of the source, so the calls from the setup come first.
				plans := append(make([]fakePlan, r.fake.callCount(op, 0)+at), fakePlan{err: errStorage, remaining: times})

				if times > 0 {
					plans = append(plans, fakePlan{})
				}

				r.fake.setSequence(op, plans...)
				_, scanErr := scan.Run(t.Context(), r.c, r.gate, scan.Options{Kind: format.Ebook})

				if scanErr == nil {
					_, scanErr = scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
				}

				// Nothing of a reader is lost or there twice in the meantime.
				if got := len(r.readers(t)); got != 3 {
					t.Fatalf("%s %d times at %d: %d readers, want 3 (%v)", op, times, at, got, scanErr)
				}

				r.fake.setSequence(op, fakePlan{})
				r.gate = mustDoor(t, slowDoor()).Source(r.fake)
				r.scan(t)
				r.read(t)
				r.scan(t)
				r.wantKept(t, func(old string) string { return strings.Replace(old, "old/", "new/", 1) })
			}
		}
	}
}

// TestRenameStopAnywhere stops the scan while files are compared. What was found is saved, and the next scan finds the rest.
func TestRenameStopAnywhere(t *testing.T) {
	for stop := range 4 {
		r := newRenameTest(t, testDir(t), slowDoor(), "old/a.epub", "old/b.epub", "old/c.epub", "x.epub")

		for _, name := range []string{"a.epub", "b.epub", "c.epub"} {
			r.rename("old/"+name, "new/"+name)
		}

		r.removeFolder("old")
		ctx, cancel := context.WithCancel(t.Context())
		_, err := scan.Run(ctx, r.c, r.gate, scan.Options{Kind: format.Ebook, Comparing: func(done, _ int) {
			if done == stop {
				cancel()
			}
		}})
		cancel()

		if !errors.Is(err, context.Canceled) {
			t.Errorf("stop at %d: error = %v, want context.Canceled", stop, err)
		}

		storeWant(t, len(r.readers(t)), 4)
		opened := r.fake.callCount("Open", 0)
		wantScan(t, r.scan(t), 0, 0, 1, 3, 0, 0)

		// The files that were compared before the stop are not opened once more.
		if got := r.fake.callCount("Open", 0) - opened; got != 3-stop {
			t.Errorf("stop at %d: the next scan opened %d files, want %d", stop, got, 3-stop)
		}

		r.wantKept(t, func(old string) string { return strings.Replace(old, "old/", "new/", 1) })
	}
}

// TestRenameSlowStorage: three files in a row take over 2 minutes. The scan ends and marks nothing.
func TestRenameSlowStorage(t *testing.T) {
	dir := testDir(t)

	synctest.Test(t, func(t *testing.T) {
		patient := slowDoor()
		patient.Stall, patient.Parallel, patient.Stuck = time.Hour, 10, 10
		var names []string

		for i := range 5 {
			names = append(names, fmt.Sprintf("old/%d.epub", i))
		}

		r := newRenameTest(t, dir, patient, names...)

		for _, name := range names {
			r.rename(name, "new/"+path.Base(name))
		}

		r.removeFolder("old")
		r.fake.setPlan("Open", 0, fakePlan{wait: 3 * time.Minute})
		opened := r.fake.callCount("Open", 0)
		_, err := scan.Run(t.Context(), r.c, r.gate, scan.Options{Kind: format.Ebook})

		if !errors.Is(err, scan.ErrSlowStorage) || r.fake.callCount("Open", 0)-opened != 3 {
			t.Errorf("error = %v after %d files, want ErrSlowStorage after 3", err, r.fake.callCount("Open", 0)-opened)
		}

		storeWant(t, r.readers(t), r.before)
		s, err := r.c.Source(t.Context(), "memory")
		storeOK(t, err)
		storeWant(t, s.State, "UNREACHABLE")
		time.Sleep(time.Hour)
	})
}

// TestRenameStorageGoesAway: the storage breaks while files are compared. After three failures the door is closed, the scan ends and marks nothing.
func TestRenameStorageGoesAway(t *testing.T) {
	var names []string

	for i := range 10 {
		names = append(names, fmt.Sprintf("old/%d.epub", i))
	}

	r := newRenameTest(t, testDir(t), slowDoor(), names...)

	for _, name := range names {
		r.rename(name, "new/"+path.Base(name))
	}

	r.removeFolder("old")
	r.fake.setPlan("Open", 0, fakePlan{err: errStorage, remaining: -1})
	opened := r.fake.callCount("Open", 0)
	_, err := scan.Run(t.Context(), r.c, r.gate, scan.Options{Kind: format.Ebook})

	if !errors.Is(err, mountio.ErrUnreachable) || r.fake.callCount("Open", 0)-opened != 3 {
		t.Errorf("error = %v after %d files, want ErrUnreachable after 3", err, r.fake.callCount("Open", 0)-opened)
	}

	storeWant(t, r.readers(t), r.before)
	snapshotValue(t, r.db.QueryRow("SELECT COUNT(*) FROM files WHERE presence <> 'PRESENT'"), 0)
}

// TestRenameKeepsOtherProblems: a file is found at its new place, and another folder cannot be read. That problem has nothing to do with it and stays.
func TestRenameKeepsOtherProblems(t *testing.T) {
	r := newRenameTest(t, testDir(t), slowDoor(), "a.epub", "closed/b.epub", "x.epub")
	r.rename("a.epub", "c.epub")
	r.fake.setFolder("closed", fakePlan{err: errStorage, remaining: -1})
	r.fake.mkdir("never known")
	r.fake.setFolder("never known", fakePlan{err: errStorage, remaining: -1})
	report := r.scan(t)
	wantScan(t, report, 0, 0, 1, 1, 0, 0)
	storeWant(t, problemPaths(report.Problems), "closed never known")
}

// TestRenameCostsNothing: without a lost file, and with a lost file but no new one of its size, a scan opens nothing.
func TestRenameCostsNothing(t *testing.T) {
	r := newRenameTest(t, testDir(t), slowDoor(), "a.epub", "b.epub", "c.epub")
	opened := r.fake.callCount("Open", 0)
	r.fake.write("new.epub", bookText(9), sourceStamp)
	wantScan(t, r.scan(t), 1, 0, 3, 0, 0, 0)
	delete(r.fake.nodes, "a.epub")
	r.fake.write("longer.epub", bookText(9)+"!", sourceStamp)
	delete(r.fake.nodes, "new.epub")
	report, err := scan.Run(t.Context(), r.c, r.gate, scan.Options{Kind: format.Ebook, Comparing: func(int, int) { t.Error("progress without a file to compare") }})
	storeOK(t, err)
	wantScan(t, report, 1, 0, 2, 0, 0, 2)
	storeWant(t, r.fake.callCount("Open", 0), opened)
}

// TestReadTwoQuestions: a large book costs two questions, one for each end. The fingerprint is saved for good and for bad books.
func TestReadTwoQuestions(t *testing.T) {
	r := newReadTest(t, testDir(t), format.Ebook, slowDoor())
	r.fake.write("large.pdf", "%PDF-1.7"+strings.Repeat("x", 1_000_000), sourceStamp)
	r.fake.write("bad.epub", strings.Repeat("y", 1_000_000), sourceStamp)
	r.fake.write("empty.epub", "", sourceStamp)
	r.list(t)
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 3, 3, "bad.epub empty.epub", "")
	storeWant(t, r.fake.callCount("ReadAt", 0), 4)
	large, bad, empty := fileAt(t, r.c, "memory", "large.pdf"), fileAt(t, r.c, "memory", "bad.epub"), fileAt(t, r.c, "memory", "empty.epub")

	if len(large.QuickHash) != 64 || len(bad.QuickHash) != 64 || large.QuickHash == bad.QuickHash || empty.QuickHash != "" || large.ReadVersion != 4 {
		t.Errorf("fingerprints = %q, %q, %q, version %d", large.QuickHash, bad.QuickHash, empty.QuickHash, large.ReadVersion)
	}

	// Another content forgets the fingerprint until the file is opened again.
	r.fake.write("large.pdf", "%PDF-1.7", sourceStamp)
	r.list(t)
	changed := fileAt(t, r.c, "memory", "large.pdf")

	if changed.QuickHash != "" || changed.ReadVersion != 0 {
		t.Errorf("after a change the file still has %q and version %d", changed.QuickHash, changed.ReadVersion)
	}
}

// TestReadFindsMissingFile: a file was gone for weeks and is missing. When its content appears in another folder, its book is there again.
func TestReadFindsMissingFile(t *testing.T) {
	r := newRenameTest(t, testDir(t), slowDoor(), "a.epub", "b.epub")
	delete(r.fake.nodes, "a.epub")
	r.scan(t)
	catalogExec(t, r.db, "UPDATE files SET presence = 'MISSING' WHERE path = 'a.epub'")
	r.fake.write("back/a.epub", bookText(0), sourceStamp)
	wantScan(t, r.scan(t), 1, 0, 1, 0, 0, 0)
	r.read(t)
	r.wantKept(t, func(old string) string { return strings.Replace(old, "a.epub", "back/a.epub", 1) })
}

// TestFollowLostRules changes one thing after the other between a lost file and a file that appeared later. Only the first pair belongs together.
func TestFollowLostRules(t *testing.T) {
	db := catalogDB(t)
	c := store.NewCatalog(db)
	lost, appeared := store.File{ID: "lost", Path: "old.epub"}, store.File{ID: "new", Path: "new.epub"}
	reset := func() {
		catalogExec(t, db, "DELETE FROM files")
		catalogExec(t, db, "DELETE FROM books")

		for _, file := range []store.File{lost, appeared} {
			saveFound(t, c, "s", "tag", file.Path)
			catalogExec(t, db, "UPDATE files SET id = ?, quick_hash = 'same', first_seen_at = '2026-01-01T00:00:00.000Z', last_seen_at = '2026-01-02T00:00:00.000Z' WHERE path = ?", file.ID, file.Path)
			catalogBook(t, db, file.ID)
			catalogEdition(t, db, file.ID, file.ID, "EPUB")
			storeOK(t, c.LinkFile(t.Context(), file.ID, file.ID, 1))
		}

		catalogExec(t, db, "UPDATE files SET first_seen_at = '2026-01-03T00:00:00.000Z' WHERE id = ?", appeared.ID)
	}

	for _, row := range []struct {
		name, change string
		alsoLost     []string
		moved        bool
	}{
		{"it was renamed", "", nil, true},
		{"another file is lost too", "", []string{"other"}, true},
		{"the new one is lost too", "", []string{"other", appeared.ID}, false},
		{"the new one is gone again", "UPDATE files SET presence = 'ABSENT_ONCE' WHERE path = 'new.epub'", nil, false},
		{"seen at the same time", "UPDATE files SET first_seen_at = '2026-01-02T00:00:00.000Z' WHERE path = 'new.epub'", nil, false},
		{"another size", "UPDATE files SET size = 11 WHERE path = 'new.epub'", nil, false},
		{"another format", "UPDATE files SET format = 'KEPUB' WHERE path = 'new.epub'", nil, false},
		{"another fingerprint", "UPDATE files SET quick_hash = 'other' WHERE path = 'new.epub'", nil, false},
		{"no fingerprints", "UPDATE files SET quick_hash = NULL", nil, false},
		{"the lost one has no book", "DELETE FROM books WHERE id = (SELECT id FROM files WHERE path = 'old.epub')", nil, false},
		{"the owner edited the new book", "UPDATE books SET locked_fields = 'title' WHERE id = (SELECT id FROM files WHERE path = 'new.epub')", nil, false},
	} {
		reset()

		if row.change != "" {
			catalogExec(t, db, row.change)
		}

		var books int
		storeOK(t, db.QueryRow("SELECT COUNT(*) FROM books").Scan(&books))
		to, moved, err := c.FollowLost(t.Context(), lost.ID, row.alsoLost)
		storeOK(t, err)

		if moved != row.moved || moved != (to.ID == appeared.ID) || moved != (to.Path == "new.epub") {
			t.Errorf("%s: moved = %v to %+v, want %v", row.name, moved, to, row.moved)
		}

		if row.moved {
			books--
		}

		snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM books"), books)
	}
}

func TestFollowLostRefusals(t *testing.T) {
	_, c, s := contentSetup(t, "never opened.epub", "a.epub")
	lost := fileAt(t, c, s.ID, "never opened.epub")

	if _, moved, err := c.FollowLost(t.Context(), lost.ID, nil); moved || err != nil {
		t.Errorf("a file without a fingerprint: %v, %v, want no move and no error", moved, err)
	}

	if _, _, err := c.FollowLost(t.Context(), "nothing", nil); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an unknown file: %v, want ErrNotFound", err)
	}

	if err := c.SaveQuickHash(t.Context(), "nothing", "tag", "hash"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SaveQuickHash of an unknown file = %v, want ErrNotFound", err)
	}

	if err := c.SaveQuickHash(t.Context(), lost.ID, "old tag", "hash"); !errors.Is(err, store.ErrChanged) {
		t.Errorf("SaveQuickHash with an old tag = %v, want ErrChanged", err)
	}

	storeOK(t, c.SaveQuickHash(t.Context(), lost.ID, "tag", "hash"))
	saved := fileAt(t, c, s.ID, "never opened.epub")
	storeWant(t, []any{saved.QuickHash, saved.ReadVersion}, []any{"hash", 0})
}
