package tests

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// coverTest is a source with books and pictures, and the folder for the covers.
type coverTest struct{ *readTest }

func newCoverTest(t *testing.T) *coverTest {
	t.Helper()
	return &coverTest{newReadTest(t, testDir(t), format.Ebook, slowDoor())}
}

// pictureNumber is a small picture that is different for each number, and pictureKey is the key of its cover.
func pictureNumber(t *testing.T, number int) string {
	t.Helper()
	return string(asPNG(t, sunset(40+number, 60)))
}

func (r *coverTest) key(t *testing.T, number int) string {
	t.Helper()
	return saveCover(t, r.covers, []byte(pictureNumber(t, number))).Key
}

// bookWith is an EPUB with this picture as its cover. "" stands for a book without one.
func bookWith(t *testing.T, title, picture string) string {
	t.Helper()

	if picture == "" {
		return epub(t, coverOPF("", "", ""))
	}

	return epub(t, strings.Replace(coverOPF("", item("c", "c.png", "image/png", `properties="cover-image"`), ""), "T</dc", title+"</dc", 1), zipPart{name: "OEBPS/c.png", data: picture})
}

func (r *coverTest) put(name, content string) { r.fake.write(name, content, sourceStamp) }

func (r *coverTest) drop(names ...string) {
	for _, name := range names {
		delete(r.fake.nodes, name)
	}
}

func (r *coverTest) move(from, to string) {
	node := r.fake.nodes[from]
	r.fake.mkdir(path.Dir(to))
	node.entry.Name = path.Base(to)
	r.fake.nodes[to] = node
	r.drop(from)
}

// scan does both halves and compares how many books were opened, and how many covers and images of folders were saved.
func (r *coverTest) scan(t *testing.T, opened, covers, folderCovers int) scan.ReadReport {
	t.Helper()
	nextMillisecond()
	r.list(t)
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)

	if report.Opened != opened || report.Covers != covers || report.FolderCovers != folderCovers {
		t.Errorf("opened %d, covers %d, images of folders %d, want %d, %d, %d", report.Opened, report.Covers, report.FolderCovers, opened, covers, folderCovers)
	}

	return report
}

// want compares the cover of each file: "BOOK " or "FOLDER " and the number of the picture, or "none".
func (r *coverTest) want(t *testing.T, want map[string]string) {
	t.Helper()
	names := make(map[string]int)

	for number := range 9 {
		names[r.key(t, number)] = number
	}

	for file, expected := range want {
		var from, key, palette, hash string
		var ratio float64
		storeOK(t, r.db.QueryRow(`SELECT COALESCE(b.cover_from, ''), COALESCE(b.cover_key, ''), COALESCE(b.cover_palette, ''), COALESCE(b.cover_thumbhash, ''), COALESCE(b.cover_ratio, 0)
			FROM books b JOIN editions e ON e.book_id = b.id JOIN edition_files ef ON ef.edition_id = e.id JOIN files f ON f.id = ef.file_id WHERE f.path = ?`, store.EncodePath(file)).Scan(&from, &key, &palette, &hash, &ratio))
		got := "none"

		if key != "" {
			got = fmt.Sprint(from, " ", names[key])

			if palette == "" || hash == "" || ratio == 0 {
				t.Errorf("%s: the cover has the colours %q, the preview %q and the ratio %f", file, palette, hash, ratio)
			}
		} else if from+palette+hash != "" || ratio != 0 {
			t.Errorf("%s: no cover, but %q, %q, %q and %f", file, from, palette, hash, ratio)
		}

		if got != expected {
			t.Errorf("%s has %q, want %q", file, got, expected)
		}
	}
}

