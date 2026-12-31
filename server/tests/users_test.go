package tests

import (
	"errors"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/account"
	"github.com/7DedSins/Almagest/server/internal/store"
)

const usersPath = "/api/v1/users"

// userAnswer is one line in the list of accounts.
type userAnswer struct {
	ID, Username, Role, CreatedAt string
	Blocked                       bool
}

// madeAnswer is what the owner gets once: the account and its password.
type madeAnswer struct {
	User     userAnswer
	Password string
}

// usersTest is a server with the owner Anna, who is signed in as an app.
type usersTest struct {
	*apiTest
	anna string
}

func newUsersTest(t *testing.T) *usersTest {
	t.Helper()
	u := &usersTest{apiTest: newSignInTest(t)}
	u.anna, _ = u.token(t, "Anna", "phone")
	return u
}

func (u *usersTest) ask(method, path, body string) *httptest.ResponseRecorder {
	return u.send(method, path, body, "Authorization", u.anna)
}

// list gives "Anna owner, Bob reader, Cleo reader blocked".
func (u *usersTest) list(t *testing.T) string {
	t.Helper()
	var lines []string

	for _, user := range decodeAnswer[struct{ Items []userAnswer }](t, u.ask("GET", usersPath, ""), 200).Items {
		line := user.Username + " " + user.Role

		if user.Blocked {
			line += " blocked"
		}

		lines = append(lines, line)
	}

	return strings.Join(lines, ", ")
}

// reader makes a reader who can sign in with testPassword. Making a real password for each test would be slow.
func (u *usersTest) reader(t *testing.T, id, name string) (bearer string) {
	t.Helper()
	u.addUser(t, id, name, "reader")
	bearer, _ = u.token(t, name, "phone")
	return bearer
}

func (u *usersTest) works(bearer string) bool {
	return u.send("GET", mePath, "", "Authorization", bearer).Code == 200
}

func TestMakeReader(t *testing.T) {
	u := newUsersTest(t)
	made := decodeAnswer[madeAnswer](t, u.ask("POST", usersPath, `{"username":"Bob"}`), 201)
	storeWant(t, made.User.Username+" "+made.User.Role, "Bob reader")
	storeWant(t, made.User.Blocked, false)
	storeWant(t, made.User.CreatedAt, "2026-12-30T23:30:00Z")

	if !regexp.MustCompile(`^[A-Z2-7]{5}(-[A-Z2-7]{5}){3}$`).MatchString(made.Password) {
		t.Fatalf("password = %q, want four groups of five", made.Password)
	}

	// The password works, also with other capitals in the name. It is the password of a reader and of nobody else.
	got := decodeAnswer[signedIn](t, u.send("POST", tokenPath, loginBody(t, "BOB", made.Password, "tablet")), 201)
	storeWant(t, got.User.Role, "reader")
	storeWant(t, got.User.ID, made.User.ID)
	storeWant(t, u.list(t), "Anna owner, Bob reader")

	// It is saved as a slow hash only, and neither the name nor the password is in the log.
	var hash string
	storeOK(t, u.db.QueryRow("SELECT password_hash FROM users WHERE username = 'Bob'").Scan(&hash))

	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=1$") {
		t.Errorf("saved password = %q", hash)
	}

	if log := u.log.String(); strings.Contains(log, "Bob") || strings.Contains(log, made.Password) {
		t.Errorf("log = %s", log)
	}

	for body, name := range map[string]string{`{"username":"bob"}`: "username-used", `{"username":"ANNA"}`: "username-used"} {
		wantProblem(t, u.ask("POST", usersPath, body), 409, name)
	}

	for _, body := range []string{`{"username":""}`, `{"username":"a b"}`, `{"username":"a:b"}`, `{"username":"` + strings.Repeat("x", 65) + `"}`} {
		wantProblem(t, u.ask("POST", usersPath, body), 422, "bad-username")
	}

	// Nobody can ask for another role or choose the password for somebody else.
	for _, body := range []string{`{}x`, `{"username":"c","role":"owner"}`, `{"username":"c","password":"12345678"}`, `{"username":5}`} {
		wantProblem(t, u.ask("POST", usersPath, body), 400, "bad-request")
	}

	storeWant(t, u.list(t), "Anna owner, Bob reader")
}

func TestUserList(t *testing.T) {
	u := newUsersTest(t)

	for id, name := range map[string]string{"u5": "zoe", "u6": "Cleo", "u7": "bob"} {
		u.addUser(t, id, name, "reader")
	}

	// The owner comes first, then the readers by name without looking at capitals.
	storeWant(t, u.list(t), "Anna owner, bob reader, Cleo reader, zoe reader")

	if text := u.ask("GET", usersPath, "").Body.String(); strings.Contains(text, "argon2") || strings.Contains(strings.ToLower(text), "password") {
		t.Errorf("list = %s", text)
	}
}

