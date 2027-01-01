package tests

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/store"
)

var appPasswordPattern = regexp.MustCompile(`^[a-hj-km-np-z2-9]{4}(-[a-hj-km-np-z2-9]{4}){3}$`)

func basic(name, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(name+":"+password))
}

// appPassword makes an app password over the API, as the settings page does.
func (a *apiTest) appPassword(t *testing.T, bearer, label string) (password, id string) {
	t.Helper()
	w := a.send("POST", "/api/v1/credentials", `{"kind":"app_password","label":"`+label+`"}`, "Authorization", bearer)
	var made struct {
		Token      string
		Credential struct{ ID, Kind, Label string }
	}

	if w.Code != 201 {
		t.Fatalf("making an app password = %d %s", w.Code, w.Body)
	}

	storeOK(t, json.Unmarshal(w.Body.Bytes(), &made))

	if !appPasswordPattern.MatchString(made.Token) || made.Credential.Kind != "app_password" || made.Credential.Label != label {
		t.Fatalf("app password = %s", w.Body)
	}

	return made.Token, made.Credential.ID
}

func wantAppPasswordNeeded(t *testing.T, what string, w *httptest.ResponseRecorder) {
	t.Helper()

	if w.Code != 401 || w.Header().Get("WWW-Authenticate") != `Basic realm="Almagest", charset="UTF-8"` || w.Header().Get("Location") != "" {
		t.Errorf("%s = %d %v, want 401 that asks for Basic", what, w.Code, w.Header())
	}
}

func TestAppPassword(t *testing.T) {
	b := newBrowseTest(t)
	password, id := b.appPassword(t, b.bob, "e-reader")
	const catalog = "/opds/v1.2/catalog"
	open := func(name, password string) *httptest.ResponseRecorder {
		return b.send("GET", catalog, "", "Authorization", basic(name, password))
	}

	for _, good := range [][2]string{{"Bob", password}, {"BOB", strings.ToUpper(password)}, {"bob", strings.ReplaceAll(password, "-", "")}} {
		if w := open(good[0], good[1]); w.Code != 200 {
			t.Fatalf("%v = %d %s", good, w.Code, w.Body)
		}
	}

	// An app password opens the catalog and nothing else.
	for _, line := range []string{"GET /api/v1/home", "GET /api/v1/auth/me", "GET /api/v1/credentials", "GET /api/v1/books", "POST /api/v1/scans", "GET /api/v1/nothing", "DELETE /api/v1/home"} {
		method, path, _ := strings.Cut(line, " ")

		for _, header := range []string{basic("Bob", password), "Bearer " + password, "Bearer " + strings.ReplaceAll(password, "-", "")} {
			if w := b.send(method, path, "{}", "Authorization", header); w.Code != 401 {
				t.Errorf("%s with an app password = %d", line, w.Code)
			}
		}
	}

	if w := b.send("GET", "/api/v1/home", "", "Cookie", "almagest_session="+strings.ReplaceAll(password, "-", "")); w.Code != 401 {
		t.Errorf("an app password as a cookie = %d", w.Code)
	}

	// Other sign-ins do not open the catalog.
	token := strings.TrimPrefix(b.bob, "Bearer ")
	cookie, _ := b.login(t, "Bob")

	for what, headers := range map[string][]string{
		"no sign-in":            nil,
		"another user name":     {"Authorization", basic("Anna", password)},
		"a wrong password":      {"Authorization", basic("Bob", "aaaa-bbbb-cccc-dddd")},
		"an app token as Basic": {"Authorization", basic("Bob", token)},
		"a session as Basic":    {"Authorization", basic("Bob", cookie.Value)},
		"a bearer token":        {"Authorization", b.bob},
		"a cookie":              {"Cookie", "almagest_session=" + cookie.Value},
		"the account password":  {"Authorization", basic("Bob", testPassword)},
	} {
		wantAppPasswordNeeded(t, what, b.send("GET", catalog, "", headers...))
	}

	// The wrong ones above came from one address. The next checks come from another, so the limit plays no part.
	from := []string{"from", "198.51.100.7:999"}

	if w := b.send("DELETE", "/api/v1/credentials/"+id, "", "Authorization", b.bob); w.Code != 204 {
		t.Fatalf("ending = %d", w.Code)
	}

	wantAppPasswordNeeded(t, "an ended app password", b.send("GET", catalog, "", append(from, "Authorization", basic("Bob", password))...))

	if strings.Contains(strings.ToLower(b.log.String()), password) || strings.Contains(b.log.String(), strings.ReplaceAll(password, "-", "")) {
		t.Errorf("the log has the app password:\n%s", b.log.String())
	}
}