func TestReadCovers(t *testing.T) {
	r := newCoverTest(t)
	r.put("a/own.epub", bookWith(t, "Own", pictureNumber(t, 1)))
	r.put("a/none.epub", bookWith(t, "", ""))
	r.put("a/plain.pdf", pagesPDF("8"))
	r.put("a/Cover.JPG", pictureNumber(t, 2))
	r.put("a/deep/none.epub", bookWith(t, "", ""))
	r.put("b/none.epub", bookWith(t, "", ""))
	r.put("none.epub", bookWith(t, "", ""))
	r.scan(t, 6, 1, 1)
	r.want(t, map[string]string{"a/own.epub": "BOOK 1", "a/none.epub": "FOLDER 2", "a/plain.pdf": "FOLDER 2", "a/deep/none.epub": "none", "b/none.epub": "none", "none.epub": "none"})

	// The catalog gives the cover to everybody who asks for the book.
	wantCover := store.Cover(saveCover(t, r.covers, []byte(pictureNumber(t, 1))))
	books, err := r.c.Books(t.Context(), r.libraryID(t), store.BookCursor{}, 10)
	storeOK(t, err)
	found := false

	for _, book := range books {
		if book.Title == "Own" {
			found = true
			storeWant(t, book.Cover, wantCover)
			one, err := r.c.Book(t.Context(), book.ID)
			storeOK(t, err)
			storeWant(t, one.Cover, wantCover)
		}
	}

	storeWant(t, found, true)

	// Nothing changed, so nothing is opened.
	before := r.fake.callCount("Open", 0)
	r.scan(t, 0, 0, 0)
	storeWant(t, r.fake.callCount("Open", 0), before)

	// Another picture in one folder, and a first one in the library folder and in b.
	r.put("a/Cover.JPG", pictureNumber(t, 3))
	r.put("cover.png", pictureNumber(t, 4))
	r.put("b/cover.webp", pictureNumber(t, 5))
	r.scan(t, 0, 0, 3)
	r.want(t, map[string]string{"a/own.epub": "BOOK 1", "a/none.epub": "FOLDER 3", "a/plain.pdf": "FOLDER 3", "a/deep/none.epub": "none", "b/none.epub": "FOLDER 5", "none.epub": "FOLDER 4"})

	// The book loses its own picture and takes the one of the folder. Another one gets its own.
	r.put("a/own.epub", bookWith(t, "Own", ""))
	r.put("a/none.epub", bookWith(t, "New", pictureNumber(t, 6)))
	r.scan(t, 2, 1, 0)
	r.want(t, map[string]string{"a/own.epub": "FOLDER 3", "a/none.epub": "BOOK 6"})

	// A damaged file says nothing about the book, so the old cover stays.
	r.put("a/none.epub", "PK\x03\x04 damaged")
	r.scan(t, 1, 0, 0)
	r.want(t, map[string]string{"a/none.epub": "BOOK 6"})

	// The pictures are gone.
	r.drop("a/Cover.JPG", "cover.png")
	r.scan(t, 0, 0, 0)
	r.want(t, map[string]string{"a/own.epub": "none", "a/plain.pdf": "none", "none.epub": "none", "a/none.epub": "BOOK 6", "b/none.epub": "FOLDER 5"})
}

func (r *readTest) libraryID(t *testing.T) string {
	t.Helper()
	var id string
	storeOK(t, r.db.QueryRow("SELECT library_id FROM sources WHERE id = 'memory'").Scan(&id))
	return id
}

// TestReadFolderCoverOnlyWhenNeeded: programs such as Calibre put a cover.jpg beside every book. When the books have their own covers, reading thousands
// of pictures from a cloud would be for nothing.
func TestReadFolderCoverOnlyWhenNeeded(t *testing.T) {
	r := newCoverTest(t)
	r.put("a/own.epub", bookWith(t, "Own", pictureNumber(t, 1)))
	r.put("a/cover.jpg", pictureNumber(t, 2))
	r.put("empty/cover.jpg", pictureNumber(t, 3))
	r.scan(t, 1, 1, 0)
	storeWant(t, r.fake.callCount("Open", 0), 1)

	// Later another book needs it.
	r.put("a/none.pdf", pagesPDF("8"))
	r.scan(t, 1, 0, 1)
	r.want(t, map[string]string{"a/none.pdf": "FOLDER 2", "a/own.epub": "BOOK 1"})
}

