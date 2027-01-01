package tests

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/blobs"
	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

func TestOwnerSettingsAccess(t *testing.T) {
	m := newManageTest(t)
	key := decodeAnswer[signedIn](t, m.ask("POST", credentialsPath, `{"kind":"api_key","label":"settings test","rights":["look","read","scan"]}`), 201)

	for _, address := range []string{"GET /problems", "GET /storage", "DELETE /storage/copies", "GET /backups", "POST /backups"} {
		method, path, _ := strings.Cut(address, " ")

		for _, bearer := range []string{m.bob, "Bearer " + key.Token} {
			wantProblem(t, m.send(method, "/api/v1"+path, "", "Authorization", bearer), 403, "not-allowed")
		}
	}
}

func TestProblemsPage(t *testing.T) {
	m := newDownloadTest(t, map[string]string{"a.epub": goodBook, "b.epub": goodBook})
	removed := m.add(t, "Removed", "EBOOK", m.in("Novels"))
	catalogExec(t, m.db, "UPDATE files SET meta_error = 'new error text' WHERE path = 'a.epub'")
	catalogExec(t, m.db, "UPDATE files SET meta_error = 'protected: shop lock' WHERE path = 'b.epub'")
	catalogExec(t, m.db, `INSERT INTO files (id, source_id, path, size, change_tag, format, presence, first_seen_at, last_seen_at, meta_error)
		SELECT 'removed-problem', id, 'removed.epub', 0, 'test', 'EPUB', 'PRESENT', '2027-01-01', '2027-01-01', 'damaged'
		FROM sources WHERE library_id = ?`, removed)
	storeWant(t, m.ask("DELETE", "/api/v1/libraries/"+removed, "").Code, 204)

	path := "/api/v1/problems"
	first := decodeAnswer[store.ProblemsPage](t, m.ask("GET", path+"?limit=1", ""), 200)
	storeWant(t, first.Counts["damaged"], 1)
	storeWant(t, first.Counts["locked"], 1)
	storeWant(t, first.Items[0].Path, "a.epub")
	storeWant(t, first.Items[0].Kind, "damaged")

	if first.Next == nil || strings.Contains(*first.Next, ".epub") {
		t.Fatal("the first page needs a cursor without a file path")
	}

	next := decodeAnswer[store.ProblemsPage](t, m.ask("GET", path+"?limit=1&after="+*first.Next, ""), 200)
	storeWant(t, next.Items[0].Kind, "locked")
	storeWant(t, next.Items[0].Path, "b.epub")
	filtered := decodeAnswer[store.ProblemsPage](t, m.ask("GET", path+"?kind=locked", ""), 200)
	storeWant(t, len(filtered.Items), 1)
	storeWant(t, filtered.Counts, first.Counts)
	wantProblem(t, m.ask("GET", path+"?kind=other", ""), 400, "bad-query")
	wantProblem(t, m.ask("GET", path+"?after=locked:unknown", ""), 400, "bad-cursor")
}

func TestMetadataProblemKinds(t *testing.T) {
	f := newFolderTest(t, "a.epub", "b.epub", "c.epub", "d.epub", "e.epub")
	cases := []struct {
		prefix error
		kind   string
	}{
		{bookfile.ErrBroken, "damaged"}, {bookfile.ErrProtected, "locked"}, {bookfile.ErrLimit, "too-large"},
		{bookfile.ErrUnsupported, "unsupported"}, {bookfile.ErrNoPart, "damaged"},
	}

	for i, item := range cases {
		name := string(rune('a'+i)) + ".epub"
		_, err := f.db.Exec("UPDATE files SET meta_error = ? WHERE path = ?", (&bookfile.BookError{Kind: item.prefix, Part: `part ": damaged`, Detail: "test"}).Error(), name)
		storeOK(t, err)
		storeWant(t, bookfile.MetadataProblemPrefixes()[item.prefix.Error()], item.kind)
	}

	page, err := f.c.Problems(t.Context(), map[string]int{"EPUB": 1}, "", "", 100)
	storeOK(t, err)
	storeWant(t, page.Counts["damaged"], 2)
	storeWant(t, page.Counts["locked"], 1)
	storeWant(t, page.Counts["too-large"], 1)
	storeWant(t, page.Counts["unsupported"], 1)
	storeWant(t, page.Counts["waiting"], 5)
}

