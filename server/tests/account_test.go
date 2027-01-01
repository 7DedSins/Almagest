package tests

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/account"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// accountTest is an empty server with a clock that a test can move.
type accountTest struct {
	db      *sql.DB
	catalog *store.Catalog
	dataDir string
	s       *account.Service
	mu      sync.Mutex
	at      time.Time
}

func newAccountTest(t *testing.T) *accountTest {
	t.Helper()
	dir := testDir(t)
	db, catalog := storeTestDB(t, dir)
	t.Cleanup(func() { db.Close() })
	a := &accountTest{db: db, catalog: catalog, dataDir: dir, at: time.Date(2026, 12, 30, 23, 30, 0, 0, time.UTC)}
	a.s = account.New(store.NewAccounts(db), a.now)
	return a
}

func (a *accountTest) now() time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.at
}

func (a *accountTest) wait(d time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.at = a.at.Add(d)
}

// owners reads the accounts straight from the database.
func (a *accountTest) owners(t *testing.T) string {
	t.Helper()
	var names string
	storeOK(t, a.db.QueryRow("SELECT COALESCE(group_concat(username || ' ' || role, ', '), '') FROM users").Scan(&names))
	return names
}

// testPassword is new for every test run, so no password stands in the repository.
var testPassword = "pw " + strings.ToLower(rand.Text())

func TestFirstAccount(t *testing.T) {
	a := newAccountTest(t)
	needed, err := a.s.SetupNeeded(t.Context())
	storeOK(t, err)
	storeWant(t, needed, true)

	user, err := a.s.CreateOwner(t.Context(), "Anna", " anna@example.org\n", testPassword)
	storeOK(t, err)
	storeWant(t, a.owners(t), "Anna owner")
	var id, email, saved, at string
	storeOK(t, a.db.QueryRow("SELECT id, email, password_hash, created_at FROM users").Scan(&id, &email, &saved, &at))
	storeWant(t, user, store.User{ID: id, Username: "Anna", Email: "anna@example.org", Role: "owner", CreatedAt: time.Date(2026, 12, 30, 23, 30, 0, 0, time.UTC)})
	storeWant(t, []string{email, at}, []string{"anna@example.org", "2026-12-30T23:30:00.000Z"})
	good, err := account.CheckPassword(t.Context(), testPassword, saved)
	storeOK(t, err)
	storeWant(t, good, true)

	needed, err = a.s.SetupNeeded(t.Context())
	storeOK(t, err)
	storeWant(t, needed, false)

	// A second owner is refused before the slow work with the password.
	begin := time.Now()

	if _, err := a.s.CreateOwner(t.Context(), "Eve", "", testPassword); !errors.Is(err, store.ErrOwnerExists) {
		t.Errorf("a second owner: %v, want ErrOwnerExists", err)
	}

	if took := time.Since(begin); took > 20*time.Millisecond {
		t.Errorf("the refusal took %s, want no work with the password", took)
	}

	storeWant(t, a.owners(t), "Anna owner")
}