func TestReadFolderCoverNames(t *testing.T) {
	r := newCoverTest(t)

	for i, names := range [][]string{
		{"cover.jpg", "cover.jpeg", "cover.png", "cover.webp", "cover.gif"}, {"COVER.JPEG", "cover.gif", "cover.png"}, {"Cover.png", "cover.webp"}, {"cover.webp", "cover.gif"}, {"cover.gif"},
		{"COVER.jpg", "Cover.jpg"}, {"folder.jpg", ".cover.jpg", "cover.txt", "cover.jpg.part", "mycover.jpg", "cover.svg"},
	} {
		folder := fmt.Sprint("f", i)
		r.put(folder+"/x.pdf", pagesPDF("8"))

		for j, name := range names {
			r.put(folder+"/"+name, pictureNumber(t, map[bool]int{true: 1, false: 2}[j == 0]))
		}
	}

	// A folder with this name is no picture.
	r.put("f7/x.pdf", pagesPDF("8"))
	r.put("f7/cover.jpg/y.pdf", pagesPDF("8"))
	report := r.scan(t, 9, 0, 6)
	storeWant(t, len(report.FolderLater), 0)
	r.want(t, map[string]string{"f0/x.pdf": "FOLDER 1", "f1/x.pdf": "FOLDER 1", "f2/x.pdf": "FOLDER 1", "f3/x.pdf": "FOLDER 1", "f4/x.pdf": "FOLDER 1", "f5/x.pdf": "FOLDER 1", "f6/x.pdf": "none", "f7/x.pdf": "none"})
}

// TestReadFolderCoverUnusable: a file that is no picture is read once, and again when it changed. An answer that did not come is asked for again.
func TestReadFolderCoverUnusable(t *testing.T) {
	r := newCoverTest(t)
	r.put("a/x.pdf", pagesPDF("8"))
	r.put("a/cover.jpg", "no picture")
	r.put("b/x.pdf", pagesPDF("8"))
	r.put("b/cover.jpg", "")
	r.scan(t, 2, 0, 0)
	opened := r.fake.callCount("Open", 0)
	r.scan(t, 0, 0, 0)
	storeWant(t, r.fake.callCount("Open", 0), opened)
	r.put("a/cover.jpg", pictureNumber(t, 1))
	r.fake.setSequence("Open", append(make([]fakePlan, opened), fakePlan{err: errStorage, remaining: 1})...)
	r.scan(t, 0, 0, 0)
	r.want(t, map[string]string{"a/x.pdf": "none"})
	r.scan(t, 0, 0, 1)
	r.want(t, map[string]string{"a/x.pdf": "FOLDER 1"})
	// Over the limit of 16 MB. The size is known, so nothing has to be read.
	before := r.fake.callCount("ReadAt", 0)
	r.put("b/cover.jpg", pictureNumber(t, 2)+strings.Repeat("x", 16<<20))
	r.scan(t, 0, 0, 0)
	r.want(t, map[string]string{"b/x.pdf": "none"})

	if reads := r.fake.callCount("ReadAt", 0) - before; reads > 1 {
		t.Errorf("%d questions for a picture that is too large", reads)
	}

	opened = r.fake.callCount("Open", 0)
	r.scan(t, 0, 0, 0)
	storeWant(t, r.fake.callCount("Open", 0), opened)
}

// TestReadFolderCoverSlow: after three images in a row that took too long, the scan does not try the others.
func TestReadFolderCoverSlow(t *testing.T) {
	dir := testDir(t)
	// As in TestReadSlowStorage, the 2 minutes for one file are what counts.
	patient := slowDoor()
	patient.Stall, patient.Parallel, patient.Stuck = time.Hour, 10, 10

	synctest.Test(t, func(t *testing.T) {
		r := &coverTest{newReadTest(t, dir, format.Ebook, patient)}

		for i := range 5 {
			r.put(fmt.Sprintf("%d/x.pdf", i), pagesPDF("8"))
		}

		r.scan(t, 5, 0, 0)

		for i := range 5 {
			r.put(fmt.Sprintf("%d/cover.jpg", i), pictureNumber(t, i))
		}

		time.Sleep(time.Second)
		r.list(t)
		r.fake.setPlan("Open", 0, fakePlan{wait: 3 * time.Minute})
		report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)

		if !errors.Is(err, scan.ErrSlowStorage) || len(report.FolderLater) != 3 {
			t.Errorf("%v, %d for later, want ErrSlowStorage after 3", err, len(report.FolderLater))
		}

		time.Sleep(time.Hour)
	})
}