func TestWhoMakesAppPasswords(t *testing.T) {
	b := newBrowseTest(t)
	w := b.send("POST", "/api/v1/credentials", `{"kind":"scan_token","label":"s"}`, "Authorization", b.bob)
	wantNoFile(t, w, 403, "not-allowed")
	w = b.send("POST", "/api/v1/credentials", `{"kind":"scan_token","label":"s"}`, "Authorization", b.anna)
	var scan struct{ Token string }
	storeOK(t, json.Unmarshal(w.Body.Bytes(), &scan))
	w = b.send("POST", "/api/v1/credentials", `{"kind":"app_password","label":"s"}`, "Authorization", "Bearer "+scan.Token)

	if w.Code != 403 {
		t.Errorf("a scan token makes an app password: %d", w.Code)
	}

	wantNoFile(t, b.send("POST", "/api/v1/credentials", `{"kind":"app_password","label":""}`, "Authorization", b.bob), 422, "bad-label")
	wantNoFile(t, b.send("POST", "/api/v1/credentials", `{"kind":"session","label":"s"}`, "Authorization", b.bob), 422, "bad-kind")
	one, _ := b.appPassword(t, b.anna, "one")
	two, _ := b.appPassword(t, b.anna, "two")

	if one == two {
		t.Error("two app passwords are the same")
	}

	// Blocking a reader ends the app password too.
	password, _ := b.appPassword(t, b.bob, "e-reader")

	if w := b.send("PATCH", "/api/v1/users/u2", `{"blocked":true}`, "Authorization", b.anna); w.Code != 200 {
		t.Fatalf("block = %d %s", w.Code, w.Body)
	}

	wantAppPasswordNeeded(t, "a blocked reader", b.send("GET", "/opds/v1.2/catalog", "", "Authorization", basic("Bob", password)))
}

func TestWrongAppPasswordsAreCountedApart(t *testing.T) {
	b := newBrowseTest(t)
	password, _ := b.appPassword(t, b.bob, "e-reader")
	get := func(secret string, headers ...string) *httptest.ResponseRecorder {
		return b.send("GET", "/opds/v1.2/catalog", "", append([]string{"Authorization", basic("Bob", secret)}, headers...)...)
	}

	// An app that asks for 40 covers at once is not guessing.
	for range 40 {
		if w := get(password); w.Code != 200 {
			t.Fatalf("a right password = %d", w.Code)
		}
	}

	// A request without a password is the usual first question of an app.
	for range 20 {
		b.send("GET", "/opds/v1.2/catalog", "")
	}

	for i := range 10 {
		if w := get("aaaa-bbbb-cccc-dddd"); w.Code != 401 {
			t.Fatalf("wrong try %d = %d", i, w.Code)
		}
	}

	for _, secret := range []string{"aaaa-bbbb-cccc-dddd", password} {
		w := get(secret)

		if w.Code != 429 || w.Header().Get("Retry-After") == "" {
			t.Fatalf("after 10 wrong tries = %d %v", w.Code, w.Header())
		}
	}

	if w := get(password, "from", "198.51.100.7:999"); w.Code != 200 {
		t.Errorf("from another address = %d", w.Code)
	}

	// The web sign-in from the same address still works, and its wrong tries do not stop the apps of another one.
	if w := b.send("POST", "/api/v1/auth/login", loginBody(t, "Bob", testPassword, "")); w.Code != 200 {
		t.Errorf("web sign-in = %d %s", w.Code, w.Body)
	}

	b.wait(15 * time.Minute)

	if w := get(password); w.Code != 200 {
		t.Errorf("after the pause = %d", w.Code)
	}
}

