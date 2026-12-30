package api

import (
	"encoding/json"
	"net/http"

	"github.com/7DedSins/Almagest/server/internal/account"
)

// problem is the one form of every mistake, from the internet standard RFC 9457. Apps compare Type, which never changes.
// Title and Detail are for people. Nothing from the request goes into them, so an answer cannot repeat a secret.
type problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail"`
}

func newProblem(status int, name, title, detail string) problem {
	return problem{Type: "urn:almagest:problem:" + name, Title: title, Status: status, Detail: detail}
}

var (
	badRequest       = newProblem(400, "bad-request", "The request cannot be read", "Send one JSON object in UTF-8 with only the fields that this address knows.")
	setupNeeded      = newProblem(401, "setup-needed", "This server has no account yet", `Run "almagest setup" on the server to get a code for the first account.`)
	signInNeeded     = newProblem(401, "sign-in-needed", "Sign-in needed", "This address is only for people with an account.")
	wrongCode        = newProblem(403, "wrong-code", "The setup code is not valid", `It is wrong, used or older than 1 hour. Run "almagest setup" on the server to get a new one.`)
	proxyNotTrusted  = newProblem(403, "proxy-not-trusted", "Unknown reverse proxy", "This request came through a reverse proxy that is not in the setting server.trusted_proxies. The log of the server shows its address.")
	methodNotAllowed = newProblem(405, "method-not-allowed", "Wrong method", "The Allow header of this answer has the methods that work here.")
	setupDone        = newProblem(409, "setup-done", "This server already has an account", "The setup works only once.")
	tooLarge         = newProblem(413, "too-large", "The request is too large", "At most 16 KB are allowed here.")
	notJSON          = newProblem(415, "not-json", "The request is not JSON", "Send JSON with the header Content-Type: application/json.")
	badUsername      = newProblem(422, "bad-username", "This user name is not possible", account.ErrUsername.Error()+".")
	badPassword      = newProblem(422, "bad-password", "This password is not possible", account.ErrPassword.Error()+".")
	internalProblem  = newProblem(500, "internal", "Something went wrong on the server", "The log of the server has the reason.")
)

func writeProblem(w http.ResponseWriter, p problem) {
	writeJSON(w, p.Status, "application/problem+json", p)
}

func writeJSON(w http.ResponseWriter, status int, mediaType string, value any) {
	w.Header().Set("Content-Type", mediaType)
	// "no-store" keeps answers out of every cache. They can hold private things.
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	// This fails only when the caller has gone away, and then nobody is there to tell.
	json.NewEncoder(w).Encode(value)
}
