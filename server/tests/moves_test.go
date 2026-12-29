package tests

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"path"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/store"
)

func TestSaveHashValidatesAndSaves(t *testing.T) {
	db, c := storeTestDB(t, t.TempDir())
	defer db.Close()
	s := storeTestLibrary(t, c, format.Ebook)
	storeSave(t, c, s.ID, []store.FoundFile{{Path: "book.epub", Tag: "tag", Format: "EPUB"}}, store.SaveResult{New: 1})
	f := storeFiles(t, c, s.ID)[0]
	hash := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	id, err := c.SaveHash(t.Context(), f.ID, "tag", hash, "reader-hash")
	storeOK(t, err)
	storeWant(t, id, f.ID)
	got := storeFiles(t, c, s.ID)[0]
	f.SHA256, f.KOReaderHash = hash, "reader-hash"
	storeWant(t, got, f)

	for _, tc := range []struct {
		id, tag, hash string
		want          error
	}{
		{f.ID, "old-tag", hash, store.ErrChanged}, {"no-file", "tag", hash, store.ErrNotFound},
		{f.ID, "tag", hash[:63], nil}, {f.ID, "tag", "ABCDEF0123456789abcdef0123456789abcdef0123456789abcdef0123456789", nil},
	} {
		_, err := c.SaveHash(t.Context(), tc.id, tc.tag, tc.hash, "changed")

		if err == nil {
			t.Errorf("SaveHash(%q, %q) error = nil, want rejection", tc.id, tc.hash)
		}

		if tc.want != nil && !errors.Is(err, tc.want) {
			t.Errorf("SaveHash error = %v, want %v", err, tc.want)
		}

		storeWant(t, storeFiles(t, c, s.ID)[0], f)
	}
}

// moveTest is one case of a renamed file: "old" is gone, and "new" has just appeared with the same fingerprint.
type moveTest struct {
	db       *sql.DB
	c        *store.Catalog
	hash     string
	old, new store.File
}

// newMove makes a case in the database of catalogDB. name gives the case its own source and its own fingerprint.
func newMove(t *testing.T, db *sql.DB, name, oldPath, newPath string) *moveTest {
	t.Helper()
	sum := sha256.Sum256([]byte(name))
	m := &moveTest{db: db, c: store.NewCatalog(db), hash: hex.EncodeToString(sum[:])}
	storeTestSource(t, m.c, "l", name)
	m.old = m.add(t, name, oldPath)
	m.markGone(t, m.old)
	m.old.Presence = "MISSING"
	m.new = m.addUnread(t, name, newPath)
	return m
}

// addUnread saves a file whose fingerprint is not known yet.
func (m *moveTest) addUnread(t *testing.T, sourceID, name string) store.File {
	t.Helper()
	storeSave(t, m.c, sourceID, []store.FoundFile{{Path: name, Size: 5, ModTime: sourceStamp, Tag: "tag of " + name, Format: "MP3"}}, store.SaveResult{New: 1})
	return m.find(t, sourceID, name)
}

func (m *moveTest) add(t *testing.T, sourceID, name string) store.File {
	t.Helper()
	f := m.addUnread(t, sourceID, name)
	// Written with SQL, because SaveHash would already move an older file with this fingerprint.
	catalogExec(t, m.db, "UPDATE files SET sha256 = ?, koreader_hash = ? WHERE id = ?", m.hash, "reader "+name, f.ID)
	return m.find(t, sourceID, name)
}

func (m *moveTest) markGone(t *testing.T, f store.File) {
	t.Helper()
	storeOK(t, m.c.FinishScan(t.Context(), f.SourceID, store.ScanEnd{State: "OK", Good: true, At: sourceStamp, Missing: []string{f.ID}}))
}

// find gives the file at a path, or an empty File.
func (m *moveTest) find(t *testing.T, sourceID, name string) store.File {
	t.Helper()

	for _, f := range storeFiles(t, m.c, sourceID) {
		if f.Path == name {
			return f
		}
	}

	return store.File{}
}

