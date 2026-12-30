package tests

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// wrong sends n wrong passwords for a name from an address, and gives the last answer.
func (a *apiTest) wrong(t *testing.T, n int, name, from string, headers ...string) int {
	t.Helper()
	code := 0

	for range n {
		code = a.send("POST", tokenPath, loginBody(t, name, "wrong password", "x"), append([]string{"from", from}, headers...)...).Code
	}

	return code
}

func TestLimitForAddress(t *testing.T) {
	a := newSignInTest(t)
	const here, other = "192.0.2.9:1000", "192.0.2.10:1000"
	good := func(from string) int {
		return a.send("POST", loginPath, loginBody(t, "Anna", testPassword, ""), "from", from).Code
	}
	// Nine typing mistakes, then the right password. That does not start the count again, and the good one is not counted.
	storeWant(t, a.wrong(t, 9, "Anna", here), 403)

	for range 3 {
		storeWant(t, good(here), 200)
	}

	a.wait(10 * time.Minute)
	storeWant(t, a.wrong(t, 1, "Anna", here), 403)
	w := a.send("POST", loginPath, loginBody(t, "Anna", testPassword, ""), "from", "192.0.2.9:2000")
	storeWant(t, w.Header().Get("Retry-After"), "300")
	wantProblem(t, w, 429, "too-many-tries")
	storeWant(t, good(other), 200)

	// The wait is not made longer by trying again.
	a.wait(5*time.Minute - time.Millisecond)
	w = a.send("POST", tokenPath, loginBody(t, "Anna", testPassword, "x"), "from", here)
	storeWant(t, w.Header().Get("Retry-After"), "1")
	storeWant(t, w.Code, 429)
	a.wait(time.Millisecond)
	storeWant(t, good(here), 200)
	storeWant(t, a.wrong(t, 10, "Anna", here), 403)
	storeWant(t, a.wrong(t, 1, "Anna", here), 429)

	if log := a.log.String(); strings.Count(log, "sign-in is paused") != 2 || !strings.Contains(log, `"limit":"address"`) || strings.Contains(log, "192.0.2") || strings.Contains(strings.ToLower(log), "anna") {
		t.Errorf("log = %s, want two warnings without address and name", log)
	}
}

func TestLimitForNetwork(t *testing.T) {
	a := newSignInTest(t)

	// One home has a whole /64 network of IPv6 addresses.
	for i := range 10 {
		storeWant(t, a.wrong(t, 1, "Anna", fmt.Sprintf("[2001:db8:1:1::%x]:1000", i+1)), 403)
	}

	storeWant(t, a.wrong(t, 1, "Anna", "[2001:db8:1:1:ffff::1]:1000"), 429)
	storeWant(t, a.wrong(t, 1, "Anna", "[2001:db8:1:2::1]:1000"), 403)
	// The same IPv4 address in two ways of writing is one address.
	storeWant(t, a.wrong(t, 10, "Anna", "192.0.2.9:1000"), 403)
	storeWant(t, a.wrong(t, 1, "Anna", "[::ffff:192.0.2.9]:1000"), 429)
}

func TestLimitForAccount(t *testing.T) {
	a := newSignInTest(t)
	a.addUser(t, "u2", "Bob", "reader")
	bearer, _ := a.token(t, "Anna", "phone")

	for i := range 100 {
		storeWant(t, a.wrong(t, 1, []string{"Anna", "ANNA"}[i%2], fmt.Sprintf("192.0.2.%d:1000", i+1)), 403)
	}

	const fresh = "198.51.100.1:1000"
	storeWant(t, a.send("POST", loginPath, loginBody(t, "Anna", testPassword, ""), "from", fresh).Code, 429)
	storeWant(t, a.send("POST", loginPath, loginBody(t, "Bob", testPassword, ""), "from", fresh).Code, 200)
	// A device that is signed in does not notice.
	storeWant(t, a.send("GET", mePath, "", "Authorization", bearer, "from", fresh).Code, 200)
	a.wait(15 * time.Minute)
	storeWant(t, a.send("POST", loginPath, loginBody(t, "Anna", testPassword, ""), "from", fresh).Code, 200)

	if log := a.log.String(); !strings.Contains(log, `"limit":"account"`) {
		t.Errorf("log = %s, want the warning about the account", log)
	}
}

