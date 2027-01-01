package tests

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/7DedSins/Almagest/server/internal/api"
	"github.com/7DedSins/Almagest/server/internal/store"
)

const (
	loginPath       = "/api/v1/auth/login"
	tokenPath       = "/api/v1/auth/token"
	logoutPath      = "/api/v1/auth/logout"
	mePath          = "/api/v1/auth/me"
	passwordPath    = "/api/v1/auth/password"
	credentialsPath = "/api/v1/credentials"
	csrf            = "X-Almagest-CSRF"
)

// cheapHash is a real Argon2id text with the smallest numbers, so a test with many sign-ins stays fast.
func cheapHash(password string) string {
	salt := []byte("somesalt")
	key := argon2.IDKey([]byte(password), salt, 1, 8, 1, 32)
	return "$argon2id$v=19$m=8,t=1,p=1$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(key)
}

func (a *accountTest) addUser(t *testing.T, id, name, role string) {
	t.Helper()
	catalogExec(t, a.db, catalogInsertUser, id, name, cheapHash(testPassword), role, catalogTime, nil)
}

// newSignInTest is a server with the owner Anna.
func newSignInTest(t *testing.T, proxies ...string) *apiTest {
	t.Helper()
	a := newAPITest(t, proxies...)
	a.addUser(t, "u1", "Anna", "owner")
	return a
}

func loginBody(t *testing.T, name, password, label string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"username": name, "password": password, "label": label})
	storeOK(t, err)
	return string(body)
}

// signedIn is the answer to a good sign-in. The times are texts, so the test sees how they are written.
type signedIn struct {
	Token string `json:"token"`
	User  struct {
		ID, Username, Email, Role string
	} `json:"user"`
	Credential credentialAnswer `json:"credential"`
}

type credentialAnswer struct {
	ID, Kind, Label, CreatedAt string
	LastUsedAt, ExpiresAt      *string
	Rights                     []string
	Current                    *bool
}

// decodeAnswer reads an answer and refuses fields that the test does not know.
func decodeAnswer[T any](t *testing.T, w *httptest.ResponseRecorder, status int) T {
	t.Helper()
	var got T

	if w.Code != status || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("answer = %d %v %s, want %d with JSON that is not kept", w.Code, w.Header(), w.Body, status)
	}

	decoder := json.NewDecoder(strings.NewReader(w.Body.String()))
	decoder.DisallowUnknownFields()
	storeOK(t, decoder.Decode(&got))
	return got
}

// token signs in as an app and gives the header for later requests.
func (a *apiTest) token(t *testing.T, name, label string) (bearer, id string) {
	t.Helper()
	got := decodeAnswer[signedIn](t, a.send("POST", tokenPath, loginBody(t, name, testPassword, label)), 201)
	return "Bearer " + got.Token, got.Credential.ID
}

// login signs in as a browser and gives the cookie for later requests.
func (a *apiTest) login(t *testing.T, name string, headers ...string) (cookie *http.Cookie, id string) {
	t.Helper()
	w := a.send("POST", loginPath, loginBody(t, name, testPassword, ""), headers...)
	got := decodeAnswer[signedIn](t, w, 200)
	cookies := w.Result().Cookies()

	if len(cookies) != 1 {
		t.Fatalf("cookies = %v, want one", cookies)
	}

	return cookies[0], got.Credential.ID
}

func pair(c *http.Cookie) string { return c.Name + "=" + c.Value }

