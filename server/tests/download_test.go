package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/source"
)

type copyAnswer struct {
	State  string
	Copied int64
	Reason *string
}

func (c copyAnswer) String() string {
	reason := "null"

	if c.Reason != nil {
		reason = *c.Reason
	}

	return c.State + " " + reason
}

// downloadTest is a server with books in the folder of the library "file".
type downloadTest struct {
	*manageTest
}

func newDownloadTest(t *testing.T, files map[string]string) *downloadTest {
	t.Helper()
	d := &downloadTest{newManageTest(t)}

	for name, content := range files {
		storeOK(t, os.WriteFile(d.in("filed", name), []byte(content), 0o644))
	}

	storeOK(t, d.service.Scan(t.Context(), library.Request{ID: "file"}, library.Watch{}))

	return d
}

// file gives the id of the catalog file with this name, and the id of its book.
func (d *downloadTest) file(t *testing.T, name string) (fileID, bookID string) {
	t.Helper()
	storeOK(t, d.db.QueryRow(`SELECT f.id, e.book_id FROM files f JOIN edition_files ef ON ef.file_id = f.id
		JOIN editions e ON e.id = ef.edition_id WHERE f.path = ?`, name).Scan(&fileID, &bookID))

	return fileID, bookID
}

func (d *downloadTest) get(path, bearer string, headers ...string) *httptest.ResponseRecorder {
	return d.send("GET", path, "", append([]string{"Authorization", bearer}, headers...)...)
}

func (d *downloadTest) download(fileID string, headers ...string) *httptest.ResponseRecorder {
	return d.get("/api/v1/files/"+fileID+"/download", d.bob, headers...)
}

func (d *downloadTest) copyState(t *testing.T, method, fileID string) copyAnswer {
	t.Helper()
	w := d.send(method, "/api/v1/files/"+fileID+"/copy", "", "Authorization", d.bob)

	return decodeAnswer[copyAnswer](t, w, 200)
}

// bookCopy gives the state of the copy the way the book answer has it.
func (d *downloadTest) bookCopy(t *testing.T, bookID string) copyAnswer {
	t.Helper()
	w := d.get("/api/v1/books/"+bookID, d.bob)
	var book struct {
		Editions []struct{ Files []struct{ Copy copyAnswer } }
	}

	if w.Code != 200 {
		t.Fatalf("book = %d %s", w.Code, w.Body)
	}

	storeOK(t, jsonInto(w, &book))

	return book.Editions[0].Files[0].Copy
}

func wantNoFile(t *testing.T, w *httptest.ResponseRecorder, status int, name string) {
	t.Helper()

	if w.Code != status || !strings.Contains(w.Body.String(), `"urn:almagest:problem:`+name+`"`) || w.Header().Get("Content-Disposition") != "" {
		t.Fatalf("answer = %d %v %s, want %d %s", w.Code, w.Header(), w.Body, status, name)
	}
}

func TestDownload(t *testing.T) {
	kfx := content('k', 300_000)
	d := newDownloadTest(t, map[string]string{"Notes.kfx": kfx, "dune.epub": goodBook})
	id, bookID := d.file(t, "Notes.kfx")

	if got := d.bookCopy(t, bookID); got.String() != "NONE null" || got.Copied != 0 {
		t.Fatalf("before: %v", got)
	}

	head := d.send("HEAD", "/api/v1/files/"+id+"/download", "", "Authorization", d.bob)

	if head.Code != 200 || head.Header().Get("Content-Length") != "300000" || head.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("HEAD = %d %v", head.Code, head.Header())
	}

	if got := d.copyState(t, "GET", id); got.State != "NONE" {
		t.Fatalf("HEAD started a copy: %v", got)
	}

	first := d.download(id)
	name := `attachment; filename="Notes.kfx"; filename*=UTF-8''Notes.kfx`

	if first.Code != 200 || first.Body.String() != kfx || first.Header().Get("Content-Disposition") != name ||
		first.Header().Get("Content-Length") != "300000" || first.Header().Get("Content-Type") != "application/octet-stream" ||
		first.Header().Get("Cache-Control") != "private, no-cache" || first.Header().Get("ETag") != "" {
		t.Fatalf("first download = %d %v, %d bytes", first.Code, first.Header(), first.Body.Len())
	}

	etag := `"` + shaOf(kfx) + `"`
	eventually(t, "the copy is ready", func() bool { return d.copyState(t, "GET", id).State == "READY" })
	again := d.download(id)

	if again.Code != 200 || again.Body.String() != kfx || again.Header().Get("ETag") != etag {
		t.Fatalf("second download = %d %v", again.Code, again.Header())
	}

	if got := d.bookCopy(t, bookID); got.String() != "READY null" || got.Copied != 300_000 {
		t.Fatalf("after: %v", got)
	}

	if got := d.copyState(t, "POST", id); got.State != "READY" {
		t.Fatalf("POST on a ready copy: %v", got)
	}

	part := d.download(id, "Range", "bytes=100-199")

	if part.Code != 206 || part.Body.String() != kfx[100:200] || part.Header().Get("Content-Range") != "bytes 100-199/300000" {
		t.Fatalf("part = %d %v", part.Code, part.Header())
	}

	rest := d.download(id, "Range", "bytes=250000-", "If-Range", etag)

	if rest.Code != 206 || rest.Body.String() != kfx[250_000:] {
		t.Fatalf("rest = %d %v", rest.Code, rest.Header())
	}

	other := d.download(id, "Range", "bytes=250000-", "If-Range", `"old"`)

	if other.Code != 200 || other.Body.String() != kfx {
		t.Fatalf("another file under this name: %d", other.Code)
	}

	if same := d.download(id, "If-None-Match", etag); same.Code != 304 || same.Body.Len() != 0 {
		t.Fatalf("unchanged = %d", same.Code)
	}

	epub, _ := d.file(t, "dune.epub")

	if w := d.download(epub); w.Code != 200 || w.Body.String() != goodBook || w.Header().Get("Content-Type") != "application/epub+zip" {
		t.Fatalf("epub = %d %v", w.Code, w.Header())
	}
}