func TestAccountRules(t *testing.T) {
	a := newAccountTest(t)
	eight := testPassword[:8]

	for _, tc := range []struct {
		name, username, password string
		want                     error
	}{
		{"no name", "", testPassword, account.ErrUsername},
		{"65 letters", strings.Repeat("a", 65), testPassword, account.ErrUsername},
		{"a colon", "an:na", testPassword, account.ErrUsername},
		{"a space at the end", "anna ", testPassword, account.ErrUsername},
		{"a line end", "anna\n", testPassword, account.ErrUsername},
		{"a letter that is not a to z", "ann\u00e4", testPassword, account.ErrUsername},
		{"a sign just after Z", "an[na", testPassword, account.ErrUsername},
		{"no password", "anna", "", account.ErrPassword},
		{"7 characters", "anna", testPassword[:7], account.ErrPassword},
		{"7 characters of 2 bytes", "anna", strings.Repeat("\u00e4", 7), account.ErrPassword},
		{"1025 bytes", "anna", strings.Repeat("x", 1025), account.ErrPassword},
		{"the user name", "anna.smith", "anna.smith", account.ErrPassword},
		{"the user name in capitals", "anna.smith", "ANNA.Smith", account.ErrPassword},
	} {
		if _, err := a.s.CreateOwner(t.Context(), tc.username, "", tc.password); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}

	storeWant(t, a.owners(t), "")
	_, err := a.s.CreateOwner(t.Context(), "aZ09._-@", "", eight)
	storeOK(t, err)

	for name, tc := range map[string][2]string{
		"64 letters":            {strings.Repeat("a", 64), testPassword},
		"1024 bytes":            {"b", strings.Repeat("x", 1024)},
		"8 characters, 2 bytes": {"c", strings.Repeat("\u00e4", 8)},
	} {
		a := newAccountTest(t)

		if _, err := a.s.CreateOwner(t.Context(), tc[0], "", tc[1]); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestSetupTwoAtOnce asks for the first account many times at the same moment. Only one may win.
func TestSetupTwoAtOnce(t *testing.T) {
	a := newAccountTest(t)
	results := make(chan error, 3)

	for i := range cap(results) {
		go func() {
			_, err := a.s.CreateOwner(context.Background(), fmt.Sprintf("user%d", i), "", testPassword)
			results <- err
		}()
	}

	won := 0

	for range cap(results) {
		switch err := <-results; {
		case err == nil:
			won++
		case !errors.Is(err, store.ErrOwnerExists):
			t.Errorf("a loser got %v, want ErrOwnerExists", err)
		}
	}

	var owners int
	storeOK(t, a.db.QueryRow("SELECT COUNT(*) FROM users").Scan(&owners))
	storeWant(t, []int{won, owners}, []int{1, 1})
}

// TestOwnerInStore asks the store alone, without the first check in the account package.
func TestOwnerInStore(t *testing.T) {
	db, _ := storeTestDB(t, testDir(t))
	defer db.Close()
	s := store.NewAccounts(db)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	// A reader is not an owner, and a disabled owner still is one: the setup must not open again.
	catalogExec(t, db, catalogInsertUser, "bob", "Bob", "x", "reader", catalogTime, nil)
	has, err := s.HasOwner(t.Context())
	storeOK(t, err)
	storeWant(t, has, false)

	// A name that is taken makes nothing.
	if _, err := s.CreateOwner(t.Context(), now, "BOB", "", "pw"); err == nil {
		t.Error("a second BOB was made")
	}

	catalogExec(t, db, catalogInsertUser, "ann", "Ann", "x", "owner", catalogTime, catalogTime)
	has, err = s.HasOwner(t.Context())
	storeOK(t, err)
	storeWant(t, has, true)

	if _, err := s.CreateOwner(t.Context(), now, "carl", "", "pw"); !errors.Is(err, store.ErrOwnerExists) {
		t.Errorf("CreateOwner = %v, want ErrOwnerExists", err)
	}
}

func TestPasswordHash(t *testing.T) {
	first, err := account.HashPassword(t.Context(), testPassword)
	storeOK(t, err)
	second, err := account.HashPassword(t.Context(), testPassword)
	storeOK(t, err)

	if !regexp.MustCompile(`^\$argon2id\$v=19\$m=65536,t=3,p=1\$[A-Za-z0-9+/]{22}\$[A-Za-z0-9+/]{43}$`).MatchString(first) || first == second {
		t.Fatalf("hashes = %q and %q, want two different ones with these numbers", first, second)
	}

	for password, want := range map[string]bool{testPassword: true, testPassword + " ": false, strings.ToUpper(testPassword): false, "": false} {
		got, err := account.CheckPassword(t.Context(), password, first)

		if err != nil || got != want {
			t.Errorf("CheckPassword = %v, %v, want %v", got, err, want)
		}
	}

	// Made by the reference program of Argon2 (its test.c): "password", salt "somesalt", 2 rounds, 64 MB, 1 thread.
	// The numbers in the text count, not today's.
	const known = "$argon2id$v=19$m=65536,t=2,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc"
	got, err := account.CheckPassword(t.Context(), "password", known)

	if err != nil || !got {
		t.Errorf("the known hash = %v, %v, want true", got, err)
	}
}

func TestPasswordHashDamaged(t *testing.T) {
	const salt, hash = "c29tZXNhbHQ", "CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc"

	for _, saved := range []string{
		"", "password", "$argon2id$", "$argon2id$v=19$m=8,t=1,p=1$" + salt,
		"$argon2i$v=19$m=8,t=1,p=1$" + salt + "$" + hash,
		"$argon2id$v=16$m=8,t=1,p=1$" + salt + "$" + hash,
		"$argon2id$v=19$m=7,t=1,p=1$" + salt + "$" + hash,
		"$argon2id$v=19$m=1048577,t=1,p=1$" + salt + "$" + hash,
		"$argon2id$v=19$m=8,t=0,p=1$" + salt + "$" + hash,
		"$argon2id$v=19$m=8,t=101,p=1$" + salt + "$" + hash,
		"$argon2id$v=19$m=8,t=1,p=0$" + salt + "$" + hash,
		"$argon2id$v=19$m=8,t=1,p=17$" + salt + "$" + hash,
		"$argon2id$v=19$m=8,t=1,p=257$" + salt + "$" + hash,
		"$argon2id$v=19$m=-8,t=1,p=1$" + salt + "$" + hash,
		"$argon2id$v=19$m=8,t=1,p=1,x=1$" + salt + "$" + hash,
		"$argon2id$v=19$m=8,t=1,p=1$$" + hash,
		"$argon2id$v=19$m=8,t=1,p=1$c29tZXM$" + hash,
		"$argon2id$v=19$m=8,t=1,p=1$" + salt + "$",
		"$argon2id$v=19$m=8,t=1,p=1$" + salt + "$" + hash[:20],
		"$argon2id$v=19$m=8,t=1,p=1$" + salt + "$" + hash + "=",
		"$argon2id$v=19$m=8,t=1,p=1$" + salt + "$" + hash[:20] + "\n" + hash[20:],
		"$argon2id$v=19$m=8,t=1,p=1$" + salt + "$" + hash + "$",
		" $argon2id$v=19$m=8,t=1,p=1$" + salt + "$" + hash,
		"$argon2id$v=19$m=8,t=1,p=1$" + strings.Repeat("c29t", 22) + "$" + hash,
		"$argon2id$v=19$m=8,t=1,p=1$" + salt + "$" + strings.Repeat("c29t", 22),
	} {
		if good, err := account.CheckPassword(t.Context(), "password", saved); good || err == nil {
			t.Errorf("CheckPassword with %q = %v, %v, want an error", saved, good, err)
		}
	}

	// The smallest numbers that are allowed give an answer and no error.
	if good, err := account.CheckPassword(t.Context(), "password", "$argon2id$v=19$m=8,t=1,p=1$"+salt+"$"+hash); good || err != nil {
		t.Errorf("CheckPassword with small numbers = %v, %v, want false", good, err)
	}
}

// TestPasswordsWaitInLine: each calculation takes 64 MB, so there is only one at a time, and nobody waits for ever.
func TestPasswordsWaitInLine(t *testing.T) {
	// 20 rounds take about a second, long enough to be in the way of the others.
	const slow = "$argon2id$v=19$m=65536,t=20,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc"
	done := make(chan struct{})
	go func() {
		defer close(done)
		account.CheckPassword(context.Background(), "password", slow)
	}()
	defer func() { <-done }()
	time.Sleep(100 * time.Millisecond)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	if _, err := account.HashPassword(ctx, testPassword); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("HashPassword = %v, want DeadlineExceeded while another one runs", err)
	}

	if _, err := account.CheckPassword(ctx, "password", strings.Replace(slow, "m=65536", "m=8", 1)); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("CheckPassword = %v, want DeadlineExceeded while another one runs", err)
	}

	select {
	case <-done:
		t.Error("the slow one had already ended, so this test proved nothing")
	default:
	}
}
