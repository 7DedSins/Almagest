package api

import (
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/7DedSins/Almagest/server/internal/account"
)

const (
	// Everybody makes typing mistakes. Ten in 15 minutes are fine for one address, and nobody guesses a password with ten.
	addressTries = 10
	// Somebody with many addresses can still guess, so there is a second limit for each account. It is higher, because a stranger can use it to keep
	// the owner from a new sign-in. Devices that are signed in do not notice.
	accountTries = 100
	tryWindow    = 15 * time.Minute
	// maxTryKeys keeps the memory small, also when a million strangers knock.
	maxTryKeys = 10_000
)

// tries counts for one address or one account. The 15 minutes begin with the first try.
type tries struct {
	count  int
	until  time.Time
	warned bool
}

// limiter remembers wrong tries in memory only. A restart forgets them.
type limiter struct {
	mu        sync.Mutex
	addresses map[string]*tries // "192.0.2.9", or "2001:db8:1:1::/64" for a home with IPv6.
	accounts  map[string]*tries // "anna"
}

func newLimiter() *limiter {
	return &limiter{addresses: make(map[string]*tries), accounts: make(map[string]*tries)}
}

// beginTry asks whether a password may be looked at now. When not, it answers and gives nil. Otherwise the try counts from now on, and the caller must
// call done: done(true) takes the count back. Counting first matters: 40 requests at the same moment would otherwise all pass before the first one is known to be wrong.
func (s *Server) beginTry(w http.ResponseWriter, r *http.Request, username string) (done func(right bool)) {
	l := s.limiter
	l.mu.Lock()
	defer l.mu.Unlock()
	now := s.options.Now()
	address := current(l.addresses, addressKey(s.visitor(r)), now)
	name := current(l.accounts, account.UsernameKey(username), now)
	wait := max(s.pause(address, addressTries, "address", now), s.pause(name, accountTries, "account", now))

	if wait > 0 {
		// 4 minutes and 59.2 seconds become "300". Rounding down would tell people to come back too early.
		seconds := (wait + time.Second - 1) / time.Second
		w.Header().Set("Retry-After", strconv.Itoa(int(seconds)))
		writeProblem(w, tooManyTries)

		return nil
	}

	address.count++
	name.count++

	return func(right bool) {
		if right {
			l.mu.Lock()
			defer l.mu.Unlock()
			address.count--
			name.count--
		}
	}
}

// pause gives how long this address or account has to wait: 0 below its limit.
func (s *Server) pause(t *tries, limit int, name string, now time.Time) time.Duration {
	if t.count < limit {
		return 0
	}

	if !t.warned {
		t.warned = true
		s.options.Logger.Warn("too many wrong tries, sign-in is paused", "limit", name)
	}

	return t.until.Sub(now)
}

// addressKey gives the text for the map. A home gets a whole /64 network of IPv6 addresses, so all of them count as one.
func addressKey(address netip.Addr) string {
	if address.Is6() {
		return netip.PrefixFrom(address, 64).Masked().String()
	}

	return address.String()
}

// current gives the count of a key. After 15 minutes it begins again at 0.
func current(table map[string]*tries, key string, now time.Time) *tries {
	found := table[key]

	if found != nil && now.Before(found.until) {
		return found
	}

	if found == nil && len(table) >= maxTryKeys {
		makeRoom(table, now)
	}

	found = &tries{until: now.Add(tryWindow)}
	table[key] = found

	return found
}

// makeRoom removes what is over. When that is not enough, it removes the one with the fewest tries, and of those the oldest. So a stranger with many
// addresses cannot push out the one that has ten.
func makeRoom(table map[string]*tries, now time.Time) {
	var weakest *tries
	var weakestKey string

	for key, t := range table {
		if !now.Before(t.until) {
			delete(table, key)
			continue
		}

		if weakest == nil || t.count < weakest.count || t.count == weakest.count && t.until.Before(weakest.until) {
			weakest, weakestKey = t, key
		}
	}

	if len(table) >= maxTryKeys {
		delete(table, weakestKey)
	}
}

// appPasswordPaused checks existing counts before an app password is looked up.
func (s *Server) appPasswordPaused(w http.ResponseWriter, r *http.Request, username string) bool {
	l := s.appPasswordLimiter
	address, name := addressKey(s.visitor(r)), account.UsernameKey(username)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := s.options.Now()
	var wait time.Duration

	if t := l.addresses[address]; t != nil && now.Before(t.until) {
		wait = s.pause(t, addressTries, "address", now)
	}

	if t := l.accounts[name]; t != nil && now.Before(t.until) {
		wait = max(wait, s.pause(t, accountTries, "account", now))
	}

	if wait <= 0 {
		return false
	}

	// Round up so a partial second never tells the app to try too soon.
	seconds := (wait + time.Second - 1) / time.Second
	w.Header().Set("Retry-After", strconv.Itoa(int(seconds)))
	writeProblem(w, tooManyTries)
	return true
}

// countWrongAppPassword adds one try to each count only after a password fails.
func (s *Server) countWrongAppPassword(r *http.Request, username string) {
	l := s.appPasswordLimiter
	address, name := addressKey(s.visitor(r)), account.UsernameKey(username)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := s.options.Now()
	current(l.addresses, address, now).count++
	current(l.accounts, name, now).count++
}

// wrongTries uses the address counts. Each try also counts against an account, so summing both would count it twice.
func (l *limiter) wrongTries(now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	total := 0

	for _, t := range l.addresses {
		if now.Before(t.until) {
			total += t.count
		}
	}

	return total
}
