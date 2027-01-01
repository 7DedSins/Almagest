package tests

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/api"
)

// newKey makes an API key with the rights, for example `"look","read"`, and gives the header for later requests. days is "null" or a number.
func (u *usersTest) newKey(t *testing.T, bearer, rights, days string) (header string, c credentialAnswer) {
	t.Helper()
	body := `{"kind":"api_key","label":"program","rights":[` + rights + `],"expiresInDays":` + days + `}`
	got := decodeAnswer[signedIn](t, u.send("POST", credentialsPath, body, "Authorization", bearer), 201)

	if !regexp.MustCompile(`^alm_key_[A-Z2-7]{26}$`).MatchString(got.Token) || got.Credential.Kind != "api_key" {
		t.Fatalf("key = %+v", got)
	}

	return "Bearer " + got.Token, got.Credential
}

// TestKeyRights tries every address of the server with every kind of key. The words in the table of the server say what must happen, and the lists below say
// which addresses may have those words, so that a new address does not get one by accident.
func TestKeyRights(t *testing.T) {
	u := newUsersTest(t)
	bob := u.reader(t, "bob", "Bob")
	look, _ := u.newKey(t, u.anna, `"look"`, "null")
	read, _ := u.newKey(t, u.anna, `"read"`, "null")
	scan, _ := u.newKey(t, u.anna, `"scan"`, "null")
	all, _ := u.newKey(t, u.anna, `"scan","read","look"`, "365")
	bobs, _ := u.newKey(t, bob, `"look","read"`, "null")
	lists := map[api.Access][]string{}

	for _, route := range u.server.Routes() {
		lists[route.Access] = append(lists[route.Access], route.Method+" "+route.Path)

		if route.Access == api.Public || route.Access == api.AppPassword {
			continue
		}

		for name, tc := range map[string]struct {
			key string
			may []api.Access
		}{
			"look": {look, []api.Access{api.Look}}, "read": {read, []api.Access{api.Look, api.Read}}, "scan": {scan, []api.Access{api.Scan}},
			"all": {all, []api.Access{api.Look, api.Read, api.Scan}}, "a key of a reader": {bobs, []api.Access{api.Look, api.Read}},
		} {
			want := false

			for _, access := range tc.may {
				want = want || access == route.Access
			}

			// The live events do not end by themselves, so only the refusal is tried.
			if want && route.Path == "/api/v1/events" {
				continue
			}

			body := "{}"

			if route.Path == "/api/v1/search" {
				body = `{"text":"x"}`
			}

			w := u.send(route.Method, strings.ReplaceAll(route.Path, "{id}", "x"), body, "Authorization", tc.key)

			if refused := w.Code == 403 && strings.Contains(w.Body.String(), "not-allowed"); refused == want {
				t.Errorf("%s with the key %q = %d, want allowed = %v", route.Method+" "+route.Path, name, w.Code, want)
			}
		}
	}

	storeWant(t, lists[api.Look], []string{"GET /api/v1/auth/me", "GET /api/v1/libraries", "GET /api/v1/libraries/{id}", "GET /api/v1/events", "GET /api/v1/books",
		"GET /api/v1/shelf", "GET /api/v1/books/{id}", "GET /api/v1/authors", "GET /api/v1/series", "POST /api/v1/search", "GET /api/v1/covers/{key}/{file}", "GET /api/v1/openapi.yaml"})
	storeWant(t, lists[api.Read], []string{"GET /api/v1/home", "GET /api/v1/books/{id}/state", "PUT /api/v1/books/{id}/state", "GET /api/v1/editions/{id}/progress",
		"PUT /api/v1/editions/{id}/progress", "GET /api/v1/files/{id}/copy", "POST /api/v1/files/{id}/copy", "GET /api/v1/files/{id}/download", "GET /api/v1/files/{id}/parts", "GET /api/v1/files/{id}/parts/{version}/{number}"})
	storeWant(t, lists[api.Scan], []string{"POST /api/v1/scans"})
	storeWant(t, u.list(t), "Anna owner, Bob reader")
}