func TestAppToken(t *testing.T) {
	a := newSignInTest(t)
	w := a.send("POST", tokenPath, loginBody(t, "ANNA", testPassword, "Galaxy S23"))
	got := decodeAnswer[signedIn](t, w, 201)

	if !regexp.MustCompile(`^alm_app_[A-Z2-7]{26}$`).MatchString(got.Token) || len(w.Result().Cookies()) != 0 {
		t.Fatalf("token = %q, cookies = %v, want a token and no cookie", got.Token, w.Result().Cookies())
	}

	storeWant(t, [3]string{got.User.ID, got.User.Username, got.User.Role}, [3]string{"u1", "Anna", "owner"})
	c := got.Credential

	if c.ID == "" || c.Kind != "app_token" || c.Label != "Galaxy S23" || c.CreatedAt != "2026-12-30T23:30:00Z" || c.LastUsedAt != nil || c.ExpiresAt != nil || c.Current != nil {
		t.Errorf("credential = %+v", c)
	}

	bearer := "Bearer " + got.Token
	me := decodeAnswer[signedIn](t, a.send("GET", mePath, "", "Authorization", bearer), 200)

	if me.Token != "" || me.User != got.User || me.Credential.ID != c.ID || me.Credential.LastUsedAt == nil || *me.Credential.LastUsedAt != "2026-12-30T23:30:00Z" {
		t.Errorf("me = %+v", me)
	}

	// The word Bearer in any capitals is fine. Everything else is not, and a cookie does not help beside a bad header.
	storeWant(t, a.send("GET", mePath, "", "Authorization", "bearer "+got.Token).Code, 200)
	cookie, _ := a.login(t, "Anna")

	for _, bad := range []string{got.Token, "Basic " + got.Token, "Bearer", "Bearer ", bearer + "A", bearer[:len(bearer)-1], strings.ToLower(bearer), "Bearer " + cookie.Value, ""} {
		wantProblem(t, a.send("GET", mePath, "", "Authorization", bad, "Cookie", pair(cookie)), 401, "sign-in-needed")
	}

	// A token is for the header only. In a cookie it is worth nothing.
	wantProblem(t, a.send("GET", mePath, "", "Cookie", "almagest_session="+got.Token), 401, "sign-in-needed")
	wantProblem(t, a.send("GET", mePath+"?token="+got.Token, ""), 401, "sign-in-needed")

	// A token needs no CSRF header, works for years, and ends with the sign-out.
	a.wait(5 * 365 * 24 * time.Hour)
	storeWant(t, a.send("GET", mePath, "", "Authorization", bearer).Code, 200)
	w = a.send("POST", logoutPath, "", "Authorization", bearer)
	storeWant(t, w.Code, 204)
	storeWant(t, len(w.Result().Cookies()), 0)
	wantProblem(t, a.send("GET", mePath, "", "Authorization", bearer), 401, "sign-in-needed")
}

func TestBrowserSession(t *testing.T) {
	a := newSignInTest(t)
	cookie, _ := a.login(t, "Anna")

	if cookie.Name != "almagest_session" || cookie.Path != "/" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Secure ||
		cookie.MaxAge != 365*24*60*60 || cookie.Domain != "" || !regexp.MustCompile(`^alm_web_[A-Z2-7]{26}$`).MatchString(cookie.Value) {
		t.Errorf("cookie = %+v", cookie)
	}

	me := decodeAnswer[signedIn](t, a.send("GET", mePath, "", "Cookie", pair(cookie)), 200)

	if me.Credential.Kind != "session" || me.Credential.Label != "Browser" || me.Credential.ExpiresAt == nil || *me.Credential.ExpiresAt != "2027-12-30T23:30:00Z" {
		t.Errorf("me = %+v", me)
	}

	// Another website can make the browser send a form, but not this header. That counts for every address.
	for _, r := range [][2]string{{"POST", logoutPath}, {"DELETE", credentialsPath + "/x"}, {"POST", credentialsPath}, {"POST", "/api/v1/unknown"}, {"PUT", mePath}} {
		wantProblem(t, a.send(r[0], r[1], "{}", "Cookie", pair(cookie)), 403, "csrf-needed")
		wantProblem(t, a.send(r[0], r[1], "{}", "Cookie", pair(cookie), csrf, ""), 403, "csrf-needed")
	}

	// A second sign-in in the same browser ends the first one, so nothing is left behind.
	second, _ := a.login(t, "Anna", "Cookie", pair(cookie))
	wantProblem(t, a.send("GET", mePath, "", "Cookie", pair(cookie)), 401, "sign-in-needed")
	w := a.send("POST", logoutPath, "", "Cookie", pair(second), csrf, "1")
	storeWant(t, w.Code, 204)

	if gone := w.Result().Cookies(); len(gone) != 1 || gone[0].Name != "almagest_session" || gone[0].MaxAge >= 0 || gone[0].Path != "/" {
		t.Errorf("cookies after the sign-out = %v, want one that removes it", gone)
	}

	wantProblem(t, a.send("GET", mePath, "", "Cookie", pair(second)), 401, "sign-in-needed")
}