// link puts a file into a new edition of a new book. Both get the id book.
func (m *moveTest) link(t *testing.T, book string, f store.File, position int) {
	t.Helper()
	catalogBook(t, m.db, book)
	catalogEdition(t, m.db, book, book, "MP3")
	storeOK(t, m.c.LinkFile(t.Context(), book, f.ID, position))
}

func (m *moveTest) save(t *testing.T) string {
	t.Helper()
	id, err := m.c.SaveHash(t.Context(), m.new.ID, m.new.Tag, m.hash, "")
	storeOK(t, err)
	return id
}

// wantMoved checks that only the old row is left, at the new path.
func (m *moveTest) wantMoved(t *testing.T) {
	t.Helper()
	storeWant(t, m.save(t), m.old.ID)
	want := m.old
	want.SourceID, want.Path, want.Tag, want.Presence, want.LastSeenAt = m.new.SourceID, m.new.Path, m.new.Tag, "PRESENT", m.new.LastSeenAt
	storeWant(t, m.find(t, m.new.SourceID, m.new.Path), want)
	storeWant(t, m.find(t, m.old.SourceID, m.old.Path), store.File{})
}

// wantStayed checks that both rows are as before, and that the new one has its fingerprint now.
func (m *moveTest) wantStayed(t *testing.T) {
	t.Helper()
	storeWant(t, m.save(t), m.new.ID)
	m.new.SHA256 = m.hash
	storeWant(t, m.find(t, m.new.SourceID, m.new.Path), m.new)
	storeWant(t, m.find(t, m.old.SourceID, m.old.Path), m.old)
}

func (m *moveTest) count(t *testing.T, want int, query string, args ...any) {
	t.Helper()
	var got int
	storeOK(t, m.db.QueryRow(query, args...).Scan(&got))

	if got != want {
		t.Errorf("%s %v = %d, want %d", query, args, got, want)
	}
}

func TestRenamedFileKeepsEverything(t *testing.T) {
	db := catalogDB(t)
	m := newMove(t, db, "renamed", "Dune/07.mp3", "Dune (1965)/07 The Desert.mp3")
	m.link(t, "dune", m.old, 7)
	catalogExec(t, db, "INSERT INTO chapters (file_id, position, title, start_seconds) VALUES (?, 1, 'The Desert', 0)", m.old.ID)
	catalogExec(t, db, "UPDATE files SET duration_seconds = 1800.5 WHERE id = ?", m.old.ID)
	catalogExec(t, db, catalogInsertProgress, "ann", "dune", "ORIGINAL", "{}", 0.25, 1)
	m.old.DurationSeconds = 1800.5
	m.wantMoved(t)
	m.count(t, 1, "SELECT COUNT(*) FROM edition_files WHERE file_id = ? AND edition_id = 'dune' AND position = 7", m.old.ID)
	m.count(t, 1, "SELECT COUNT(*) FROM chapters WHERE file_id = ?", m.old.ID)
	m.count(t, 1, "SELECT COUNT(*) FROM progress WHERE edition_id = 'dune' AND total_progression = 0.25")
}

func TestRenamedFileNewReaderHash(t *testing.T) {
	m := newMove(t, catalogDB(t), "reader", "old.mp3", "new.mp3")
	_, err := m.c.SaveHash(t.Context(), m.new.ID, m.new.Tag, m.hash, "newer")
	storeOK(t, err)
	storeWant(t, m.find(t, "reader", "new.mp3").KOReaderHash, "newer")
}

func TestRenamedFileAbsentOnce(t *testing.T) {
	db := catalogDB(t)
	m := newMove(t, db, "once", "old.mp3", "new.mp3")
	catalogExec(t, db, "UPDATE files SET presence = 'ABSENT_ONCE' WHERE id = ?", m.old.ID)
	m.wantMoved(t)
}

func TestCopyIsNotRenamed(t *testing.T) {
	db := catalogDB(t)
	m := newMove(t, db, "copy", "old.mp3", "new.mp3")
	catalogExec(t, db, "UPDATE files SET presence = 'PRESENT' WHERE id = ?", m.old.ID)
	m.old.Presence = "PRESENT"
	m.wantStayed(t)
}