// storageAnswer is the whole answer of GET /storage. decodeAnswer refuses every other field, so a path could not hide in it.
type storageAnswer struct {
	Copies struct {
		Bytes, MaxBytes int64
		Count           int
	}

	Covers, Database struct{ Bytes int64 }
	Free             *int64
	MinFree          int64
}

func TestStorageSettings(t *testing.T) {
	d := newDownloadTest(t, map[string]string{"a.epub": goodBook})
	file, _ := d.file(t, "a.epub")
	storeWant(t, d.download(file).Code, 200)
	owner := d.options
	storage := decodeAnswer[storageAnswer](t, d.ask("GET", "/api/v1/storage", ""), 200)
	storeWant(t, storage.Copies.Count, 1)
	storeWant(t, storage.Copies.Bytes, int64(len(goodBook)))
	storeWant(t, []bool{storage.Copies.MaxBytes > 0, storage.Database.Bytes > 0, storage.Free != nil}, []bool{true, true, true})
	cleared := decodeAnswer[storageAnswer](t, d.ask("DELETE", "/api/v1/storage/copies", ""), 200)
	storeWant(t, cleared.Copies.Count, 0)

	// The library is unavailable, and asking for a source would also fail this test.
	storeOK(t, os.Rename(d.in("filed"), d.in("offline")))
	cache, err := blobs.New(t.Context(), blobs.Options{DataDir: d.dataDir, Source: func(string) (source.Source, bool) {
		t.Error("storage settings asked for a library source")
		return nil, false
	}})
	storeOK(t, err)
	owner.Copies = cache
	d.apiTest.start(owner)
	storeWant(t, d.ask("GET", "/api/v1/storage", "").Code, 200)
}

func TestBackupsPage(t *testing.T) {
	m := newManageTest(t)
	path := "/api/v1/backups"
	initial := decodeAnswer[struct {
		Keep  int
		Daily bool
		Items []store.BackupItem
	}](t, m.ask("GET", path, ""), 200)
	storeWant(t, initial.Daily, false)
	storeWant(t, initial.Keep, 0)
	m.options.BackupKeep = 2
	m.apiTest.start(m.options)

	// The backup has its lock while it waits for a connection. Sign-in uses the original pool.
	db := openDB(t, m.dataDir)
	db.SetMaxOpenConns(1)
	m.options.DB = db
	m.apiTest.start(m.options)
	conn, err := db.Conn(t.Context())
	storeOK(t, err)
	defer conn.Close()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- m.ask("POST", path, "") }()
	eventually(t, "the first backup waits for the database", func() bool { return db.Stats().WaitCount > 0 })
	wantProblem(t, m.ask("POST", path, ""), 409, "backup-running")
	storeOK(t, conn.Close())

	var made struct {
		Keep  int
		Daily bool
		Items []store.BackupItem
	}

	select {
	case answer := <-done:
		made = decodeAnswer[struct {
			Keep  int
			Daily bool
			Items []store.BackupItem
		}](t, answer, 201)
	case <-time.After(5 * time.Second):
		t.Fatal("the first backup did not finish")
	}

	storeWant(t, made.Keep, 2)
	storeWant(t, made.Daily, true)
	storeWant(t, len(made.Items), 1)
	storeWant(t, made.Items[0].Bytes > 0, true)
	storeWant(t, made.Items[0].CreatedAt.Equal(m.now().UTC().Truncate(time.Millisecond)), true)
	storeWant(t, strings.Contains(m.ask("GET", path, "").Body.String(), ".db"), false)
}
