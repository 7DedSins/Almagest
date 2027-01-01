package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// browseTest is a server with the owner Anna, the reader Bob, a library and two books.
type browseTest struct {
	*apiTest
	shelf       *shelf
	anna, bob   string
	dune, omens string
}

func newBrowseTest(t *testing.T) *browseTest {
	t.Helper()
	b := &browseTest{apiTest: newSignInTest(t)}
	b.addUser(t, "u2", "Bob", "reader")
	b.anna, _ = b.token(t, "Anna", "phone")
	b.bob, _ = b.token(t, "Bob", "phone")
	catalogExec(t, b.db, `INSERT INTO libraries (id, name, kind, created_at) VALUES ('l', 'Novels', 'EBOOK', '`+catalogTime+`'), ('empty', 'Empty', 'EBOOK', '`+catalogTime+`');
		INSERT INTO sources (id, library_id, driver, display_name, state, state_detail, last_good_scan_at) VALUES
		('s', 'l', 'fs', '/library/Novels', 'UNREACHABLE', 'cannot open /library/Novels', '`+catalogTime+`'), ('t', 'empty', 'fs', '/library/Empty', 'NEVER_SCANNED', NULL, NULL)`)
	b.shelf = &shelf{db: b.db, c: b.catalog, ids: map[string]string{}}
	b.dune = b.shelf.add(t, store.Book{Title: "Dune", Description: "Sand.", Identifiers: map[string]string{"isbn": "9780441172719"}, People: by("Frank Herbert"), Series: []store.Series{{Name: "Dune", Number: "1"}}, Subjects: []string{"Desert"},
		Cover: store.Cover{Key: strings.Repeat("ab", 16), Palette: "#112233 #445566 #778899", ThumbHash: "abc", Ratio: 0.625}})
	b.omens = b.shelf.add(t, store.Book{Title: "Omens"})
	return b
}

// get gives the JSON of an address as a person would read it: the ids of the test become words.
func (b *browseTest) get(t *testing.T, bearer, path string) string {
	t.Helper()
	w := b.send("GET", path, "", "Authorization", bearer)

	if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("GET %s = %d %v %s", path, w.Code, w.Header(), w.Body)
	}

	return b.words(t, w.Body.String())
}

func (b *browseTest) words(t *testing.T, text string) string {
	t.Helper()
	pairs := []string{b.dune, "DUNE", b.omens, "OMENS"}

	for _, table := range []string{"people", "series", "editions"} {
		rows, err := b.db.Query("SELECT id FROM " + table + " ORDER BY rowid")
		storeOK(t, err)

		for i := 1; rows.Next(); i++ {
			var id string
			storeOK(t, rows.Scan(&id))
			pairs = append(pairs, id, fmt.Sprint(table, i))
		}

		storeOK(t, rows.Err())
	}

	return strings.TrimSpace(strings.NewReplacer(pairs...).Replace(text))
}

// wantJSON compares two JSON texts without looking at the order of the fields.
func wantJSON(t *testing.T, got, want string) {
	t.Helper()
	var a, b any
	storeOK(t, json.Unmarshal([]byte(got), &a))

	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatalf("the test has bad JSON: %v\n%s", err, want)
	}

	x, _ := json.MarshalIndent(a, "", " ")
	y, _ := json.MarshalIndent(b, "", " ")

	if string(x) != string(y) {
		t.Errorf("got\n%s\nwant\n%s", x, y)
	}
}

const (
	duneSummary = `"id":"DUNE","libraryId":"l","title":"Dune","subtitle":"","authors":[{"id":"people1","name":"Frank Herbert"}],"series":[{"id":"series1","name":"Dune","number":"1"}],
		"cover":{"key":"abababababababababababababababab","ratio":0.625,"colors":["#112233","#445566","#778899"],"thumbHash":"abc"},"formats":["EPUB"],"addedAt":"2026-12-01T00:01:00Z","missing":false`
	omensSummary = `"id":"OMENS","libraryId":"l","title":"Omens","subtitle":"","authors":[],"series":[],"cover":null,"formats":["EPUB"],"addedAt":"2026-12-01T00:03:00Z","missing":false`
	novelsOwner  = `{"id":"s","libraryId":"l","state":"UNREACHABLE","lastGoodScanAt":"2026-12-28T00:00:00Z","path":"/library/Novels","detail":"cannot open /library/Novels"}`
	novelsReader = `{"id":"s","libraryId":"l","state":"UNREACHABLE","lastGoodScanAt":"2026-12-28T00:00:00Z"}`
	emptyOwner   = `{"id":"t","libraryId":"empty","state":"NEVER_SCANNED","lastGoodScanAt":null,"path":"/library/Empty","detail":""}`
	emptyReader  = `{"id":"t","libraryId":"empty","state":"NEVER_SCANNED","lastGoodScanAt":null}`
)