// TestReadFolderCoverKeptWhenUnseen: a folder that could not be listed says nothing about its picture.
func TestReadFolderCoverKeptWhenUnseen(t *testing.T) {
	r := newCoverTest(t)
	r.put("a/x.pdf", pagesPDF("8"))
	r.put("a/cover.jpg", pictureNumber(t, 1))
	r.put("b/x.pdf", pagesPDF("8"))
	r.scan(t, 2, 0, 1)
	r.fake.setFolder("a", fakePlan{err: errStorage, remaining: 1})
	r.scan(t, 0, 0, 0)
	r.want(t, map[string]string{"a/x.pdf": "FOLDER 1"})
	r.scan(t, 0, 0, 0)
	r.want(t, map[string]string{"a/x.pdf": "FOLDER 1"})

	// The whole folder is empty at once: that is not believed.
	r.drop("a/x.pdf", "a/cover.jpg")
	r.scan(t, 0, 0, 0)
	r.want(t, map[string]string{"a/x.pdf": "FOLDER 1"})
}

func TestReadFolderCoverAfterMove(t *testing.T) {
	r := newCoverTest(t)
	r.put("a/x.pdf", pagesPDF("8"))
	r.put("a/y.pdf", pagesPDF("9"))
	r.put("a/cover.jpg", pictureNumber(t, 1))
	r.put("b/cover.jpg", pictureNumber(t, 2))
	r.scan(t, 2, 0, 1)
	r.want(t, map[string]string{"a/x.pdf": "FOLDER 1", "a/y.pdf": "FOLDER 1"})
	r.move("a/x.pdf", "b/x.pdf")
	r.move("a/y.pdf", "y.pdf")
	// A file at a new place is opened again, but its book stays.
	r.scan(t, 2, 0, 1)
	r.want(t, map[string]string{"b/x.pdf": "FOLDER 2", "y.pdf": "none"})
}

// TestReadCoverOddNames has folders with a backslash and with signs that mean something in a search.
func TestReadCoverOddNames(t *testing.T) {
	r := newCoverTest(t)
	want := map[string]string{}

	for i, folder := range []string{`back\slash`, "100%_[x]*", "quote's", "日本/本", "a/a"} {
		r.put(folder+"/x.pdf", pagesPDF("8"))
		r.put(folder+"/cover.jpg", pictureNumber(t, i+1))
		want[folder+"/x.pdf"] = fmt.Sprint("FOLDER ", i+1)
	}

	r.put("a/x.pdf", pagesPDF("8"))
	want["a/x.pdf"] = "none"
	r.scan(t, 6, 0, 5)
	r.want(t, want)
}

// TestFolderCoverOddBytes: on Linux, a folder can have the single byte E9 in its name, which is no valid letter.
func TestFolderCoverOddBytes(t *testing.T) {
	db, c, s := contentSetup(t, "caf\xe9/x.pdf", "caf\u00e9/x.pdf")
	saveTitle(t, c, fileAt(t, c, s.ID, "caf\xe9/x.pdf"), "One")
	saveTitle(t, c, fileAt(t, c, s.ID, "caf\u00e9/x.pdf"), "Two")
	found := store.FolderCover{Folder: "caf\xe9", Name: "cover.jpg", Tag: "v1"}
	storeOK(t, c.SaveFolderCovers(t.Context(), s.ID, []string{".", "caf\xe9", "caf\u00e9"}, []store.FolderCover{found}))
	unread, err := c.UnreadFolderCovers(t.Context(), s.ID, 1)
	storeOK(t, err)
	storeWant(t, unread, []store.FolderCover{found})
	storeOK(t, c.SaveFolderCover(t.Context(), s.ID, found, 1, store.Cover{Key: "k", Palette: "p", ThumbHash: "h", Ratio: 0.5}))
	storeOK(t, c.ApplyFolderCovers(t.Context(), s.ID))
	snapshotValue(t, db.QueryRow("SELECT group_concat(title || ' ' || COALESCE(cover_key, 'none'), ', ') FROM (SELECT * FROM books ORDER BY title)"), "One k, Two none")
	// Opening the book again gives nothing new, and the cover of the folder stays without a gap.
	saveTitle(t, c, fileAt(t, c, s.ID, "caf\xe9/x.pdf"), "One")
	snapshotValue(t, db.QueryRow("SELECT cover_key || cover_from FROM books WHERE title = 'One'"), "kFOLDER")
}