func TestCatalogAsksForThePasswordEverywhere(t *testing.T) {
	b := newBrowseTest(t)
	password, _ := b.appPassword(t, b.anna, "e-reader")
	mine := []string{"Authorization", basic("Anna", password)}

	for _, path := range []string{"/opds", "/opds/", "/opds/v1.2", "/opds/v1.2/nothing", "/opds/v2/catalog", "/opds/v1.2/search?q=dune"} {
		wantAppPasswordNeeded(t, path, b.send("GET", path, ""))

		if w := b.send("GET", path, "", mine...); w.Code != 404 {
			t.Errorf("%s = %d, want 404", path, w.Code)
		}
	}

	wantAppPasswordNeeded(t, "POST", b.send("POST", "/opds/v1.2/catalog", ""))

	if w := b.send("POST", "/opds/v1.2/catalog", "", mine...); w.Code != 405 || w.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST = %d %v", w.Code, w.Header())
	}

	if w := b.send("GET", "/opds/v1.2/catalog", "", append(mine, "X-Forwarded-For", "203.0.113.9")...); w.Code != 403 {
		t.Errorf("through a proxy that is not named = %d", w.Code)
	}

	if w := b.send("GET", "/opdsx", ""); w.Code == 401 {
		t.Error("/opdsx is a page and not the catalog")
	}

	empty := newAPITest(t)
	wantAppPasswordNeeded(t, "before the first account", empty.send("GET", "/opds/v1.2/catalog", ""))
}

type feed struct {
	XMLName xml.Name   `xml:"http://www.w3.org/2005/Atom feed"`
	ID      string     `xml:"id"`
	Title   string     `xml:"title"`
	Updated string     `xml:"updated"`
	Links   []feedLink `xml:"link"`
	Entries []struct {
		ID      string     `xml:"id"`
		Title   string     `xml:"title"`
		Updated string     `xml:"updated"`
		Content string     `xml:"content"`
		Authors []string   `xml:"author>name"`
		Links   []feedLink `xml:"link"`
	} `xml:"entry"`
}

type feedLink struct {
	Rel    string `xml:"rel,attr"`
	Href   string `xml:"href,attr"`
	Type   string `xml:"type,attr"`
	Length string `xml:"length,attr"`
}

func (f feed) titles() string {
	var titles []string

	for _, entry := range f.Entries {
		titles = append(titles, entry.Title)
	}

	return strings.Join(titles, " | ")
}

// link gives the address of the first link with this rel.
func link(links []feedLink, rel string) string {
	for _, l := range links {
		if l.Rel == rel {
			return l.Href
		}
	}

	return ""
}

// entry gives the address behind the entry with this title.
func (f feed) entry(t *testing.T, title string) string {
	t.Helper()

	for _, entry := range f.Entries {
		if entry.Title == title {
			return entry.Links[0].Href
		}
	}

	t.Fatalf("no entry %q in %q", title, f.titles())

	return ""
}

// readFeed asks for a feed and checks what every feed must have.
func (a *apiTest) readFeed(t *testing.T, auth, path, kind string) feed {
	t.Helper()
	w := a.send("GET", path, "", "Authorization", auth)

	if w.Code != 200 || w.Header().Get("Content-Type") != "application/atom+xml;profile=opds-catalog;kind="+kind || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("GET %s = %d %v %s", path, w.Code, w.Header(), w.Body)
	}

	text := w.Body.String()

	if !strings.HasPrefix(text, "<?xml") || strings.Contains(text, "<!") {
		t.Fatalf("GET %s: a DOCTYPE or no XML head:\n%s", path, text)
	}

	var f feed
	storeOK(t, xml.Unmarshal(w.Body.Bytes(), &f))

	if f.ID == "" || f.Title == "" || link(f.Links, "start") != "/opds/v1.2/catalog" || link(f.Links, "self") == "" {
		t.Fatalf("GET %s: %+v", path, f)
	}

	if _, err := time.Parse(time.RFC3339, f.Updated); err != nil {
		t.Fatalf("GET %s: updated %q", path, f.Updated)
	}

	links := f.Links

	for _, entry := range f.Entries {
		if entry.ID == "" {
			t.Fatalf("GET %s: an entry without id", path)
		}

		links = append(links, entry.Links...)
	}

	for _, l := range links {
		if !strings.HasPrefix(l.Href, "/opds/") {
			t.Fatalf("GET %s: a link that leaves the catalog: %q", path, l.Href)
		}
	}

	return f
}