// TestSessionEnds: 30 days without use, or one year in any case.
func TestSessionEnds(t *testing.T) {
	a := newSignInTest(t)
	code := func(c *http.Cookie) int { return a.send("GET", mePath, "", "Cookie", pair(c)).Code }
	const day = 24 * time.Hour
	fresh, _ := a.login(t, "Anna")
	a.wait(30*day - time.Millisecond)
	storeWant(t, code(fresh), 200)
	a.wait(30*day - time.Millisecond)
	storeWant(t, code(fresh), 200)
	a.wait(30 * day)
	storeWant(t, code(fresh), 401)

	never, _ := a.login(t, "Anna")
	a.wait(30 * day)
	storeWant(t, code(never), 401)

	used, _ := a.login(t, "Anna")

	for range 18 {
		a.wait(20 * day)
		storeWant(t, code(used), 200)
	}

	// 360 days are over. The year ends on the day, although the browser was used all the time.
	a.wait(5*day - time.Millisecond)
	storeWant(t, code(used), 200)
	a.wait(time.Millisecond)
	storeWant(t, code(used), 401)

	// The next sign-in removes what can no longer be used, and nothing else.
	bearer, _ := a.token(t, "Anna", "phone")
	// Bob is only disabled. His phone works again when he comes back.
	a.addUser(t, "u2", "Bob", "reader")
	a.token(t, "Bob", "phone")
	catalogExec(t, a.db, "UPDATE users SET disabled_at = ? WHERE id = 'u2'", catalogTime)
	a.login(t, "Anna")
	var kinds string
	storeOK(t, a.db.QueryRow("SELECT group_concat(kind, ' ') FROM (SELECT kind FROM credentials ORDER BY kind)").Scan(&kinds))
	storeWant(t, kinds, "app_token app_token session")
	storeWant(t, a.send("GET", mePath, "", "Authorization", bearer).Code, 200)
}

// TestLastUsed: a page with 50 covers must not write to the database 50 times.
func TestLastUsed(t *testing.T) {
	a := newSignInTest(t)
	bearer, id := a.token(t, "Anna", "phone")
	a.token(t, "Anna", "never used")
	used := func() string {
		t.Helper()
		storeWant(t, a.send("GET", mePath, "", "Authorization", bearer).Code, 200)
		var at string
		storeOK(t, a.db.QueryRow("SELECT last_used_at FROM credentials WHERE id = ?", id).Scan(&at))
		snapshotValue(t, a.db.QueryRow("SELECT COUNT(*) FROM credentials WHERE last_used_at IS NULL"), 1)
		return at
	}

	storeWant(t, used(), "2026-12-30T23:30:00.000Z")
	a.wait(5*time.Minute - time.Millisecond)
	storeWant(t, used(), "2026-12-30T23:30:00.000Z")
	a.wait(time.Millisecond)
	storeWant(t, used(), "2026-12-30T23:35:00.000Z")

	// Reading must also work while a scan writes, so no request may wait for the right to write without a reason.
	tx, err := a.db.BeginTx(t.Context(), &sql.TxOptions{})
	storeOK(t, err)
	defer tx.Rollback()
	begin := time.Now()
	storeWant(t, a.send("GET", mePath, "", "Authorization", bearer).Code, 200)

	if took := time.Since(begin); took > 2*time.Second {
		t.Errorf("a request beside a writer took %s", took)
	}
}

func TestCredentialList(t *testing.T) {
	a := newSignInTest(t)
	a.addUser(t, "u2", "Bob", "reader")
	phone, phoneID := a.token(t, "Anna", "phone")
	a.wait(time.Second)
	cookie, sessionID := a.login(t, "Anna")
	bob, bobID := a.token(t, "Bob", "Bob's phone")
	list := func(headers ...string) string {
		t.Helper()
		got := decodeAnswer[struct{ Items []credentialAnswer }](t, a.send("GET", credentialsPath, "", headers...), 200)
		var text []string

		for _, c := range got.Items {
			mark := ""

			if c.Current == nil {
				t.Errorf("%s: no word about being the current one", c.Label)
			} else if *c.Current {
				mark = "*"
			}

			text = append(text, c.Label+mark)
		}

		return strings.Join(text, ", ")
	}

	storeWant(t, list("Cookie", pair(cookie)), "Browser*, phone")
	storeWant(t, list("Authorization", phone), "Browser, phone*")
	storeWant(t, list("Authorization", bob), "Bob's phone*")

	// Nobody can end the device of somebody else, or find out that it exists.
	for _, id := range []string{bobID, "unknown"} {
		wantProblem(t, a.send("DELETE", credentialsPath+"/"+id, "", "Authorization", phone), 404, "not-found")
	}

	storeWant(t, a.send("DELETE", credentialsPath+"/"+phoneID, "", "Cookie", pair(cookie), csrf, "1").Code, 204)
	wantProblem(t, a.send("GET", mePath, "", "Authorization", phone), 401, "sign-in-needed")
	storeWant(t, list("Cookie", pair(cookie)), "Browser*")
	storeWant(t, a.send("DELETE", credentialsPath+"/"+sessionID, "", "Cookie", pair(cookie), csrf, "1").Code, 204)
	wantProblem(t, a.send("GET", mePath, "", "Cookie", pair(cookie)), 401, "sign-in-needed")
	storeWant(t, a.send("GET", mePath, "", "Authorization", bob).Code, 200)
	storeWant(t, a.send("POST", logoutPath, "", "Authorization", bob).Code, 204)
	wantProblem(t, a.send("GET", mePath, "", "Authorization", bob), 401, "sign-in-needed")
}