// A range request can be the first one for a book.
func TestDownloadPartOfAnUncopiedBook(t *testing.T) {
	kfx := content('m', 300_000)
	d := newDownloadTest(t, map[string]string{"Notes.kfx": kfx})
	id, _ := d.file(t, "Notes.kfx")
	part := d.download(id, "Range", "bytes=200000-")

	if part.Code != 206 || part.Body.String() != kfx[200_000:] {
		t.Fatalf("part = %d, %d bytes", part.Code, part.Body.Len())
	}
}

func TestCopyByRequest(t *testing.T) {
	kfx := content('n', 300_000)
	d := newDownloadTest(t, map[string]string{"Notes.kfx": kfx})
	id, _ := d.file(t, "Notes.kfx")

	if got := d.copyState(t, "POST", id); got.State != "COPYING" && got.State != "READY" {
		t.Fatalf("POST = %v", got)
	}

	eventually(t, "the copy is ready", func() bool { return d.copyState(t, "GET", id).State == "READY" })
}

func TestDownloadOnlyForPeopleWithAccountAndVisibleBooks(t *testing.T) {
	d := newDownloadTest(t, map[string]string{"Notes.kfx": "secret"})
	id, bookID := d.file(t, "Notes.kfx")
	paths := []string{"GET /api/v1/files/" + id + "/download", "GET /api/v1/files/" + id + "/copy", "POST /api/v1/files/" + id + "/copy"}
	w := d.send("POST", "/api/v1/credentials", `{"kind":"scan_token","label":"script"}`, "Authorization", d.anna)
	var made struct{ Token string }
	storeOK(t, jsonInto(w, &made))

	for _, line := range paths {
		method, path, _ := strings.Cut(line, " ")

		if w := d.send(method, path, ""); w.Code != 401 || strings.Contains(w.Body.String(), "secret") {
			t.Errorf("%s by a stranger = %d", line, w.Code)
		}

		if w := d.send(method, path, "", "Authorization", "Bearer "+made.Token); w.Code != 403 {
			t.Errorf("%s with a scan token = %d", line, w.Code)
		}

		unknown := strings.Replace(path, id, "nothing", 1)
		wantNoFile(t, d.send(method, unknown, "", "Authorization", d.bob), 404, "not-found")
	}

	// A hidden book is like one that is not there.
	catalogExec(t, d.db, "UPDATE books SET hidden_at = ? WHERE id = ?", catalogTime, bookID)

	for _, line := range paths {
		method, path, _ := strings.Cut(line, " ")
		wantNoFile(t, d.send(method, path, "", "Authorization", d.bob), 404, "not-found")
	}
}