func TestRenamedFileMustBePresent(t *testing.T) {
	db := catalogDB(t)
	m := newMove(t, db, "absent", "old.mp3", "new.mp3")
	catalogExec(t, db, "UPDATE files SET presence = 'ABSENT_ONCE' WHERE id = ?", m.new.ID)
	m.new.Presence = "ABSENT_ONCE"
	m.wantStayed(t)
}

// TestRenamedFileFreshBook: a scan made a new book for the renamed file. Nobody has used it, so it goes away.
func TestRenamedFileFreshBook(t *testing.T) {
	db := catalogDB(t)
	m := newMove(t, db, "fresh", "old.mp3", "new.mp3")
	m.link(t, "old", m.old, 1)
	m.link(t, "fresh", m.new, 1)
	m.wantMoved(t)
	m.count(t, 0, "SELECT COUNT(*) FROM editions WHERE id = 'fresh'")
	m.count(t, 0, "SELECT COUNT(*) FROM books WHERE id = 'fresh'")
	m.count(t, 1, "SELECT COUNT(*) FROM edition_files WHERE file_id = ? AND edition_id = 'old'", m.old.ID)
}

func TestRenamedFileBookWithSecondEdition(t *testing.T) {
	db := catalogDB(t)
	m := newMove(t, db, "second", "old.mp3", "new.mp3")
	m.link(t, "old", m.old, 1)
	m.link(t, "both", m.new, 1)
	catalogEdition(t, db, "both-pdf", "both", "PDF")
	m.wantMoved(t)
	m.count(t, 0, "SELECT COUNT(*) FROM editions WHERE id = 'both'")
	m.count(t, 1, "SELECT COUNT(*) FROM books b JOIN editions e ON e.book_id = b.id WHERE b.id = 'both' AND e.id = 'both-pdf'")
}

// TestRenamedFileUsedBook has one row for each sign that somebody already uses the new book.
func TestRenamedFileUsedBook(t *testing.T) {
	db := catalogDB(t)

	for name, use := range map[string]func(*moveTest, string){
		"reading place": func(m *moveTest, id string) {
			catalogExec(t, db, catalogInsertProgress, "ann", id, "ORIGINAL", "{}", 0.25, 1)
		},
		"status": func(m *moveTest, id string) {
			catalogExec(t, db, "INSERT INTO book_state (user_id, book_id, updated_at) VALUES ('ann', ?, ?)", id, catalogTime)
		},
		"edited": func(m *moveTest, id string) {
			catalogExec(t, db, "UPDATE books SET locked_fields = 'title' WHERE id = ?", id)
		},
		"hidden": func(m *moveTest, id string) {
			catalogExec(t, db, "UPDATE books SET hidden_at = ? WHERE id = ?", catalogTime, id)
		},
		"part of a larger audiobook": func(m *moveTest, id string) {
			storeOK(t, m.c.LinkFile(t.Context(), id, m.addUnread(t, m.new.SourceID, "part 2.mp3").ID, 2))
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMove(t, db, name, "old.mp3", "new.mp3")
			m.link(t, name+" old", m.old, 1)
			m.link(t, name, m.new, 1)
			use(m, name)
			m.wantStayed(t)
			m.count(t, 1, "SELECT COUNT(*) FROM edition_files WHERE file_id = ? AND edition_id = ?", m.new.ID, name)
			m.count(t, 1, "SELECT COUNT(*) FROM books WHERE id = ?", name)
		})
	}
}

// TestRenamedFileOldHadNoBook: nobody ever put the old file into a book, but the new one is in use. A reading place in an audiobook
// holds the id of the file, so the new row must be the one that stays.
func TestRenamedFileOldHadNoBook(t *testing.T) {
	db := catalogDB(t)
	m := newMove(t, db, "place", "old.mp3", "new.mp3")
	m.link(t, "used", m.new, 3)
	catalogExec(t, db, catalogInsertProgress, "ann", "used", "ORIGINAL", `{"href":"`+m.new.ID+`"}`, 0.25, 1)
	storeWant(t, m.save(t), m.new.ID)
	m.new.SHA256 = m.hash
	storeWant(t, m.find(t, "place", "new.mp3"), m.new)
	storeWant(t, m.find(t, "place", "old.mp3"), store.File{})
	m.count(t, 1, "SELECT COUNT(*) FROM edition_files WHERE file_id = ? AND edition_id = 'used' AND position = 3", m.new.ID)
}