func TestKeyRefused(t *testing.T) {
	u := newUsersTest(t)
	bob := u.reader(t, "bob", "Bob")

	for body, want := range map[string]string{
		`"rights":[]`: "bad-rights", `"label":"x"`: "bad-rights", `"rights":null`: "bad-rights", `"rights":"look"`: "bad-rights", `"rights":["owner"]`: "bad-rights",
		`"rights":["look",""]`: "bad-rights", `"rights":["Look"]`: "bad-rights", `"rights":["look read"]`: "bad-rights",
		`"rights":["look"],"expiresInDays":0`: "bad-expiry", `"rights":["look"],"expiresInDays":31`: "bad-expiry", `"rights":["look"],"expiresInDays":-30`: "bad-expiry",
		`"rights":["look"],"expiresInDays":"30"`: "bad-expiry", `"rights":["look"],"expiresInDays":30.5`: "bad-expiry",
	} {
		wantProblem(t, u.ask("POST", credentialsPath, `{"kind":"api_key","label":"x",`+strings.TrimPrefix(body, `"label":"x",`)+`}`), 422, want)
	}

	wantProblem(t, u.ask("POST", credentialsPath, `{"kind":"api_key","label":"","rights":["look"]}`), 422, "bad-label")
	wantProblem(t, u.ask("POST", credentialsPath, `{"kind":"scan_token","label":"x","rights":["look"]}`), 422, "bad-rights")
	wantProblem(t, u.ask("POST", credentialsPath, `{"kind":"app_password","label":"x","expiresInDays":30}`), 422, "bad-expiry")
	// Scans belong to the owner.
	wantProblem(t, u.send("POST", credentialsPath, `{"kind":"api_key","label":"x","rights":["look","scan"]}`, "Authorization", bob), 403, "not-allowed")
	snapshotValue(t, u.db.QueryRow("SELECT COUNT(*) FROM credentials WHERE scopes <> ''"), 0)

	// The rights are saved once each, in one order.
	_, c := u.newKey(t, u.anna, `"scan","look","scan"`, "null")
	storeWant(t, c.Rights, []string{"look", "scan"})
	// A key is only for the header.
	key, _ := u.newKey(t, u.anna, `"look"`, "null")
	secret := strings.TrimPrefix(key, "Bearer ")
	wantProblem(t, u.send("GET", mePath, "", "Cookie", "almagest_session="+secret), 401, "sign-in-needed")
	wantProblem(t, u.send("GET", mePath+"?token="+secret, ""), 401, "sign-in-needed")

	if strings.Contains(u.log.String(), secret) || strings.Contains(u.log.String(), "program") {
		t.Error("the log has a key or its name")
	}
}