func TestNewPassword(t *testing.T) {
	u := newUsersTest(t)
	bob := u.reader(t, "u2", "Bob")
	cleo := u.reader(t, "u3", "Cleo")
	cookie, _ := u.login(t, "Bob")
	made := decodeAnswer[madeAnswer](t, u.ask("POST", usersPath+"/u2/password", ""), 200)
	storeWant(t, made.User.Username, "Bob")

	// A lost phone may be the reason, so every device of Bob is out. Nobody else is.
	if u.works(bob) || u.send("GET", mePath, "", "Cookie", pair(cookie)).Code != 401 || !u.works(cleo) || !u.works(u.anna) {
		t.Error("want Bob signed out everywhere, and nobody else")
	}

	wantProblem(t, u.send("POST", tokenPath, loginBody(t, "Bob", testPassword, "x")), 403, "wrong-password")
	decodeAnswer[signedIn](t, u.send("POST", tokenPath, loginBody(t, "Bob", made.Password, "x")), 201)
	decodeAnswer[signedIn](t, u.send("POST", tokenPath, loginBody(t, "Cleo", testPassword, "x")), 201)

	if log := u.log.String(); strings.Contains(log, "Bob") || strings.Contains(log, made.Password) {
		t.Errorf("log = %s", log)
	}
}

func TestBlockReader(t *testing.T) {
	u := newUsersTest(t)
	bob := u.reader(t, "u2", "Bob")
	cleo := u.reader(t, "u3", "Cleo")
	shelf := &shelf{db: u.db, c: u.catalog, ids: map[string]string{}}
	catalogExec(t, u.db, `INSERT INTO libraries (id, name, kind, created_at) VALUES ('l', 'Novels', 'EBOOK', '`+catalogTime+`');
		INSERT INTO sources (id, library_id, driver, display_name, state) VALUES ('s', 'l', 'fs', '/library', 'OK')`)
	book := shelf.add(t, store.Book{Title: "Dune"})
	catalogExec(t, u.db, `INSERT INTO progress (user_id, edition_id, form, locator, total_progression, version, updated_at)
		SELECT u.id, e.id, 'ORIGINAL', '{}', 0.5, 1, '`+catalogTime+`' FROM users u JOIN editions e`)
	catalogExec(t, u.db, `INSERT INTO book_state (user_id, book_id, status, updated_at) SELECT id, ?, 'READING', '`+catalogTime+`' FROM users`, book)
	places := func() (count int) {
		t.Helper()
		storeOK(t, u.db.QueryRow(`SELECT (SELECT count(*) FROM progress) * 10 + (SELECT count(*) FROM book_state)`).Scan(&count))
		return count
	}
	storeWant(t, places(), 33)

	got := decodeAnswer[userAnswer](t, u.ask("PATCH", usersPath+"/u2", `{"blocked":true}`), 200)
	storeWant(t, got.Blocked, true)
	storeWant(t, u.list(t), "Anna owner, Bob reader blocked, Cleo reader")

	if u.works(bob) || !u.works(cleo) {
		t.Error("want Bob out and Cleo in")
	}

	// A blocked reader hears the same as with a wrong password, so nobody can find out that the account exists.
	wantProblem(t, u.send("POST", tokenPath, loginBody(t, "Bob", testPassword, "x")), 403, "wrong-password")
	storeWant(t, places(), 33)
	// Twice is not a mistake, and the name stays taken.
	decodeAnswer[userAnswer](t, u.ask("PATCH", usersPath+"/u2", `{"blocked":true}`), 200)
	wantProblem(t, u.ask("POST", usersPath, `{"username":"bob"}`), 409, "username-used")
	// A new password does not open the door by accident.
	made := decodeAnswer[madeAnswer](t, u.ask("POST", usersPath+"/u2/password", ""), 200)
	storeWant(t, made.User.Blocked, true)
	wantProblem(t, u.send("POST", tokenPath, loginBody(t, "Bob", made.Password, "x")), 403, "wrong-password")

	got = decodeAnswer[userAnswer](t, u.ask("PATCH", usersPath+"/u2", `{"blocked":false}`), 200)
	storeWant(t, got.Blocked, false)
	// The old sign-in stays out. Bob signs in again and finds all places.
	storeWant(t, u.works(bob), false)
	bob = "Bearer " + decodeAnswer[signedIn](t, u.send("POST", tokenPath, loginBody(t, "Bob", made.Password, "x")), 201).Token
	storeWant(t, u.works(bob), true)
	storeWant(t, places(), 33)
	// The block alone ends a sign-in for ever. Here no new password came between.
	decodeAnswer[userAnswer](t, u.ask("PATCH", usersPath+"/u2", `{"blocked":true}`), 200)
	decodeAnswer[userAnswer](t, u.ask("PATCH", usersPath+"/u2", `{"blocked":false}`), 200)
	storeWant(t, u.works(bob), false)

	for _, body := range []string{`{}`, `{"blocked":null}`, `{"blocked":"yes"}`, `{"blocked":true,"role":"owner"}`} {
		wantProblem(t, u.ask("PATCH", usersPath+"/u2", body), 400, "bad-request")
	}

	// Deleting needs the block first, and takes only what belongs to this reader.
	wantProblem(t, u.ask("DELETE", usersPath+"/u2", ""), 409, "not-blocked")
	storeWant(t, places(), 33)
	decodeAnswer[userAnswer](t, u.ask("PATCH", usersPath+"/u2", `{"blocked":true}`), 200)
	storeWant(t, u.ask("DELETE", usersPath+"/u2", "").Code, 204)
	storeWant(t, u.list(t), "Anna owner, Cleo reader")
	storeWant(t, places(), 22)
	var left int
	storeOK(t, u.db.QueryRow("SELECT count(*) FROM credentials WHERE user_id = 'u2'").Scan(&left))
	storeWant(t, left, 0)
	wantProblem(t, u.ask("DELETE", usersPath+"/u2", ""), 404, "not-found")
	// The name is free again, for a new person without any places.
	storeWant(t, u.ask("POST", usersPath, `{"username":"Bob"}`).Code, 201)
	storeWant(t, places(), 22)
	storeWant(t, u.works(cleo), true)
}