// TestLimitOtherWays: the old password can be guessed too, and unreadable requests are no tries.
func TestLimitOtherWays(t *testing.T) {
	a := newSignInTest(t)
	bearer, _ := a.token(t, "Anna", "phone")

	for range 20 {
		storeWant(t, a.send("POST", loginPath, "nonsense").Code, 400)
		storeWant(t, a.send("POST", tokenPath, loginBody(t, "Anna", testPassword, "")).Code, 422)
	}

	change := func(old string) *http.Response {
		return a.send("POST", passwordPath, `{"oldPassword":"`+old+`","newPassword":"short"}`, "Authorization", bearer).Result()
	}
	storeWant(t, change(testPassword).StatusCode, 422)

	for range 10 {
		storeWant(t, change("wrong password").StatusCode, 403)
	}

	storeWant(t, change(testPassword).StatusCode, 429)
	storeWant(t, a.send("POST", loginPath, loginBody(t, "Anna", testPassword, "")).Code, 429)
}

// TestLimitSideBySide sends 40 guesses at the same moment. Only 10 may be looked at.
func TestLimitSideBySide(t *testing.T) {
	a := newSignInTest(t)
	body := loginBody(t, "Anna", "wrong password", "x")
	codes := make(chan int, 40)

	for range cap(codes) {
		go func() { codes <- a.send("POST", tokenPath, body).Code }()
	}

	got := map[int]int{}

	for range cap(codes) {
		got[<-codes]++
	}

	storeWant(t, got, map[int]int{403: 10, 429: 30})
}

// TestLimitMemory: many strangers with one try each must not push out the one with ten.
func TestLimitMemory(t *testing.T) {
	t.Parallel()
	a := newSignInTest(t)
	storeWant(t, a.wrong(t, 10, "Anna", "192.0.2.9:1000"), 403)
	const strangers = 10_050

	// One name takes at most 100 wrong tries, so the strangers need many names.
	for i := range strangers/90 + 1 {
		a.addUser(t, fmt.Sprint("many", i), fmt.Sprint("many", i), "reader")
	}

	for i := range strangers {
		from := fmt.Sprintf("10.0.%d.%d:1000", i>>8, i&255)

		if code := a.wrong(t, 1, fmt.Sprint("many", i/90), from); code != 403 {
			t.Fatalf("try %d = %d, want 403", i, code)
		}
	}

	storeWant(t, a.wrong(t, 1, "Bob", "192.0.2.9:1000"), 429)
}

func TestRealAddress(t *testing.T) {
	a := newSignInTest(t, "172.18.0.0/16")
	const proxy = "172.18.0.5:1000"
	blocked := func(headers ...string) bool {
		t.Helper()
		w := a.send("POST", tokenPath, loginBody(t, "Anna", testPassword, "x"), append([]string{"from", proxy}, headers...)...)

		if w.Code != 429 && w.Code != 201 {
			t.Fatalf("answer = %d", w.Code)
		}

		return w.Code == 429
	}
	const for4 = "X-Forwarded-For"
	storeWant(t, a.wrong(t, 10, "Anna", proxy, for4, "192.0.2.1"), 403)

	for value, want := range map[string]bool{
		"192.0.2.1": true, "192.0.2.2": false, "192.0.2.1:5000": true, "[::ffff:192.0.2.1]:80": true,
		// The visitor can write anything on the left. Only the last address that is not our proxy counts.
		"192.0.2.2, 192.0.2.1": true, "192.0.2.1, 192.0.2.2": false, "192.0.2.1 , 172.18.0.9,172.18.0.7": true, "nonsense, 192.0.2.1": true,
		// Nothing to read: then it is the proxy itself, or the last good one.
		"nonsense": false, "192.0.2.1, nonsense": false, "": false,
	} {
		if got := blocked(for4, value); got != want {
			t.Errorf("X-Forwarded-For %q blocked = %v, want %v", value, got, want)
		}
	}

	storeWant(t, a.wrong(t, 10, "Anna", proxy, for4, "nonsense, 172.18.0.9"), 403)
	storeWant(t, blocked(for4, "172.18.0.9"), true)
	storeWant(t, blocked(for4, "192.0.2.2"), false)

	// Without the proxy, the address of the visitor is the one of the connection.
	storeWant(t, a.send("POST", tokenPath, loginBody(t, "Anna", testPassword, "x"), "from", "192.0.2.1:9").Code, 429)
}

// TestSecureCookie: over HTTPS the cookie must never travel without it.
func TestSecureCookie(t *testing.T) {
	a := newSignInTest(t, "172.18.0.0/16")

	for i, tc := range []struct {
		from, proto string
		want        bool
	}{
		{"172.18.0.5:1", "https", true}, {"172.18.0.5:1", "HTTPS", true}, {"172.18.0.5:1", "https, http", true}, {"172.18.0.5:1", "http", false}, {"172.18.0.5:1", "", false},
	} {
		cookie, _ := a.login(t, "Anna", "from", tc.from, "X-Forwarded-Proto", tc.proto, "X-Forwarded-For", "192.0.2."+strconv.Itoa(i))
		storeWant(t, cookie.Secure, tc.want)
	}

	cookie, _ := a.login(t, "Anna")
	storeWant(t, cookie.Secure, false)
}