func TestCatalogFeeds(t *testing.T) {
	b := newBrowseTest(t)
	// Three more books: a digit, a small letter, and a letter with an accent.
	b.shelf.add(t, store.Book{Title: "1984 <&> \x01\"Notes\"", People: by("George Orwell")})
	nextMillisecond()
	alpha := b.shelf.add(t, store.Book{Title: "alpha", People: by("émile Zola")})
	nextMillisecond()
	b.shelf.add(t, store.Book{Title: "Éclair", Series: []store.Series{{Name: "Dune", Number: "0.5"}}})
	password, _ := b.appPassword(t, b.bob, "e-reader")
	auth := basic("Bob", password)
	nav := func(path string) feed { return b.readFeed(t, auth, path, "navigation") }
	books := func(path string) feed { return b.readFeed(t, auth, path, "acquisition") }

	start := nav("/opds/v1.2/catalog")

	if got := start.titles(); got != "Recently added | All books | Authors | Series | Libraries" {
		t.Fatalf("catalog = %q", got)
	}

	for _, entry := range start.Entries {
		if link(entry.Links, "subsection") == "" || entry.Links[0].Type == "" {
			t.Errorf("catalog entry %q: %+v", entry.Title, entry.Links)
		}
	}

	if got := books(start.entry(t, "Recently added")).Entries[0].Title; got != "Éclair" {
		t.Errorf("newest = %q", got)
	}

	letters := nav(start.entry(t, "All books"))

	if got := letters.titles(); got != "# | A | D | O | É" {
		t.Fatalf("letters = %q", got)
	}

	for letter, want := range map[string]string{"#": "1984 <&> �\"Notes\"", "A": "alpha", "D": "Dune", "É": "Éclair"} {
		if got := books(letters.entry(t, letter)).titles(); got != want {
			t.Errorf("letter %s = %q, want %q", letter, got, want)
		}
	}

	b.shelf.add(t, store.Book{Title: "Dust"})
	first := books("/opds/v1.2/books?letter=D&limit=1")
	second := books(link(first.Links, "next"))

	if first.titles() != "Dune" || second.titles() != "Dust" || link(second.Links, "next") != "" {
		t.Errorf("pages of the letter D = %q then %q, next %q", first.titles(), second.titles(), link(second.Links, "next"))
	}

	catalogExec(t, b.db, "DELETE FROM books WHERE title = 'Dust'")

	if got := books("/opds/v1.2/books?letter=Z").titles(); got != "" {
		t.Errorf("a letter without books = %q", got)
	}

	if got := len(books("/opds/v1.2/books").Entries); got != 5 {
		t.Errorf("all books = %d", got)
	}

	// Pages: two books each, followed by their next links until the end.
	var all []string

	for path, pages := "/opds/v1.2/books?limit=2", 0; path != ""; pages++ {
		page := books(path)

		for _, entry := range page.Entries {
			all = append(all, entry.Title)
		}

		path = link(page.Links, "next")

		if pages > 3 {
			t.Fatalf("the pages do not end: %q", all)
		}
	}

	if len(all) != 5 {
		t.Errorf("paged = %q", all)
	}

	authorLetters := nav(start.entry(t, "Authors"))

	if got := authorLetters.titles(); got != "H | O | Z" && got != "H | O | É | Z" {
		t.Fatalf("author letters = %q", got)
	}

	herberts := nav(authorLetters.entry(t, "H"))

	if got := herberts.titles(); got != "Frank Herbert" {
		t.Fatalf("authors with H = %q", got)
	}

	if f := books(herberts.entry(t, "Frank Herbert")); f.titles() != "Dune" || f.Title != "Frank Herbert" {
		t.Errorf("books of Herbert = %q %q", f.Title, f.titles())
	}

	series := nav(start.entry(t, "Series"))

	if f := books(series.entry(t, "Dune")); f.titles() != "Éclair | Dune" || f.Title != "Dune" || f.Entries[0].Content != "Dune, book 0.5" {
		t.Errorf("series = %q %q %+v", f.Title, f.titles(), f.Entries)
	}

	libraries := nav(start.entry(t, "Libraries"))

	if got := libraries.titles(); got != "Empty | Novels" {
		t.Fatalf("libraries = %q", got)
	}

	if f := books(libraries.entry(t, "Novels")); len(f.Entries) != 5 || f.Title != "Novels" {
		t.Errorf("Novels = %q %q", f.Title, f.titles())
	}

	if f := books(libraries.entry(t, "Empty")); f.titles() != "" {
		t.Errorf("Empty = %q", f.titles())
	}

	for _, path := range []string{"/opds/v1.2/authors/nobody", "/opds/v1.2/series/nothing", "/opds/v1.2/libraries/nothing"} {
		if w := b.send("GET", path, "", "Authorization", auth); w.Code != 404 {
			t.Errorf("%s = %d", path, w.Code)
		}
	}

	// A hidden book is in no feed.
	catalogExec(t, b.db, "UPDATE books SET hidden_at = ? WHERE id = ?", catalogTime, alpha)

	if got := nav("/opds/v1.2/letters").titles(); got != "# | D | O | É" {
		t.Errorf("letters after hiding = %q", got)
	}
}