func TestReadCoverLocked(t *testing.T) {
	r := newCoverTest(t)
	r.put("a/own.epub", bookWith(t, "Own", pictureNumber(t, 1)))
	r.put("a/x.pdf", pagesPDF("8"))
	r.put("a/cover.jpg", pictureNumber(t, 2))
	r.scan(t, 2, 1, 1)
	catalogExec(t, r.db, "UPDATE books SET locked_fields = 'title cover'")
	r.put("a/own.epub", bookWith(t, "Own", pictureNumber(t, 3)))
	r.put("a/cover.jpg", pictureNumber(t, 4))
	r.scan(t, 1, 1, 0)
	r.want(t, map[string]string{"a/own.epub": "BOOK 1", "a/x.pdf": "FOLDER 2"})
	// A lock on another field that only sounds like it changes nothing.
	catalogExec(t, r.db, "UPDATE books SET locked_fields = 'cover_note discover'")
	r.scan(t, 0, 0, 1)
	r.want(t, map[string]string{"a/own.epub": "BOOK 1", "a/x.pdf": "FOLDER 4"})
}

// TestReadCoverBroken: a cover that cannot be shown is no problem of the book.
func TestReadCoverBroken(t *testing.T) {
	r := newCoverTest(t)
	r.put("a/broken.epub", bookWith(t, "Broken", pictureNumber(t, 1)[:40]))
	r.put("a/cover.jpg", pictureNumber(t, 2))
	report := r.scan(t, 1, 0, 1)
	storeWant(t, len(report.Bad)+len(report.Later), 0)
	r.want(t, map[string]string{"a/broken.epub": "FOLDER 2"})
}

// TestReadCoverLockedBook: a book from a shop is bad, but its title and its cover are readable.
func TestReadCoverLockedBook(t *testing.T) {
	r := newCoverTest(t)
	document := coverOPF("", item("c", "c.png", "image/png", `properties="cover-image"`), "")
	r.put("shop.epub", epub(t, document, zipPart{name: "OEBPS/c.png", data: pictureNumber(t, 1)}, zipPart{name: "META-INF/sinf.xml", data: "<x/>"}))
	report := r.scan(t, 1, 1, 0)
	storeWant(t, problemPaths(report.Bad), "shop.epub")
	r.want(t, map[string]string{"shop.epub": "BOOK 1"})
}

// TestReadCoverDiskFails: when the data folder is full or broken, the scan ends, and the book is opened again later.
func TestReadCoverDiskFails(t *testing.T) {
	r := newCoverTest(t)
	r.put("a.epub", bookWith(t, "A", pictureNumber(t, 1)))
	r.put("b.epub", bookWith(t, "B", pictureNumber(t, 2)))
	r.list(t)
	storeOK(t, removeTestDir(filepath.Dir(filepath.Dir(r.covers.Path(strings.Repeat("a", 32), 160))), 5*time.Second))
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)

	if err == nil || !strings.Contains(err.Error(), `save the cover of "a.epub"`) || report.Opened != 0 || len(report.Bad)+len(report.Later) != 0 {
		t.Errorf("got %+v, %v, want an error of the disk", report, err)
	}

	wantUnread(t, r.c, "memory", map[string]int{"EPUB": 1}, "a.epub", "b.epub")
}