func TestScanToken(t *testing.T) {
	a := newSignInTest(t)
	a.addUser(t, "u2", "Bob", "reader")
	owner, _ := a.token(t, "Anna", "phone")
	reader, _ := a.token(t, "Bob", "phone")
	body := `{"kind":"scan_token","label":"upload watcher"}`
	wantProblem(t, a.send("POST", credentialsPath, body, "Authorization", reader), 403, "not-allowed")

	for _, kind := range []string{"", "app_token", "session", "password"} {
		wantProblem(t, a.send("POST", credentialsPath, `{"kind":"`+kind+`","label":"x"}`, "Authorization", owner), 422, "bad-kind")
	}

	wantProblem(t, a.send("POST", credentialsPath, `{"kind":"scan_token","label":""}`, "Authorization", owner), 422, "bad-label")
	got := decodeAnswer[signedIn](t, a.send("POST", credentialsPath, body, "Authorization", owner), 201)

	if !strings.HasPrefix(got.Token, "alm_scan_") || got.Credential.Kind != "scan_token" || got.Credential.Label != "upload watcher" || got.Credential.ExpiresAt != nil {
		t.Errorf("scan token = %+v", got)
	}

	// It can do nothing but scan: no address of today.
	scan := "Bearer " + got.Token

	for _, route := range a.server.Routes() {
		if route.Access != api.Public && route.Access != api.Scan && route.Access != api.AppPassword {
			wantProblem(t, a.send(route.Method, strings.ReplaceAll(route.Path, "{id}", "x"), "{}", "Authorization", scan), 403, "not-allowed")
		}
	}
}

// TestAccessTable tries each kind of address with each kind of visitor.
func TestAccessTable(t *testing.T) {
	a := newSignInTest(t)
	a.addUser(t, "u2", "Bob", "reader")
	owner, _ := a.token(t, "Anna", "phone")
	reader, _ := a.token(t, "Bob", "phone")
	scan := "Bearer " + decodeAnswer[signedIn](t, a.send("POST", credentialsPath, `{"kind":"scan_token","label":"x"}`, "Authorization", owner), 201).Token
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	a.table(
		api.Route{Method: "GET", Path: "/api/public", Access: api.Public, Handler: ok},
		api.Route{Method: "GET", Path: "/api/signedin", Access: api.SignedIn, Handler: ok},
		api.Route{Method: "GET", Path: "/api/owner", Access: api.Owner, Handler: ok},
		api.Route{Method: "DELETE", Path: "/api/owner", Access: api.Owner, Handler: ok},
		api.Route{Method: "GET", Path: "/api/scan", Access: api.Scan, Handler: ok},
		api.Route{Method: "GET", Path: "/api/closed", Handler: ok},
		api.Route{Method: "GET", Path: "/api/strange", Access: 99, Handler: ok},
	)

	for path, want := range map[string][4]int{
		// stranger, owner, reader, scan token
		"/api/public": {204, 204, 204, 204}, "/api/signedin": {401, 204, 204, 403}, "/api/owner": {401, 204, 403, 403}, "/api/scan": {401, 204, 403, 204},
		"/api/closed": {401, 404, 404, 404}, "/api/strange": {401, 404, 404, 404}, "/api/unknown": {401, 404, 404, 404}, "/api": {401, 404, 404, 404},
	} {
		got := [4]int{a.send("GET", path, "").Code}

		for i, bearer := range []string{owner, reader, scan} {
			got[i+1] = a.send("GET", path, "", "Authorization", bearer).Code
		}

		if got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}

	// A wrong method is only told to people who are signed in.
	wantProblem(t, a.send("POST", "/api/owner", ""), 401, "sign-in-needed")
	w := a.send("POST", "/api/owner", "", "Authorization", owner)
	storeWant(t, w.Header().Get("Allow"), "DELETE, GET, HEAD")
	wantProblem(t, w, 405, "method-not-allowed")
	wantProblem(t, a.send("POST", "/api/public", ""), 405, "method-not-allowed")
	wantProblem(t, a.send("POST", "/api/closed", "", "Authorization", owner), 404, "not-found")
	wantProblem(t, a.send("GET", "/api/unknown", "", "Authorization", owner), 404, "not-found")
}