func TestRenamedFileInSameEdition(t *testing.T) {
	db := catalogDB(t)
	m := newMove(t, db, "same", "old.mp3", "new.mp3")
	m.link(t, "one", m.old, 4)
	storeOK(t, m.c.LinkFile(t.Context(), "one", m.new.ID, 9))
	catalogExec(t, db, catalogInsertProgress, "ann", "one", "ORIGINAL", "{}", 0.25, 1)
	m.wantMoved(t)
	m.count(t, 1, "SELECT COUNT(*) FROM edition_files WHERE edition_id = 'one'")
	m.count(t, 1, "SELECT COUNT(*) FROM edition_files WHERE file_id = ? AND position = 4", m.old.ID)
}

// TestRenamedFilePlaceInNewPart: somebody stopped listening inside the new copy of a part. That place must keep pointing to a file.
func TestRenamedFilePlaceInNewPart(t *testing.T) {
	db := catalogDB(t)
	m := newMove(t, db, "inside", "old.mp3", "new.mp3")
	m.link(t, "one", m.old, 4)
	storeOK(t, m.c.LinkFile(t.Context(), "one", m.new.ID, 4))
	catalogExec(t, db, catalogInsertProgress, "ann", "one", "ORIGINAL", `{"href":"`+m.new.ID+`"}`, 0.25, 1)
	m.wantStayed(t)
}

func TestRenamedFileOtherPlaces(t *testing.T) {
	db := catalogDB(t)
	m := newMove(t, db, "disk", "old.mp3", "new.mp3")
	storeTestSource(t, m.c, "l", "nas")
	// The file moved from the disk to the NAS, which is in the same library.
	m.new = m.addUnread(t, "nas", "new.mp3")
	m.wantMoved(t)

	m = newMove(t, db, "novels", "old.mp3", "new.mp3")
	library, err := m.c.AddLibrary(t.Context(), "Other", format.Audiobook)
	storeOK(t, err)
	storeTestSource(t, m.c, library.ID, "elsewhere")
	m.new = m.addUnread(t, "elsewhere", "new.mp3")
	m.wantStayed(t)
}

// TestRenamedFilePicksBest: many silent parts of an audiobook have the same bytes. The name says which one was moved.
func TestRenamedFilePicksBest(t *testing.T) {
	db := catalogDB(t)

	for _, row := range []struct{ name, first, second, third, moved, want string }{
		// first and second are in the source of the new file, and third is in another one.
		{"same base name", "a/01.mp3", "a/02.mp3", "a/00.mp3", "b/02.mp3", "a/02.mp3"},
		{"base name before source", "a/01.mp3", "a/02.mp3", "z/03.mp3", "b/03.mp3", "z/03.mp3"},
		{"same source", "a/02.mp3", "a/03.mp3", "a/01.mp3", "b/09.mp3", "a/02.mp3"},
		{"smallest path", "c/1.mp3", "a/1.mp3", "b/1.mp3", "d/1.mp3", "a/1.mp3"},
	} {
		t.Run(row.name, func(t *testing.T) {
			m := newMove(t, db, row.name, row.first, row.moved)
			away := row.name + " nas"
			storeTestSource(t, m.c, "l", away)
			second := m.add(t, row.name, row.second)
			m.markGone(t, second)
			third := m.add(t, away, row.third)
			m.markGone(t, third)
			want := map[string]string{row.first: m.old.ID, row.second: second.ID, row.third: third.ID}[row.want]

			if got := m.save(t); got != want {
				t.Errorf("another row moved, want the one of %s (%s)", row.want, path.Base(row.moved))
			}
		})
	}
}