func TestKeyEndsAndRenews(t *testing.T) {
	u := newUsersTest(t)
	bob := u.reader(t, "bob", "Bob")
	const day = 24 * time.Hour
	code := func(header string) int { return u.send("GET", mePath, "", "Authorization", header).Code }
	old, c := u.newKey(t, u.anna, `"look"`, "30")
	storeWant(t, []string{c.CreatedAt, *c.ExpiresAt}, []string{"2026-12-30T23:30:00Z", "2027-01-29T23:30:00Z"})
	u.wait(30*day - time.Millisecond)
	storeWant(t, code(old), 200)
	u.wait(time.Millisecond)
	wantProblem(t, u.send("GET", mePath, "", "Authorization", old), 401, "sign-in-needed")

	// It stays in the list, so that people see why a program stopped.
	items := decodeAnswer[struct{ Items []credentialAnswer }](t, u.ask("GET", credentialsPath, ""), 200).Items
	storeWant(t, []any{len(items), items[1].ID == c.ID || items[0].ID == c.ID}, []any{2, true})

	renew := func(id, bearer string) string {
		return u.send("POST", credentialsPath+"/"+id+"/renew", "", "Authorization", bearer).Body.String()
	}

	wantProblem(t, u.send("POST", credentialsPath+"/"+c.ID+"/renew", "", "Authorization", bob), 404, "not-found")
	wantProblem(t, u.ask("POST", credentialsPath+"/unknown/renew", ""), 404, "not-found")

	// Only keys can be renewed. Every other sign-in is made again with its password.
	for _, item := range items {
		if item.Kind != "api_key" && !strings.Contains(renew(item.ID, u.anna), "not-found") {
			t.Errorf("a sign-in of the kind %s was renewed", item.Kind)
		}
	}

	got := decodeAnswer[signedIn](t, u.ask("POST", credentialsPath+"/"+c.ID+"/renew", ""), 201)
	storeWant(t, []string{got.Credential.ID, got.Credential.Label, got.Credential.CreatedAt, *got.Credential.ExpiresAt, strings.Join(got.Credential.Rights, " ")},
		[]string{c.ID, "program", "2027-01-29T23:30:00Z", "2027-02-28T23:30:00Z", "look"})
	storeWant(t, got.Credential.LastUsedAt == nil, true)
	storeWant(t, code("Bearer "+got.Token), 200)
	storeWant(t, code(old), 401)

	// A second renewal gives 30 days again, and the first secret ends at once.
	u.wait(10 * day)
	again := decodeAnswer[signedIn](t, u.ask("POST", credentialsPath+"/"+c.ID+"/renew", ""), 201)
	storeWant(t, *again.Credential.ExpiresAt, "2027-03-10T23:30:00Z")
	storeWant(t, code("Bearer "+got.Token), 401)

	// A key without an end keeps its first day.
	_, endless := u.newKey(t, u.anna, `"read"`, "null")
	u.wait(400 * day)
	kept := decodeAnswer[signedIn](t, u.ask("POST", credentialsPath+"/"+endless.ID+"/renew", ""), 201)
	storeWant(t, []any{kept.Credential.ExpiresAt == nil, kept.Credential.CreatedAt == endless.CreatedAt}, []any{true, true})

	// A blocked reader has no working key, and a deleted key is gone.
	bobs, _ := u.newKey(t, bob, `"read"`, "null")
	storeWant(t, code(bobs), 200)
	storeWant(t, u.ask("PATCH", usersPath+"/bob", `{"blocked":true}`).Code, 200)
	storeWant(t, code(bobs), 401)
	storeWant(t, u.ask("DELETE", credentialsPath+"/"+endless.ID, "").Code, 204)
	storeWant(t, code("Bearer "+kept.Token), 401)
}

// TestKeySeesNoPaths: a key lies in the settings of another program, so it does not see where the books are, also when the owner made it.
func TestKeySeesNoPaths(t *testing.T) {
	m := newManageTest(t)
	body := func(bearer string) string {
		w := m.send("GET", "/api/v1/libraries", "", "Authorization", bearer)
		storeWant(t, w.Code, http.StatusOK)
		return w.Body.String()
	}

	got := decodeAnswer[signedIn](t, m.send("POST", credentialsPath, `{"kind":"api_key","label":"x","rights":["look","read","scan"]}`, "Authorization", m.anna), 201)

	if owner := body(m.anna); !strings.Contains(owner, `"path"`) {
		t.Fatalf("the owner sees %s, want a path, or this test proves nothing", owner)
	}

	if key := body("Bearer " + got.Token); strings.Contains(key, `"path"`) || strings.Contains(key, `"reason"`) {
		t.Errorf("a key sees %s", key)
	}
}

func TestEmail(t *testing.T) {
	u := newUsersTest(t)
	bob := u.reader(t, "bob", "Bob")
	storeWant(t, decodeAnswer[signedIn](t, u.ask("GET", mePath, ""), 200).User.Email, "")
	storeWant(t, decodeAnswer[signedIn](t, u.ask("PATCH", mePath, `{"email":" anna@example.org "}`), 200).User.Email, "anna@example.org")
	storeWant(t, decodeAnswer[signedIn](t, u.ask("GET", mePath, ""), 200).User.Email, "anna@example.org")
	storeWant(t, decodeAnswer[signedIn](t, u.send("PATCH", mePath, `{"email":"bob@example.org"}`, "Authorization", bob), 200).User.Email, "bob@example.org")

	for _, body := range []string{`{}`, `{"email":null}`, `{"email":"anna"}`} {
		wantProblem(t, u.ask("PATCH", mePath, body), 422, "bad-email")
	}

	// An address belongs to its person. Not even the owner sees it in the list of accounts, and it is never in the log.
	if list := u.ask("GET", usersPath, "").Body.String(); strings.Contains(list, "example.org") || strings.Contains(u.log.String(), "example.org") {
		t.Errorf("list = %s, want no email", list)
	}

	storeWant(t, decodeAnswer[signedIn](t, u.ask("PATCH", mePath, `{"email":""}`), 200).User.Email, "")
}
