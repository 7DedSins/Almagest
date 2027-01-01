//go:build container

package container

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// app is a program that talks to the server as an app on a phone would.
type app struct {
	address, token string
}

// ask sends one request, reads the JSON of the answer into target, and checks the number.
func (a *app) ask(t *testing.T, method, path string, body any, want int, target any) {
	t.Helper()
	data, err := json.Marshal(body)

	if err != nil {
		t.Fatal(err)
	}

	r, err := http.NewRequestWithContext(t.Context(), method, a.address+path, strings.NewReader(string(data)))

	if err != nil {
		t.Fatal(err)
	}

	r.Header.Set("Content-Type", "application/json")

	if a.token != "" {
		r.Header.Set("Authorization", "Bearer "+a.token)
	}

	resp, err := http.DefaultClient.Do(r)

	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()
	text, err := io.ReadAll(resp.Body)

	if err != nil || resp.StatusCode != want {
		t.Fatalf("%s %s = %s %s %v, want %d", method, path, resp.Status, text, err, want)
	}

	if target != nil {
		if err := json.Unmarshal(text, target); err != nil {
			t.Fatalf("%s %s: %v in %s", method, path, err, text)
		}
	}
}

// TestContainerWholeWay goes the way of a new owner with an app, in the strict container: account, sign-in, library, scan with live events, search, cover, sign-out.
func TestContainerWholeWay(t *testing.T) {
	books := filepath.Join(t.TempDir(), "books")

	if err := os.MkdirAll(filepath.Join(books, "Novels", "Herbert"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(books, "Novels", "Herbert", "dune_v2.epub"), []byte(smallEPUB(t, "Dune")), 0o644); err != nil {
		t.Fatal(err)
	}

	name := startServer(t, createVolume(t)+":/data", true, "--volume", books+":/library:ro")
	a := &app{address: healthyURL(t, name)}
	code := regexp.MustCompile(`[A-Z2-7]{5}(-[A-Z2-7]{5}){3}`).FindString(docker(t, t.Context(), "exec", name, "/almagest", "setup"))
	password := rand.Text()
	a.ask(t, "POST", "/api/v1/auth/setup", map[string]string{"code": code, "username": "Owner-of-this", "password": password}, 201, nil)
	var signIn struct {
		Token      string
		Credential struct{ ID string }
	}
	a.ask(t, "POST", "/api/v1/auth/token", map[string]string{"username": "owner-of-this", "password": password, "label": "My phone"}, 201, &signIn)
	a.token = signIn.Token

	// The owner looks around below /library and chooses a folder.
	var folders struct{ Folders []struct{ Name, Path string } }
	a.ask(t, "POST", "/api/v1/folders", map[string]string{"path": "/library"}, 200, &folders)

	if len(folders.Folders) != 1 || folders.Folders[0].Path != "/library/Novels" {
		t.Fatalf("folders = %+v, want /library/Novels", folders)
	}

	a.ask(t, "POST", "/api/v1/libraries", map[string]string{"name": "All", "kind": "EBOOK", "path": "/data"}, 422, nil)
	var library struct{ ID string }
	a.ask(t, "POST", "/api/v1/libraries", map[string]string{"name": "My novels", "kind": "EBOOK", "path": folders.Folders[0].Path}, 201, &library)
	next := a.listen(t)
	next("resync")
	a.ask(t, "POST", "/api/v1/scans", map[string]string{"id": library.ID}, 202, nil)
	next("scan-started")
	next("scan-finished")
	next("library-changed")

	const search = "herb du"
	var found struct {
		Books []struct {
			Title string
			Cover struct{ Key string }
		}
	}
	a.ask(t, "POST", "/api/v1/search", map[string]string{"text": search}, 200, &found)

	if len(found.Books) != 1 || found.Books[0].Title != "Dune" || found.Books[0].Cover.Key == "" {
		t.Fatalf("found = %+v, want Dune with a cover", found)
	}

	r, err := http.NewRequestWithContext(t.Context(), "GET", a.address+"/api/v1/covers/"+found.Books[0].Cover.Key+"/160.jpg", nil)

	if err != nil {
		t.Fatal(err)
	}

	r.Header.Set("Authorization", "Bearer "+a.token)
	resp, err := http.DefaultClient.Do(r)

	if err != nil {
		t.Fatal(err)
	}

	picture, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	// Every JPEG begins with these two bytes.
	if resp.StatusCode != 200 || !strings.HasPrefix(string(picture), "\xff\xd8") {
		t.Fatalf("cover = %s with %d bytes, want a JPEG", resp.Status, len(picture))
	}

	a.ask(t, "DELETE", "/api/v1/credentials/"+signIn.Credential.ID, nil, 204, nil)
	a.ask(t, "GET", "/api/v1/home", nil, 401, nil)
	begin := time.Now()
	docker(t, t.Context(), "stop", name)

	// The open line of the events must not hold back the end.
	if took := time.Since(begin); took > 8*time.Second {
		t.Errorf("the container needed %s to stop", took)
	}

	logs := strings.ToLower(docker(t, t.Context(), "logs", name))

	for what, secret := range map[string]string{"code": code, "password": password, "token": a.token, "search": search, "user name": "owner-of-this", "device": "my phone", "library": "my novels"} {
		if strings.Contains(logs, strings.ToLower(secret)) {
			t.Errorf("the log has the %s", what)
		}
	}
}

// listen opens the line of the events. The function it gives reads on until an event with this name comes.
func (a *app) listen(t *testing.T) (next func(name string)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)
	r, err := http.NewRequestWithContext(ctx, "GET", a.address+"/api/v1/events", nil)

	if err != nil {
		t.Fatal(err)
	}

	r.Header.Set("Authorization", "Bearer "+a.token)
	resp, err := http.DefaultClient.Do(r)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { resp.Body.Close() })
	lines := bufio.NewScanner(resp.Body)

	return func(name string) {
		t.Helper()

		for lines.Scan() {
			if lines.Text() == "event: "+name {
				return
			}
		}

		t.Fatalf("the events ended before %q: %v", name, lines.Err())
	}
}