func TestDownloadWhenTheStorageIsOff(t *testing.T) {
	d := newDownloadTest(t, map[string]string{"one.kfx": "the first book", "two.kfx": "the second book"})
	one, _ := d.file(t, "one.kfx")
	two, bookTwo := d.file(t, "two.kfx")

	if w := d.download(one); w.Code != 200 {
		t.Fatalf("one = %d", w.Code)
	}

	storeOK(t, os.Rename(d.in("filed"), d.in("filed.off")))

	if w := d.download(one); w.Code != 200 || w.Body.String() != "the first book" {
		t.Fatalf("a copied book without storage = %d %s", w.Code, w.Body)
	}

	wantNoFile(t, d.download(two), 503, "storage-off")

	for _, got := range []copyAnswer{d.copyState(t, "GET", two), d.bookCopy(t, bookTwo)} {
		if got.String() != "FAILED storage-off" {
			t.Fatalf("without storage: %v", got)
		}
	}

	// Another try is allowed, and it fails the same way.
	if got := d.copyState(t, "POST", two); got.State != "COPYING" && got.String() != "FAILED storage-off" {
		t.Fatalf("another try: %v", got)
	}

	eventually(t, "the try fails", func() bool { return d.copyState(t, "GET", two).String() == "FAILED storage-off" })

	storeOK(t, os.Rename(d.in("filed.off"), d.in("filed")))
	// The storage was asked in vain above. After a moment it is asked again.
	eventually(t, "the book comes when the storage is back", func() bool { return d.download(two).Code == 200 })
}

func TestDownloadOfAChangedOrLostFile(t *testing.T) {
	d := newDownloadTest(t, map[string]string{"one.kfx": "the first book", "two.kfx": "the second book"})
	one, _ := d.file(t, "one.kfx")
	two, bookTwo := d.file(t, "two.kfx")

	storeOK(t, os.WriteFile(d.in("filed", "one.kfx"), []byte("a longer, other first book"), 0o644))
	wantNoFile(t, d.download(one), 409, "file-changed")

	if got := d.copyState(t, "GET", one); got.String() != "FAILED file-changed" {
		t.Fatalf("changed: %v", got)
	}

	storeOK(t, os.Remove(d.in("filed", "two.kfx")))
	wantNoFile(t, d.download(two), 404, "file-missing")

	if got := d.bookCopy(t, bookTwo); got.String() != "FAILED file-missing" {
		t.Fatalf("lost: %v", got)
	}
}

func TestDownloadWithoutRoom(t *testing.T) {
	d := newDownloadTest(t, map[string]string{"one.kfx": "the first book"})
	one, bookOne := d.file(t, "one.kfx")
	d.options.Copies = d.newCopies(t, d.service, 1<<62)
	d.apiTest.start(d.options)
	wantNoFile(t, d.download(one), 507, "no-space")

	for _, got := range []copyAnswer{d.copyState(t, "POST", one), d.copyState(t, "GET", one), d.bookCopy(t, bookOne)} {
		if got.String() != "FAILED no-space" {
			t.Fatalf("without room: %v", got)
		}
	}
}

// namedFake is a fake source with the id of a folder of the settings.
type namedFake struct {
	*fakeSource
	id string
}

func (f namedFake) ID() string { return f.id }

// A copy that breaks in the middle must look broken to the one who downloads, also over a real connection.
func TestBrokenDownloadIsCutOff(t *testing.T) {
	kfx := content('z', 2_000_000)
	fake := newFakeSource()
	fake.write("secretive.kfx", kfx, time.Now())
	a := newSignInTest(t)
	bearer, _ := a.token(t, "Anna", "phone")
	cfg := config.Config{Libraries: []config.Library{{ID: "file", Name: "Fake", Kind: "EBOOK", Folders: []config.Folder{{ID: "file", Path: testDir(t)}}}}}
	service, err := library.New(t.Context(), cfg, a.catalog, a.dataDir, library.Options{Logger: slog.New(slog.NewJSONHandler(a.log, nil)),
		Open: func(folder config.Folder, _ config.Storage) (source.Source, error) {
			return namedFake{fake, folder.ID}, nil
		}})
	storeOK(t, err)
	t.Cleanup(service.Wait)
	a.useLibraries(service)
	storeOK(t, service.Scan(t.Context(), library.Request{}, library.Watch{}))
	var id string
	storeOK(t, a.db.QueryRow("SELECT id FROM files").Scan(&id))
	server := httptest.NewServer(a.handler)
	t.Cleanup(server.Close)
	// Four more pieces are good, then the mount is gone. The sequence counts every ReadAt since the start, also those of the scan.
	var plans []fakePlan

	for range fake.callCount("ReadAt", 0) + 4 {
		plans = append(plans, fakePlan{})
	}

	fake.setSequence("ReadAt", append(plans, fakePlan{err: io.ErrClosedPipe, remaining: -1})...)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/api/v1/files/"+id+"/download", nil)
	storeOK(t, err)
	request.Header.Set("Authorization", bearer)
	answer, err := server.Client().Do(request)
	storeOK(t, err)
	defer answer.Body.Close()
	got, err := io.ReadAll(answer.Body)

	if answer.StatusCode != 200 || answer.ContentLength != int64(len(kfx)) || err == nil || ctx.Err() != nil || len(got) >= len(kfx) || !bytes.HasPrefix([]byte(kfx), got) {
		t.Fatalf("answer %d, %d of %d bytes, error %v", answer.StatusCode, len(got), len(kfx), err)
	}
}