// What an app does the first time: it finds the book in the catalog and takes it, although it is not copied yet.
func TestCatalogDownload(t *testing.T) {
	d := newDownloadTest(t, map[string]string{"Notes.kfx": content('k', 200_000), "dune.epub": goodBook})
	password, _ := d.appPassword(t, d.bob, "e-reader")
	auth := basic("Bob", password)
	newest := d.readFeed(t, auth, "/opds/v1.2/new", "acquisition")
	found := map[string]bool{}

	for _, entry := range newest.Entries {
		for _, l := range entry.Links {
			if l.Rel != "http://opds-spec.org/acquisition" {
				w := d.send("GET", l.Href, "", "Authorization", auth)

				if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || l.Type != "image/jpeg" {
					t.Errorf("cover %s = %d %v", l.Href, w.Code, w.Header())
				}

				wantAppPasswordNeeded(t, "cover", d.send("GET", l.Href, ""))
				continue
			}

			found[l.Type] = true
			wantAppPasswordNeeded(t, "download", d.send("GET", l.Href, ""))
			w := d.send("GET", l.Href, "", "Authorization", auth)

			if w.Code != http.StatusOK || w.Header().Get("Content-Type") != l.Type || w.Header().Get("Content-Disposition") == "" || w.Header().Get("Content-Length") != l.Length {
				t.Fatalf("download %s = %d %v, feed says %s bytes", l.Href, w.Code, w.Header(), l.Length)
			}
		}
	}

	if !found["application/octet-stream"] || !found["application/epub+zip"] {
		t.Fatalf("types in the feed: %v, feed %+v", found, newest)
	}
}

// The kind of a sign-in decides, also when its secret looks like an app password. Real tokens have capitals, and this one does not.
func TestOnlyAnAppPasswordOpensTheCatalog(t *testing.T) {
	b := newBrowseTest(t)
	const secret = "abcdefghjkmnpqrs"
	sum := sha256.Sum256([]byte(secret))

	for _, kind := range []string{"app_token", "scan_token", "session", "app_password"} {
		catalogExec(t, b.db, "DELETE FROM credentials WHERE id = 'planted'")
		catalogExec(t, b.db, "INSERT INTO credentials (id, user_id, kind, secret_hash, label, created_at, expires_at) VALUES ('planted', 'u2', ?, ?, 'x', ?, ?)",
			kind, hex.EncodeToString(sum[:]), "2026-12-30T23:00:00.000Z", "2027-12-30T23:00:00.000Z")
		w := b.send("GET", "/opds/v1.2/catalog", "", "Authorization", basic("Bob", secret), "from", "198.51.100."+strconv.Itoa(len(kind))+":1")

		if want := kind == "app_password"; (w.Code == 200) != want {
			t.Errorf("%s = %d", kind, w.Code)
		}
	}
}