// TestContainerBackupAndRestore goes the way of the README: make a backup, stop the server, restore it, start again.
func TestContainerBackupAndRestore(t *testing.T) {
	volume := createVolume(t)
	name := startServer(t, volume+":/data", true)
	a := &app{address: healthyURL(t, name)}
	code := regexp.MustCompile(`[A-Z2-7]{5}(-[A-Z2-7]{5}){3}`).FindString(docker(t, t.Context(), "exec", name, "/almagest", "setup"))
	password := rand.Text()
	a.ask(t, "POST", "/api/v1/auth/setup", map[string]string{"code": code, "username": "owner", "password": password}, 201, nil)
	signIn := func() string {
		var answer struct{ Token string }
		a.ask(t, "POST", "/api/v1/auth/token", map[string]string{"username": "owner", "password": password, "label": "phone"}, 201, &answer)

		return answer.Token
	}
	a.token = signIn()
	// The command prints the path of the backup, for example /data/backups/almagest-20270101T020000.000Z.db.
	backup := docker(t, t.Context(), "exec", name, "/almagest", "backup")

	if !strings.HasPrefix(backup, "/data/backups/almagest-") {
		t.Fatalf("backup = %q", backup)
	}

	// A restore beside the running server is refused.
	if output, err := runDocker(t.Context(), []string{"exec", name, "/almagest", "restore", backup}); err == nil {
		t.Fatalf("restore beside the server worked: %s", output)
	}

	docker(t, t.Context(), "stop", name)
	output := docker(t, t.Context(), "run", "--rm", "--user", "10002:10002", "--read-only", "--volume", volume+":/data", *image, "restore", backup)

	if !strings.Contains(output, "before-restore") {
		t.Fatalf("restore said %q", output)
	}

	docker(t, t.Context(), "start", name)
	a.address = healthyURL(t, name)
	// The token of before has ended. The password is the same.
	a.ask(t, "GET", "/api/v1/home", nil, 401, nil)
	a.token = signIn()
	a.ask(t, "GET", "/api/v1/home", nil, 200, nil)
}