func TestBooksAnswer(t *testing.T) {
	b := newBrowseTest(t)
	// Both lists say that the storage is off, also for a library without books.
	wantJSON(t, b.get(t, b.anna, "/api/v1/books"), `{"items":[{`+duneSummary+`},{`+omensSummary+`}],"next":null,"sources":[`+emptyOwner+`,`+novelsOwner+`]}`)
	wantJSON(t, b.get(t, b.bob, "/api/v1/books?library=empty"), `{"items":[],"next":null,"sources":[`+emptyReader+`]}`)
	wantJSON(t, b.get(t, b.bob, "/api/v1/books?limit=1&order=added"), `{"items":[{`+omensSummary+`}],"next":"OMENS","sources":[`+emptyReader+`,`+novelsReader+`]}`)
	wantJSON(t, b.get(t, b.bob, "/api/v1/books?limit=1&order=added&after="+b.omens+"&library=&author="), `{"items":[{`+duneSummary+`}],"next":null,"sources":[`+emptyReader+`,`+novelsReader+`]}`)

	const details = `,"description":"Sand.","seriesByHand":false,"language":"","publisher":"","published":"","identifiers":{"isbn":"9780441172719"},"people":[{"id":"people1","name":"Frank Herbert","role":"author"}],"subjects":["Desert"],`
	// This server has no folder for the source "s", so no copy of the file can be made.
	file := `{"id":"file2","position":1,"size":10,"missing":false,"problem":null,"copy":{"state":"FAILED","copied":0,"reason":"storage-off"}`
	wantJSON(t, b.get(t, b.anna, "/api/v1/books/"+b.dune), `{`+duneSummary+details+`"editions":[{"id":"editions1","format":"EPUB","pages":null,"files":[`+file+`,"path":"file2.x"}]}],"sources":[`+novelsOwner+`]}`)
	catalogExec(t, b.db, "UPDATE editions SET page_count = 412; UPDATE files SET meta_error = 'locked by a shop', presence = 'MISSING'")
	wantJSON(t, b.get(t, b.bob, "/api/v1/books/"+b.dune), `{`+strings.Replace(duneSummary, `"missing":false`, `"missing":true`, 1)+details+
		`"editions":[{"id":"editions1","format":"EPUB","pages":412,"files":[{"id":"file2","position":1,"size":10,"missing":true,"problem":"locked by a shop","copy":{"state":"FAILED","copied":0,"reason":"file-missing"}}]}],"sources":[`+novelsReader+`]}`)
	wantProblem(t, b.send("GET", "/api/v1/books/unknown", "", "Authorization", b.anna), 404, "not-found")

	// A file that one scan did not find is not missing yet.
	catalogExec(t, b.db, "UPDATE files SET presence = 'ABSENT_ONCE'")

	if text := b.get(t, b.bob, "/api/v1/books/"+b.dune); strings.Contains(text, `"missing":true`) {
		t.Errorf("after one scan without the file = %s", text)
	}

	// A book without anything has empty lists and never null.
	if text := b.get(t, b.bob, "/api/v1/books/"+b.omens); !strings.Contains(text, `"people":[]`) || !strings.Contains(text, `"subjects":[]`) || !strings.Contains(text, `"identifiers":{}`) {
		t.Errorf("an empty book = %s", text)
	}
}