// The owner cannot lock the door from inside: no address here touches an owner, not even the own one.
func TestOwnerIsSafe(t *testing.T) {
	u := newUsersTest(t)
	wantProblem(t, u.ask("PATCH", usersPath+"/u1", `{"blocked":true}`), 409, "not-a-reader")
	wantProblem(t, u.ask("PATCH", usersPath+"/u1", `{"blocked":false}`), 409, "not-a-reader")
	wantProblem(t, u.ask("DELETE", usersPath+"/u1", ""), 409, "not-a-reader")
	wantProblem(t, u.ask("POST", usersPath+"/u1/password", ""), 409, "not-a-reader")
	// Also when somebody has changed the database by hand.
	catalogExec(t, u.db, "INSERT INTO users (id, username, password_hash, role, created_at, disabled_at) VALUES ('u9', 'Old', 'x', 'owner', '"+catalogTime+"', '"+catalogTime+"')")
	wantProblem(t, u.ask("DELETE", usersPath+"/u9", ""), 409, "not-a-reader")
	storeWant(t, u.works(u.anna), true)
	storeWant(t, u.list(t), "Anna owner, Old owner blocked")

	for _, request := range [][2]string{{"PATCH", "/x"}, {"DELETE", "/x"}, {"POST", "/x/password"}} {
		wantProblem(t, u.ask(request[0], usersPath+request[1], `{"blocked":true}`), 404, "not-found")
	}
}

// Every address here is for the owner alone.
func TestUsersNeedTheOwner(t *testing.T) {
	u := newUsersTest(t)
	bob := u.reader(t, "u2", "Bob")
	u.addUser(t, "u3", "Cleo", "reader")
	scan := decodeAnswer[struct {
		Token      string
		Credential credentialAnswer
	}](t, u.ask("POST", credentialsPath, `{"kind":"scan_token","label":"x"}`), 201)
	cookie, _ := u.login(t, "Anna")

	for _, request := range [][3]string{
		{"GET", "", ""}, {"POST", "", `{"username":"new"}`}, {"PATCH", "/u3", `{"blocked":true}`}, {"PATCH", "/u2", `{"blocked":false}`},
		{"DELETE", "/u3", ""}, {"POST", "/u3/password", ""}, {"POST", "/u2/password", ""}, {"POST", "/u1/password", ""},
	} {
		path := usersPath + request[1]
		wantProblem(t, u.send(request[0], path, request[2]), 401, "sign-in-needed")
		wantProblem(t, u.send(request[0], path, request[2], "Authorization", bob), 403, "not-allowed")
		wantProblem(t, u.send(request[0], path, request[2], "Authorization", "Bearer "+scan.Token), 403, "not-allowed")

		// Another website could make the browser of the owner send this. It cannot add the header.
		if request[0] != "GET" {
			wantProblem(t, u.send(request[0], path, request[2], "Cookie", pair(cookie)), 403, "csrf-needed")
		}
	}

	storeWant(t, u.list(t), "Anna owner, Bob reader, Cleo reader")
	storeWant(t, u.works(bob), true)
}

// A person who was blocked in the middle of signing in must not slip through.
func TestBlockDuringSignIn(t *testing.T) {
	u := newUsersTest(t)
	u.addUser(t, "u2", "Bob", "reader")
	accounts := store.NewAccounts(u.db)
	user, hash, err := accounts.UserByName(t.Context(), "Bob")
	storeOK(t, err)
	_, err = accounts.SetBlocked(t.Context(), "u2", u.now(), true)
	storeOK(t, err)
	_, err = accounts.AddCredential(t.Context(), store.Credential{UserID: user.ID, Kind: store.KindAppToken, Label: "x", CreatedAt: u.now()}, "hash", hash)

	if !errors.Is(err, store.ErrNoCredential) {
		t.Errorf("sign-in after the block = %v, want ErrNoCredential", err)
	}
}

func TestMadePasswordsDiffer(t *testing.T) {
	a := newAccountTest(t)
	service := account.New(store.NewAccounts(a.db), a.now)
	seen := map[string]bool{}

	for _, name := range []string{"one", "two", "three"} {
		_, password, err := service.AddReader(t.Context(), name)
		storeOK(t, err)
		seen[password] = true
	}

	storeWant(t, len(seen), 3)
}
