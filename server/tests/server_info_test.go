package tests

import (
	"testing"

	"github.com/7DedSins/Almagest/server/internal/version"
)

// TestServerInfo: the owner sees the version, for a report of a problem. A reader and a stranger learn nothing about the server.
func TestServerInfo(t *testing.T) {
	u := newUsersTest(t)
	bob := u.reader(t, "bob", "Bob")
	got := decodeAnswer[struct{ Version, Commit string }](t, u.ask("GET", "/api/v1/server", ""), 200)
	storeWant(t, got.Version, version.Version)
	storeWant(t, got.Commit, version.Commit)

	wantProblem(t, u.send("GET", "/api/v1/server", "", "Authorization", bob), 403, "not-allowed")
	wantProblem(t, u.send("GET", "/api/v1/server", ""), 401, "sign-in-needed")
	wantProblem(t, u.ask("GET", "/api/v1/server?x=1", ""), 400, "bad-query")
}