func TestLibrariesAnswer(t *testing.T) {
	b := newBrowseTest(t)
	empty := `{"id":"empty","name":"Empty","kind":"EBOOK","books":0,"editable":true,"sortBy":"folders","readableFiles":0,"unread":0,"sources":[` + emptyOwner + `]}`
	novels := `{"id":"l","name":"Novels","kind":"EBOOK","books":2,"editable":true,"sortBy":"folders","readableFiles":2,"unread":2,"sources":[` + novelsOwner + `]}`
	wantJSON(t, b.get(t, b.anna, "/api/v1/libraries"), `{"items":[`+empty+`,`+novels+`]}`)
	wantJSON(t, b.get(t, b.anna, "/api/v1/libraries/l"), novels)
	wantJSON(t, b.get(t, b.bob, "/api/v1/libraries/l"), strings.NewReplacer(novelsOwner, novelsReader, `"editable":true`, `"editable":false`, `"readableFiles":2,`, "").Replace(novels))
	wantProblem(t, b.send("GET", "/api/v1/libraries/x", "", "Authorization", b.anna), 404, "not-found")
	wantJSON(t, b.get(t, b.anna, "/api/v1/home"), `{"continue":[],"newest":[{`+omensSummary+`},{`+duneSummary+`}],"libraries":[`+empty+`,`+novels+`]}`)

	for i := range 25 {
		b.shelf.add(t, store.Book{Title: fmt.Sprint("More ", i)})
	}

	var home struct{ Newest []struct{ Title string } }
	storeOK(t, json.Unmarshal([]byte(b.get(t, b.bob, "/api/v1/home")), &home))
	storeWant(t, len(home.Newest), 20)
	storeWant(t, home.Newest[0].Title, "More 24")
}

func TestGroupsAnswer(t *testing.T) {
	b := newBrowseTest(t)
	b.shelf.add(t, store.Book{Title: "More", People: by("Zoe Zed")})
	sources := `"sources":[` + emptyReader + `,` + novelsReader + `]}`
	wantJSON(t, b.get(t, b.bob, "/api/v1/authors?limit=1"), `{"items":[{"id":"people1","name":"Frank Herbert","books":1}],"next":"people1",`+sources)
	wantJSON(t, b.get(t, b.bob, "/api/v1/series"), `{"items":[{"id":"series1","name":"Dune","books":1}],"next":null,`+sources)
	wantJSON(t, b.get(t, b.bob, "/api/v1/authors?library=empty"), `{"items":[],"next":null,"sources":[`+emptyReader+`]}`)
	var author struct{ Items []struct{ ID string } }
	storeOK(t, json.Unmarshal(b.send("GET", "/api/v1/authors", "", "Authorization", b.bob).Body.Bytes(), &author))
	wantJSON(t, b.get(t, b.bob, "/api/v1/books?author="+author.Items[0].ID), `{"items":[{`+duneSummary+`}],"next":null,`+sources)
}

func TestSearchAnswer(t *testing.T) {
	b := newBrowseTest(t)
	const text = "herb-geheim"
	post := func(body string) string {
		t.Helper()
		w := b.send("POST", "/api/v1/search", body, "Authorization", b.bob)
		storeWant(t, w.Code, 200)
		return b.words(t, w.Body.String())
	}

	sources := `"sources":[` + emptyReader + `,` + novelsReader + `]}`
	wantJSON(t, post(`{"text":"herb"}`), `{"books":[{`+duneSummary+`}],"authors":[{"id":"people1","name":"Frank Herbert","books":1}],"series":[],`+sources)
	wantJSON(t, post(`{"text":"dune","library":"empty","limit":5}`), `{"books":[],"authors":[],"series":[],"sources":[`+emptyReader+`]}`)
	wantJSON(t, post(`{"text":"`+text+`"}`), `{"books":[],"authors":[],"series":[],`+sources)

	for _, body := range []string{`{"text":"x","limit":-1}`, `{"text":"x","limit":101}`, `{"q":"x"}`, `{"text":5}`} {
		wantProblem(t, b.send("POST", "/api/v1/search", body, "Authorization", b.bob), 400, "bad-request")
	}

	wantProblem(t, b.send("POST", "/api/v1/search", `{"text":"x","library":"no"}`, "Authorization", b.bob), 404, "not-found")
	// A broken database must not put the text into the log.
	catalogExec(t, b.db, "DROP TABLE book_search")
	wantProblem(t, b.send("POST", "/api/v1/search", `{"text":"`+text+`"}`, "Authorization", b.bob), 500, "internal")

	if log := b.log.String(); strings.Contains(log, "geheim") || !strings.Contains(log, "SQLite error 1") {
		t.Errorf("log = %s, want the reason and not the text", log)
	}
}