func TestWrongPassword(t *testing.T) {
	a := newSignInTest(t)
	catalogExec(t, a.db, catalogInsertUser, "u3", "gone", cheapHash(testPassword), "reader", catalogTime, catalogTime)
	var answers []string

	for _, path := range []string{loginPath, tokenPath} {
		for _, body := range []string{loginBody(t, "Anna", "wrong password", "x"), loginBody(t, "Anna", "", "x"), loginBody(t, "nobody", testPassword, "x"),
			loginBody(t, "", testPassword, "x"), loginBody(t, "gone", testPassword, "x")} {
			w := a.send("POST", path, body)
			answers = append(answers, w.Body.String())
			storeWant(t, len(w.Result().Cookies()), 0)
			wantProblem(t, w, 403, "wrong-password")
		}
	}

	for _, answer := range answers {
		if answer != answers[0] {
			t.Errorf("answers differ: %s and %s", answer, answers[0])
		}
	}

	var count int
	storeOK(t, a.db.QueryRow("SELECT COUNT(*) FROM credentials").Scan(&count))
	storeWant(t, count, 0)

	// The time must not tell either whether a name exists. Today's numbers need far longer than the cheap hash of Anna.
	begin := time.Now()
	a.s.SignIn(t.Context(), "nobody", testPassword, store.KindAppToken, "x")

	if took := time.Since(begin); took < 20*time.Millisecond {
		t.Errorf("an unknown name took %s, want the time of a real password", took)
	}
}

func TestSignInLabels(t *testing.T) {
	a := newSignInTest(t)

	for name, label := range map[string]string{"empty": "", "spaces": "   ", "101 letters": strings.Repeat("a", 101), "a line end": "a\nb", "invisible": "a\u200bb"} {
		wantProblem(t, a.send("POST", tokenPath, loginBody(t, "Anna", testPassword, label)), 422, "bad-label")

		if name != "empty" {
			wantProblem(t, a.send("POST", loginPath, loginBody(t, "Anna", testPassword, label)), 422, "bad-label")
		}
	}

	a.token(t, "Anna", strings.Repeat("\u00e4", 100))
}

func TestChangePassword(t *testing.T) {
	a := newSignInTest(t)
	phone, _ := a.token(t, "Anna", "phone")
	here, _ := a.login(t, "Anna")
	other, _ := a.login(t, "Anna")
	next := "next " + testPassword
	body := func(old, new string) string { return `{"oldPassword":"` + old + `","newPassword":"` + new + `"}` }
	change := func(old, new string) *httptest.ResponseRecorder {
		return a.send("POST", passwordPath, body(old, new), "Cookie", pair(here), csrf, "1")
	}

	wantProblem(t, change("wrong password", next), 403, "wrong-password")
	wantProblem(t, change(testPassword, "short"), 422, "bad-password")
	wantProblem(t, change(testPassword, "aNNa"), 422, "bad-password")
	storeWant(t, a.send("GET", mePath, "", "Cookie", pair(other)).Code, 200)
	storeWant(t, change(testPassword, next).Code, 204)

	// This browser and the apps stay. The other browser is out.
	storeWant(t, a.send("GET", mePath, "", "Cookie", pair(here)).Code, 200)
	storeWant(t, a.send("GET", mePath, "", "Authorization", phone).Code, 200)
	wantProblem(t, a.send("GET", mePath, "", "Cookie", pair(other)), 401, "sign-in-needed")
	wantProblem(t, a.send("POST", loginPath, loginBody(t, "Anna", testPassword, "")), 403, "wrong-password")
	storeWant(t, a.send("POST", loginPath, loginBody(t, "Anna", next, "")).Code, 200)

	if log := a.log.String(); !strings.Contains(log, "password changed") || strings.Contains(log, testPassword) || strings.Contains(strings.ToLower(log), "anna") || strings.Contains(log, "alm_") {
		t.Errorf("log = %s, want the change and no secret", log)
	}
}