// TestReadCoverTwoSources: folders with the same name in two sources of a library have nothing to do with each other.
func TestReadCoverTwoSources(t *testing.T) {
	r := newCoverTest(t)
	storeTestSource(t, r.c, r.libraryID(t), "second")
	r.put("a/x.pdf", pagesPDF("8"))
	r.put("a/cover.jpg", pictureNumber(t, 1))
	r.scan(t, 1, 0, 1)
	other := newFakeSource()
	other.write("a/x.pdf", pagesPDF("9"), sourceStamp)
	second := mustDoor(t, slowDoor()).Source(namedSource{other, "second"})
	_, err := scan.Run(t.Context(), r.c, second, scan.Options{Kind: format.Ebook})
	storeOK(t, err)
	_, err = scan.Read(t.Context(), r.c, second, r.covers, nil)
	storeOK(t, err)
	snapshotValue(t, r.db.QueryRow(`SELECT group_concat(line, ' ') FROM (SELECT f.source_id || ':' || COALESCE(b.cover_from, 'none') AS line FROM files f
		JOIN edition_files ef ON ef.file_id = f.id JOIN editions e ON e.id = ef.edition_id JOIN books b ON b.id = e.book_id ORDER BY f.source_id)`), "memory:FOLDER second:none")
}

// TestFolderCoverManyFolders has 5,000 folders with one book and one image each, as Calibre makes them. Looking at every book for every folder would take
// 25 million steps, and that in every scan.
func TestFolderCoverManyFolders(t *testing.T) {
	db, c, s := contentSetup(t)
	catalogExec(t, db, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 5000)
		INSERT INTO files (id, source_id, path, size, change_tag, format, presence, first_seen_at, last_seen_at) SELECT 'f' || i, 'main', 'Author ' || i || '/x.pdf', 1, 't', 'PDF', 'PRESENT', '', '' FROM n`)
	catalogExec(t, db, "INSERT INTO books (id, library_id, title, sort_title, added_at) SELECT id, (SELECT library_id FROM sources), id, id, '' FROM files")
	catalogExec(t, db, "INSERT INTO editions (id, book_id, format, added_at) SELECT id, id, 'PDF', '' FROM files")
	catalogExec(t, db, "INSERT INTO edition_files (file_id, edition_id) SELECT id, id FROM files")
	var folders []string
	var covers []store.FolderCover

	for i := range 5000 {
		folder := fmt.Sprint("Author ", i+1)
		folders = append(folders, folder)
		covers = append(covers, store.FolderCover{Folder: folder, Name: "cover.jpg", Tag: "t"})
	}

	start := time.Now()
	storeOK(t, c.SaveFolderCovers(t.Context(), s.ID, folders, covers))
	unread, err := c.UnreadFolderCovers(t.Context(), s.ID, 1)
	storeOK(t, err)
	storeWant(t, len(unread), 5000)
	catalogExec(t, db, "UPDATE folder_covers SET read_version = 1, cover_key = folder")
	storeOK(t, c.ApplyFolderCovers(t.Context(), s.ID))
	snapshotValue(t, db.QueryRow("SELECT COUNT(DISTINCT cover_key) FROM books"), 5000)

	// It takes less than 1 second, and about 5 with the race detector on GitHub. The slow way takes more than 30 on a laptop.
	if passed := time.Since(start); passed > 20*time.Second {
		t.Errorf("it took %v", passed)
	}
}

func TestFolderCoverRefusals(t *testing.T) {
	r := newCoverTest(t)
	r.put("a/x.pdf", pagesPDF("8"))
	r.put("a/cover.jpg", pictureNumber(t, 1))
	r.list(t)
	storeOK(t, r.c.SaveContent(t.Context(), fileAt(t, r.c, "memory", "a/x.pdf").ID, fileAt(t, r.c, "memory", "a/x.pdf").Tag, store.FileContent{Version: 4, Book: store.Book{Title: "X"}}))
	unread, err := r.c.UnreadFolderCovers(t.Context(), "memory", 1)
	storeOK(t, err)
	storeWant(t, len(unread), 1)
	storeWant(t, []string{unread[0].Folder, unread[0].Name}, []string{"a", "cover.jpg"})

	for name, change := range map[string]func(*store.FolderCover){
		"another folder": func(c *store.FolderCover) { c.Folder = "b" }, "another name": func(c *store.FolderCover) { c.Name = "cover.png" }, "another tag": func(c *store.FolderCover) { c.Tag = "old" },
	} {
		found := unread[0]
		change(&found)

		if err := r.c.SaveFolderCover(t.Context(), "memory", found, 1, store.Cover{Key: "x"}); !errors.Is(err, store.ErrChanged) {
			t.Errorf("%s: %v, want ErrChanged", name, err)
		}
	}

	storeOK(t, r.c.SaveFolderCover(t.Context(), "memory", unread[0], 1, store.Cover{}))

	for version, want := range map[int]int{1: 0, 2: 1} {
		unread, err := r.c.UnreadFolderCovers(t.Context(), "memory", version)
		storeOK(t, err)
		storeWant(t, len(unread), want)
	}
}

// TestLibraryCovers: when somebody deletes the folder with all covers, the next scan makes them again and opens only the books that need it.
func TestLibraryCovers(t *testing.T) {
	cfg := config.Config{Libraries: []config.Library{{ID: "one", Name: "One", Kind: format.Ebook, Folders: []config.Folder{{ID: "one", Path: "/one"}}}}}
	l := newLibraryTest(t, testDir(t), cfg)
	fake := l.fakes["one"]
	fake.write("a.epub", bookWith(t, "A", pictureNumber(t, 1)), sourceStamp)
	fake.write("b/x.pdf", pagesPDF("8"), sourceStamp)
	fake.write("b/cover.jpg", pictureNumber(t, 2), sourceStamp)
	fake.write("c.epub", bookWith(t, "", ""), sourceStamp)
	folder := filepath.Join(l.dataDir, "derived", "covers")
	count := func() int {
		files := 0
		err := filepath.WalkDir(folder, func(_ string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				files++
			}

			return err
		})

		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}

		return files
	}
	covers := func(opened int) {
		t.Helper()
		_, results, err := l.watched(t.Context())
		storeOK(t, err)
		storeOK(t, results[0].Err)
		storeWant(t, results[0].Report.Opened, opened)
		storeWant(t, count(), 6)
		snapshotValue(t, l.db.QueryRow("SELECT group_concat(cover_from, ' ') FROM (SELECT cover_from FROM books WHERE cover_from IS NOT NULL ORDER BY cover_from)"), "BOOK FOLDER")
	}
	covers(3)
	covers(0)
	storeOK(t, removeTestDir(folder, 5*time.Second))
	covers(1)
	storeOK(t, removeTestDir(filepath.Join(l.dataDir, "derived"), 5*time.Second))
	covers(1)

	// The folder cannot be made.
	storeOK(t, removeTestDir(folder, 5*time.Second))
	storeOK(t, os.WriteFile(folder, nil, 0o600))

	if _, _, err := l.watched(t.Context()); err == nil {
		t.Error("no error, although the covers have no place")
	}
}

// TestLibraryNoCoverFolder: a scan that opens no book does not touch the data folder.
func TestLibraryNoCoverFolder(t *testing.T) {
	l := newLibraryTest(t, testDir(t), threeFolders())

	for _, fake := range l.fakes {
		fake.unreachable = true
	}

	_, _, err := l.watched(t.Context())
	storeOK(t, err)

	if _, err := os.Stat(filepath.Join(l.dataDir, "derived")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the folder derived: %v, want that it is not there", err)
	}
}

func TestLibraryPrintCovers(t *testing.T) {
	bad := []scan.Problem{{Path: "a.epub", Err: errors.New("bad")}}

	for want, report := range map[string]scan.ReadReport{
		"  500 books opened, 480 with a cover\n":                                               {Total: 500, Opened: 500, Covers: 480},
		"  500 books opened, 480 with a cover, 1 with a problem\n    a.epub: bad\n":            {Total: 500, Opened: 500, Covers: 480, Bad: bad},
		"  20 of 500 books opened, 1 with a cover\n":                                           {Total: 500, Opened: 20, Covers: 1},
		"  500 books opened\n  2 cover images from folders\n":                                  {Total: 500, Opened: 500, FolderCovers: 2},
		"  1 cover image from a folder\n":                                                      {FolderCovers: 1},
		"  5 books opened, 1 with a problem\n    a.epub: bad\n  2 cover images from folders\n": {Total: 5, Opened: 5, Bad: bad, FolderCovers: 2},
	} {
		var out bytes.Buffer
		library.WriteOpened(&out, library.OpenResult{Report: report})
		storeWant(t, out.String(), want)
	}
}