func TestQueryParameters(t *testing.T) {
	b := newBrowseTest(t)

	for _, query := range []string{"limit=0", "limit=101", "limit=x", "limit=-1", "limit=1&limit=2", "autor=x", "library=l&library=l", "q=dune", "order=series", "order=best", "limit=1;order=added", "%zz=1"} {
		wantProblem(t, b.send("GET", "/api/v1/books?"+query, "", "Authorization", b.bob), 400, "bad-query")
	}

	for _, path := range []string{"/api/v1/authors?order=title", "/api/v1/series?author=x", "/api/v1/authors?limit=0"} {
		wantProblem(t, b.send("GET", path, "", "Authorization", b.bob), 400, "bad-query")
	}

	for _, path := range []string{"/api/v1/books", "/api/v1/authors", "/api/v1/series"} {
		wantProblem(t, b.send("GET", path+"?after=unknown", "", "Authorization", b.bob), 400, "bad-cursor")
		wantProblem(t, b.send("GET", path+"?library=unknown", "", "Authorization", b.bob), 404, "not-found")
	}

	storeWant(t, b.send("GET", "/api/v1/books?limit=100", "", "Authorization", b.bob).Code, 200)
}

func TestCoverAnswer(t *testing.T) {
	b := newBrowseTest(t)
	key := strings.Repeat("ab", 16)
	folder := filepath.Join(b.dataDir, "derived", "covers", "ab")
	path := "/api/v1/covers/" + key + "/320.jpg"
	wantProblem(t, b.send("GET", path, "", "Authorization", b.bob), 404, "not-found")

	if _, err := os.Stat(filepath.Join(b.dataDir, "derived")); !os.IsNotExist(err) {
		t.Errorf("asking for a cover made a folder: %v", err)
	}

	storeOK(t, os.MkdirAll(folder, 0o755))
	storeOK(t, os.WriteFile(filepath.Join(folder, key+"-320.jpg"), []byte("a picture"), 0o644))
	storeOK(t, os.WriteFile(filepath.Join(b.dataDir, "derived", "secret.jpg"), []byte("secret"), 0o644))
	storeOK(t, os.Mkdir(filepath.Join(folder, key+"-640.jpg"), 0o755))
	w := b.send("GET", path, "", "Authorization", b.bob)
	header := w.Header()
	storeWant(t, []string{w.Body.String(), header.Get("Content-Type"), header.Get("Cache-Control"), header.Get("ETag"), header.Get("Content-Length")},
		[]string{"a picture", "image/jpeg", "private, max-age=31536000, immutable", `"` + key + `-320"`, "9"})
	storeWant(t, b.send("GET", path, "", "Authorization", b.bob, "If-None-Match", `"`+key+`-320"`).Code, http.StatusNotModified)
	storeWant(t, b.send("HEAD", path, "", "Authorization", b.bob).Code, 200)
	wantProblem(t, b.send("GET", path, ""), 401, "sign-in-needed")

	for _, bad := range []string{key + "/160.jpg", key + "/640.jpg", key + "/321.jpg", key + "/320", key + "/320.JPG", key + "/0320.jpg", key + "/+320.jpg", strings.ToUpper(key) + "/320.jpg", key[:31] + "/320.jpg", key + "a/320.jpg", key[:30] + "zz/320.jpg",
		"ab%2f" + key + "/320.jpg", key + "/320.jpg/x", "a/320.jpg"} {
		wantProblem(t, b.send("GET", "/api/v1/covers/"+bad, "", "Authorization", b.bob), 404, "not-found")
	}

	// These files are really there, but their names cannot be keys.
	for _, bad := range []string{strings.Repeat("zz", 16), key + "a", strings.Repeat("g", 32), strings.Repeat("@", 32)} {
		dir := filepath.Join(b.dataDir, "derived", "covers", bad[:2])
		storeOK(t, os.MkdirAll(dir, 0o755))
		storeOK(t, os.WriteFile(filepath.Join(dir, bad+"-320.jpg"), []byte("x"), 0o644))
		wantProblem(t, b.send("GET", "/api/v1/covers/"+bad+"/320.jpg", "", "Authorization", b.bob), 404, "not-found")
	}

	// Go answers these with the shorter address before anybody looks at them. That one does not exist either.
	for _, bad := range []string{"..%2fsecret/320.jpg", key + "/..%2f..%2fsecret.jpg", "../../../secret.jpg", key + "/..%5c..%5csecret.jpg"} {
		if w := b.send("GET", "/api/v1/covers/"+bad, "", "Authorization", b.bob); w.Code == 200 || strings.Contains(w.Body.String(), "secret\n") || w.Body.String() == "secret" {
			t.Errorf("%s = %d %s", bad, w.Code, w.Body)
		}
	}
}