func TestResetPassword(t *testing.T) {
	a := newSignInTest(t)
	a.addUser(t, "u2", "Bob", "reader")
	phone, _ := a.token(t, "Anna", "phone")
	bob, _ := a.token(t, "Bob", "phone")
	cookie, _ := a.login(t, "Anna")
	catalogExec(t, a.db, "UPDATE users SET disabled_at = ? WHERE id = 'u1'", catalogTime)
	wantProblem(t, a.send("GET", mePath, "", "Authorization", phone), 401, "sign-in-needed")
	name, password, err := a.s.ResetPassword(t.Context())
	storeOK(t, err)
	storeWant(t, name, "Anna")

	if !regexp.MustCompile(`^[A-Z2-7]{5}(-[A-Z2-7]{5}){3}$`).MatchString(password) {
		t.Errorf("new password = %q", password)
	}

	wantProblem(t, a.send("GET", mePath, "", "Authorization", phone), 401, "sign-in-needed")
	wantProblem(t, a.send("GET", mePath, "", "Cookie", pair(cookie)), 401, "sign-in-needed")
	storeWant(t, a.send("GET", mePath, "", "Authorization", bob).Code, 200)
	storeWant(t, a.send("POST", loginPath, loginBody(t, "Anna", password, "")).Code, 200)
	wantProblem(t, a.send("POST", loginPath, loginBody(t, "Anna", testPassword, "")), 403, "wrong-password")

	empty := newAccountTest(t)

	if _, _, err := empty.s.ResetPassword(t.Context()); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("reset without an owner = %v, want ErrNotFound", err)
	}
}

// TestSignInRaces: the password changes while a sign-in or another change is still calculating with the old one.
func TestSignInRaces(t *testing.T) {
	a := newSignInTest(t)
	s := store.NewAccounts(a.db)
	user, hash, err := s.UserByName(t.Context(), "anna")
	storeOK(t, err)
	storeOK(t, s.ChangePassword(t.Context(), user.ID, hash, "new hash", ""))
	c := store.Credential{UserID: user.ID, Kind: store.KindAppToken, Label: "late", CreatedAt: a.now()}

	if _, err := s.AddCredential(t.Context(), c, "secret", hash); !errors.Is(err, store.ErrNoCredential) {
		t.Errorf("AddCredential with the old password = %v, want ErrNoCredential", err)
	}

	if err := s.ChangePassword(t.Context(), user.ID, hash, "newer hash", ""); !errors.Is(err, store.ErrNoCredential) {
		t.Errorf("ChangePassword from the old password = %v, want ErrNoCredential", err)
	}

	catalogExec(t, a.db, "UPDATE users SET disabled_at = ?", catalogTime)

	if _, err := s.AddCredential(t.Context(), c, "secret", "new hash"); !errors.Is(err, store.ErrNoCredential) {
		t.Errorf("AddCredential of a disabled user = %v, want ErrNoCredential", err)
	}

	if _, _, err := s.UserByName(t.Context(), "anna"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("UserByName of a disabled user = %v, want ErrNotFound", err)
	}
}

// TestSecretsAreHashes: whoever copies the database cannot sign in with it.
func TestSecretsAreHashes(t *testing.T) {
	a := newSignInTest(t)
	bearer, _ := a.token(t, "Anna", "phone")
	cookie, _ := a.login(t, "Anna")
	var saved string
	storeOK(t, a.db.QueryRow("SELECT group_concat(secret_hash || ' ' || label || ' ' || scopes) FROM credentials").Scan(&saved))

	if strings.Contains(saved, strings.TrimPrefix(bearer, "Bearer ")) || strings.Contains(saved, cookie.Value) || len(saved) < 128 {
		t.Errorf("saved = %s, want two hashes and no secret", saved)
	}

	if _, _, err := a.s.Use(t.Context(), saved[:64]); !errors.Is(err, store.ErrNoCredential) {
		t.Errorf("the saved hash as a secret = %v, want ErrNoCredential", err)
	}
}