func TestDownloadNamesAreSafe(t *testing.T) {
	d := newDownloadTest(t, map[string]string{"Old.kfx": "x", "Two.kepub.epub": "y", "Zip.fbz": "z", "BIG.EPUB": goodBook})
	id, bookID := d.file(t, "Old.kfx")
	name := func(fileID string) (string, string) {
		t.Helper()
		w := d.send("HEAD", "/api/v1/files/"+fileID+"/download", "", "Authorization", d.bob)
		header := w.Header().Get("Content-Disposition")
		kind, parameters, err := mime.ParseMediaType(header)

		if w.Code != 200 || err != nil || kind != "attachment" {
			t.Fatalf("Content-Disposition = %d %q: %v", w.Code, header, err)
		}

		for _, letter := range header {
			if letter < 32 || letter > 126 {
				t.Fatalf("the header has the letter %q: %q", letter, header)
			}
		}

		return parameters["filename"], header
	}
	// The author of a book is taken from the list of people.
	catalogExec(t, d.db, "INSERT INTO people (id, name, sort_name) VALUES ('p', 'Frank Herbert', 'Herbert, Frank')")
	catalogExec(t, d.db, "INSERT INTO book_people (book_id, person_id, role, position) VALUES (?, 'p', 'author', 0)", bookID)

	for _, test := range []struct{ title, want string }{
		{"Dune", "Dune - Frank Herbert.kfx"},
		{`Dune: Part 1/2 <*?"|\>`, "Dune Part 1 2 - Frank Herbert.kfx"},
		{"Du\r\nne\x00 \u202eexe.\u200bpdf", "Du ne exe.pdf - Frank Herbert.kfx"},
		{"../../etc/passwd", "etc passwd - Frank Herbert.kfx"},
		{"Ünïcode — 書 100%", "Ünïcode — 書 100% - Frank Herbert.kfx"},
	} {
		catalogExec(t, d.db, "UPDATE books SET title = ? WHERE id = ?", test.title, bookID)
		got, header := name(id)

		if got != test.want {
			t.Errorf("title %q: name %q, want %q (%s)", test.title, got, test.want, header)
		}
	}

	catalogExec(t, d.db, "DELETE FROM book_people WHERE book_id = ?", bookID)

	for _, test := range []struct{ title, want string }{
		{"CON", "_CON.kfx"},
		{"com1.backup", "_com1.backup.kfx"},
		{"Conan", "Conan.kfx"},
		{"...", "book.kfx"},
		{" . hidden . ", "hidden.kfx"},
		{"", "book.kfx"},
	} {
		catalogExec(t, d.db, "UPDATE books SET title = ? WHERE id = ?", test.title, bookID)

		if got, _ := name(id); got != test.want {
			t.Errorf("title %q: name %q, want %q", test.title, got, test.want)
		}
	}

	catalogExec(t, d.db, "UPDATE books SET title = ? WHERE id = ?", "x"+strings.Repeat("é", 400), bookID)

	if got, _ := name(id); len(got) > 150 || len(got) < 140 || !utf8.ValidString(got) || !strings.HasSuffix(got, "é.kfx") {
		t.Errorf("a long title gives %d bytes: %q", len(got), got)
	}

	catalogExec(t, d.db, "UPDATE books SET title = 'Café' WHERE id = ?", bookID)

	if _, header := name(id); header != `attachment; filename="Caf_.kfx"; filename*=UTF-8''Caf%C3%A9.kfx` {
		t.Errorf("header = %s", header)
	}

	for file, ending := range map[string]string{"Two.kepub.epub": ".kepub.epub", "Zip.fbz": ".fbz", "BIG.EPUB": ".epub"} {
		other, _ := d.file(t, file)

		if got, _ := name(other); !strings.HasSuffix(got, ending) {
			t.Errorf("%s: name %q, want the ending %s", file, got, ending)
		}
	}
}

// jsonInto reads the fields of an answer that a test wants to see.
func jsonInto(w *httptest.ResponseRecorder, target any) error {
	return json.Unmarshal(w.Body.Bytes(), target)
}
