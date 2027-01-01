package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/7DedSins/Almagest/server/internal/account"
	"github.com/7DedSins/Almagest/server/internal/blobs"
	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/store"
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
	badQuery         = newProblem(400, "bad-query", "A parameter in the address is wrong", "Each parameter must be one that this address knows, stand there once and have a possible value.")
	badCursor        = newProblem(400, "bad-cursor", "This page cannot be found any more", "The item after which it should begin is gone. Start again with the first page.")
	badRequest       = newProblem(400, "bad-request", "The request cannot be read", "Send one JSON object in UTF-8 with only the fields that this address knows.")
	setupNeeded      = newProblem(401, "setup-needed", "This server has no account yet", "Open Almagest from your own network and make the first account.")
	signInNeeded     = newProblem(401, "sign-in-needed", "Sign-in needed", "This address is only for people with an account.")
	setupNotNear     = newProblem(403, "setup-not-near", "The first account can only be made from your own network", "Open Almagest from your home network, from the computer it runs on, or through a VPN. Then make the account.")
	proxyNotTrusted  = newProblem(403, "proxy-not-trusted", "Unknown reverse proxy", "This request came through a reverse proxy that is not in the setting server.trusted_proxies. The log of the server shows its address.")
	methodNotAllowed = newProblem(405, "method-not-allowed", "Wrong method", "The Allow header of this answer has the methods that work here.")
	setupDone        = newProblem(409, "setup-done", "This server already has an account", "The setup works only once.")
	newerPlace       = newProblem(409, "newer-place", "The saved place has changed", "Read the current place and use its version when saving again.")
	badPlace         = newProblem(422, "bad-place", "This reading place is not possible", "Send a locator with href and type and at most 8192 bytes, a progression between 0 and 1, and a version of 0 or more.")
	tooLarge         = newProblem(413, "too-large", "The request is too large", "At most 16 KB are allowed here.")
	notJSON          = newProblem(415, "not-json", "The request is not JSON", "Send JSON with the header Content-Type: application/json.")
	badEmail         = newProblem(422, "bad-email", "This is not an email address", "Enter an email address or leave it empty.")
	badRights        = newProblem(422, "bad-rights", "These rights cannot be saved", "Choose at least one of look, read or scan for an API key. Leave rights out for other sign-ins.")
	badExpiry        = newProblem(422, "bad-expiry", "This expiry cannot be saved", "Choose 30, 90 or 365 days or no end for an API key. Leave expiry out for other sign-ins.")
	badUsername      = newProblem(422, "bad-username", "This user name is not possible", account.ErrUsername.Error()+".")
	usernameUsed     = newProblem(409, "username-used", "This user name is taken", "Choose a different user name.")
	notBlocked       = newProblem(409, "not-blocked", "This reader can still sign in", "Block the reader before deleting the account.")
	notReader        = newProblem(409, "not-a-reader", "This account belongs to an owner", "This change is only for reader accounts.")
	badPassword      = newProblem(422, "bad-password", "This password is not possible", account.ErrPassword.Error()+".")
	csrfNeeded       = newProblem(403, "csrf-needed", "The header X-Almagest-CSRF is missing", "Changes from a browser need this header with any value. It shows that the request comes from the page of Almagest.")
	notAllowed       = newProblem(403, "not-allowed", "This sign-in may not do that", "Use a sign-in that has permission for this action.")
	wrongPassword    = newProblem(403, "wrong-password", "The user name or password is wrong", "After a few wrong tries, you have to wait.")
	tooManyTries     = newProblem(429, "too-many-tries", "Too many wrong tries", "The Retry-After header has the number of seconds to wait.")
	notFound         = newProblem(404, "not-found", "There is nothing here", "This address or this item does not exist.")
	badLabel         = newProblem(422, "bad-label", "This name is not possible", account.ErrLabel.Error()+".")
	badKind          = newProblem(422, "bad-kind", "This kind is not possible", "A library is EBOOK or AUDIOBOOK. A sign-in made here is scan_token, app_password or api_key. An app gets an app token from /api/v1/auth/token.")
	badName          = newProblem(422, "bad-name", "This name is not possible", library.ErrName.Error()+".")
	badSeries        = newProblem(422, "bad-series", "This series is not possible", store.ErrSeries.Error()+".")
	folderPlace      = newProblem(422, "folder-place", "This folder is not allowed", "It must be a full path below /library, or below a folder from the setting library_roots, and away from the data folder. Links count with the place they lead to.")
	folderMissing    = newProblem(422, "folder-missing", "This folder does not exist", "Perhaps its disk is not connected.")
	folderUsed       = newProblem(409, "folder-used", "This folder is used already", "A library of the same kind has this folder, a folder in it, or one around it.")
	fromFile         = newProblem(409, "from-file", "This library is in the settings file", "It can only be changed there.")
	storageOff       = newProblem(503, "storage-off", "The storage does not answer", "Try again when it is connected.")
	noSpace          = newProblem(507, "no-space", "The server has no room for the book", "Free some space on the data disk, then try again.")
	fileChanged      = newProblem(409, "file-changed", "The book file changed", "Scan the library, then try again.")
	fileMissing      = newProblem(404, "file-missing", "The book file is missing", "The file is not in its folder any more.")
	copyNeeded       = newProblem(409, "copy-needed", "The book is not on this server yet", "Start the copy with POST /api/v1/files/{id}/copy and wait until it is READY.")
	bookLocked       = newProblem(422, "book-locked", "The book is locked.", "Almagest cannot open this book. Use an unlocked copy.")
	bookBroken       = newProblem(422, "book-broken", "The book is damaged.", "Replace the file with a working copy and scan the library again.")
	bookTooLarge     = newProblem(422, "book-too-large", "The book or one of its parts is too large.", "Try a smaller copy of the book.")
	bookUnsupported  = newProblem(422, "book-unsupported", "Almagest cannot read this book in the web reader.", "Try a supported EPUB or KEPUB copy.")
	badAccept        = newProblem(400, "bad-accept", "This number of lost files cannot be accepted", "It must be positive and belong to exactly one folder.")
	backupRunning    = newProblem(409, "backup-running", "A backup is already running.", "Wait for it to finish, then try again.")
	scanRunning      = newProblem(409, "scan-running", "A scan is running already", "Only one can run at a time, also with the command almagest scan.")
	scanNotRunning   = newProblem(409, "scan-not-running", "No scan is running", "A scan of the command almagest scan can only be stopped there.")
	tooManyLines     = newProblem(503, "too-many-lines", "Too many apps listen", "At most 20 can listen to the events at the same time. The Retry-After header has the number of seconds to wait.")
	internalProblem  = newProblem(500, "internal", "Something went wrong on the server", "The log of the server has the reason.")
)

func bookProblem(err error) problem {
	switch {
	case errors.Is(err, blobs.ErrNoCopy):
		return copyNeeded
	case errors.Is(err, bookfile.ErrProtected):
		return bookLocked
	case errors.Is(err, bookfile.ErrBroken):
		return bookBroken
	case errors.Is(err, bookfile.ErrLimit):
		return bookTooLarge
	case errors.Is(err, bookfile.ErrUnsupported):
		return bookUnsupported
	case errors.Is(err, bookfile.ErrNoPart):
		return notFound
	default:
		return internalProblem
	}
}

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
