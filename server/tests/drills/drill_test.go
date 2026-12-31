//go:build drills

// Package drills breaks a real cloud mount under a real Almagest. rclone mounts a local folder, so no cloud account is used.
// Then rclone is killed in the middle of a scan and in the middle of a copy. Nothing may be lost, and nothing broken may look whole.
//
// It runs on Linux with rclone and fusermount3 installed:
//
//	go build -o /tmp/programs/ ./cmd/almagest ./tests/madeup
//	go test -tags drills ./tests/drills -count=1 -v -args -program /tmp/programs/almagest -madeup /tmp/programs/madeup
//
// With -image almagest:test it also replaces the mount under a running container.
package drills

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	program = flag.String("program", "", "the built almagest")
	madeup  = flag.String("madeup", "", "the built maker of books")
	image   = flag.String("image", "", "a local Almagest image, for the drill in a container")
)

// bigSize is large enough that a copy at 2 MB a second takes about 15 seconds. That leaves time to kill rclone in the middle.
const bigSize = 30 << 20

// run does a command that must work, and gives what it printed.
func run(t *testing.T, env []string, name string, args ...string) string {
	t.Helper()
	command := exec.Command(name, args...)
	command.Env = append(os.Environ(), env...)
	output, err := command.CombinedOutput()

	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, output)
	}

	return string(output)
}

func eventually(t *testing.T, what string, limit time.Duration, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(limit)

	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("never happened: %s", what)
		}

		time.Sleep(100 * time.Millisecond)
	}
}

// mount is one rclone mount of the folder source on the folder at.
type mount struct {
	source, at string
	process    *exec.Cmd
}

// start mounts with a speed limit such as "2M", which is 2 MiB a second.
func (m *mount) start(t *testing.T, limit string, options ...string) {
	t.Helper()
	log := &bytes.Buffer{}
	args := []string{"mount", m.source, m.at, "--read-only", "--dir-cache-time", "1s", "--vfs-cache-mode", "off", "--bwlimit", limit, "--allow-other"}
	// A later option wins, so options can change the ones above.
	m.process = exec.Command("rclone", append(args, options...)...)
	m.process.Stdout, m.process.Stderr = log, log

	if err := m.process.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("rclone said:\n%s", log)
		}
	})
	// A dead mount is in the list too, so the folder must also answer.
	eventually(t, "the mount is there", 30*time.Second, func() bool {
		entries, err := os.ReadDir(m.at)

		return m.mounted() && err == nil && len(entries) > 0
	})
}

// kill ends rclone without any chance to say goodbye, as a crash would. The folder stays mounted and answers every question with an error.
func (m *mount) kill() {
	if m.process == nil {
		return
	}

	m.process.Process.Kill()
	m.process.Wait()
	m.process = nil
}

// mounted asks the list of the system. A dead mount is still in it.
func (m *mount) mounted() bool {
	list, err := os.ReadFile("/proc/self/mounts")

	return err == nil && strings.Contains(string(list), " "+m.at+" ")
}

// unmount removes the dead mount. An ordinary, empty folder is left, as after a restart of the computer without the cloud.
func (m *mount) unmount(t *testing.T) {
	t.Helper()
	m.kill()

	if !m.mounted() {
		return
	}

	// -z also removes a mount that somebody still uses.
	output, err := exec.Command("fusermount3", "-u", "-z", m.at).CombinedOutput()

	if m.mounted() {
		t.Logf("fusermount3 did not remove the mount: %v %s", err, output)
		run(t, nil, "sudo", "umount", "-l", m.at)
	}

	if m.mounted() {
		t.Fatalf("%s is still mounted", m.at)
	}
}

// client talks to one running Almagest.
type client struct {
	address, token string
}

func (c *client) request(t *testing.T, method, path string, body any) *http.Response {
	t.Helper()
	data, err := json.Marshal(body)

	if err != nil {
		t.Fatal(err)
	}

	request, err := http.NewRequestWithContext(t.Context(), method, c.address+path, bytes.NewReader(data))

	if err != nil {
		t.Fatal(err)
	}

	request.Header.Set("Content-Type", "application/json")

	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}

	answer, err := http.DefaultClient.Do(request)

	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}

	return answer
}

// ask sends a request, wants this status and reads the JSON of the answer into target.
func (c *client) ask(t *testing.T, method, path string, body any, want int, target any) {
	t.Helper()
	answer := c.request(t, method, path, body)
	defer answer.Body.Close()
	text, err := io.ReadAll(answer.Body)

	if err != nil || answer.StatusCode != want {
		t.Fatalf("%s %s = %s %s %v, want %d", method, path, answer.Status, text, err, want)
	}

	if target != nil {
		if err := json.Unmarshal(text, target); err != nil {
			t.Fatalf("%s %s: %v in %s", method, path, err, text)
		}
	}
}

// signUp makes the owner account with the code of the server and keeps the token of an app.
func (c *client) signUp(t *testing.T, code string) {
	t.Helper()
	password := rand.Text()
	c.ask(t, "POST", "/api/v1/auth/setup", map[string]string{"code": code, "username": "drill", "password": password}, 201, nil)
	var signIn struct{ Token string }
	c.ask(t, "POST", "/api/v1/auth/token", map[string]string{"username": "drill", "password": password, "label": "drill"}, 201, &signIn)
	c.token = signIn.Token
}

var codePattern = regexp.MustCompile(`[A-Z2-7]{5}(-[A-Z2-7]{5}){3}`)

type book struct {
	ID, Title string
	Missing   bool
}

// books gives all books of the server, page by page.
func (c *client) books(t *testing.T) []book {
	t.Helper()
	var all []book
	after := ""

	for {
		var page struct {
			Items []book
			Next  *string
		}
		c.ask(t, "GET", "/api/v1/books?limit=100"+after, nil, 200, &page)
		all = append(all, page.Items...)

		if page.Next == nil {
			return all
		}

		after = "&after=" + *page.Next
	}
}

// nothingLost checks that there are at least count books and that none of them is missing.
func (c *client) nothingLost(t *testing.T, when string, count int) {
	t.Helper()
	books := c.books(t)

	for _, book := range books {
		if book.Missing {
			t.Fatalf("%s: %q is marked missing", when, book.Title)
		}
	}

	if len(books) < count {
		t.Fatalf("%s: %d books, want %d or more", when, len(books), count)
	}
}

type scanning struct {
	Running *struct{ Phase string }
}

// startScan starts a scan of everything.
func (c *client) startScan(t *testing.T) {
	t.Helper()
	c.ask(t, "POST", "/api/v1/scans", map[string]string{"id": ""}, 202, nil)
}

// scanEnded waits for the end of the scan. A dead mount can hold one call for 60 seconds.
func (c *client) scanEnded(t *testing.T) {
	t.Helper()
	eventually(t, "the scan ends", 3*time.Minute, func() bool {
		var now scanning
		c.ask(t, "GET", "/api/v1/scans", nil, 200, &now)

		return now.Running == nil
	})
}

func (c *client) scan(t *testing.T) {
	t.Helper()
	c.startScan(t)
	c.scanEnded(t)
}

// source gives the state of the library folder, and why it is not OK.
func (c *client) source(t *testing.T) (state, detail string) {
	t.Helper()
	var page struct {
		Sources []struct{ State, Detail string }
	}
	c.ask(t, "GET", "/api/v1/books?limit=1", nil, 200, &page)

	return page.Sources[0].State, page.Sources[0].Detail
}

type bookFile struct {
	ID   string
	Size int64
	Path string
	Copy struct {
		State  string
		Reason *string
	}
}

// fileNamed gives the file of a book whose path is name.
func (c *client) fileNamed(t *testing.T, name string) bookFile {
	t.Helper()

	for _, book := range c.books(t) {
		var details struct{ Editions []struct{ Files []bookFile } }
		c.ask(t, "GET", "/api/v1/books/"+book.ID, nil, 200, &details)

		if file := details.Editions[0].Files[0]; file.Path == name {
			return file
		}
	}

	t.Fatalf("no book has the file %s", name)

	return bookFile{}
}

func (c *client) download(t *testing.T, id string) (status int, data []byte, err error) {
	t.Helper()
	answer := c.request(t, "GET", "/api/v1/files/"+id+"/download", nil)
	defer answer.Body.Close()
	data, err = io.ReadAll(answer.Body)

	return answer.StatusCode, data, err
}

// makeBooks makes a folder with made-up books and gives the content of the large one.
func makeBooks(t *testing.T, folder string, count int) []byte {
	t.Helper()
	run(t, nil, *madeup, "-dir", folder, "-books", strconv.Itoa(count))
	big := make([]byte, bigSize)
	rand.Read(big)

	for name, content := range map[string][]byte{"big.mobi": big, "small.mobi": []byte("a small book"), "other.mobi": []byte("another small book")} {
		if err := os.WriteFile(filepath.Join(folder, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	return big
}

func folders(t *testing.T, root string, names ...string) {
	t.Helper()

	for _, name := range names {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// settings writes a settings file with one library on a slow storage of the kind that rclone makes.
func settings(t *testing.T, path, folder string) {
	t.Helper()
	text := fmt.Sprintf(`libraries:
  - id: books
    kind: ebooks
    folders:
      - path: %s
        storage: cloud
storages:
  cloud:
    speed: slow
    type: fuse.rclone
cache:
  min_free: 0
`, folder)

	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")

	if err != nil {
		t.Fatal(err)
	}

	defer listener.Close()

	return listener.Addr().String()
}

// serve starts the program and makes the owner account.
func serve(t *testing.T, data, config string) *client {
	t.Helper()
	address := freeAddress(t)
	env := []string{"ALMAGEST_DATA_DIR=" + data, "ALMAGEST_CONFIG=" + config, "ALMAGEST_SERVER_LISTEN=" + address}
	log := &bytes.Buffer{}
	command := exec.Command(*program, "serve")
	command.Env = append(os.Environ(), env...)
	command.Stdout, command.Stderr = log, log

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		command.Process.Signal(os.Interrupt)
		command.Wait()

		if t.Failed() {
			t.Logf("almagest said:\n%s", log)
		}
	})
	c := &client{address: "http://" + address}
	eventually(t, "the server is ready", 30*time.Second, func() bool {
		answer, err := http.Get(c.address + "/readyz")

		if err == nil {
			answer.Body.Close()
		}

		return err == nil && answer.StatusCode == 200
	})
	c.signUp(t, codePattern.FindString(run(t, env, *program, "setup")))

	return c
}

// TestKilledMount kills rclone during a scan and during a copy.
func TestKilledMount(t *testing.T) {
	if *program == "" || *madeup == "" {
		t.Fatal("this test needs -program and -madeup")
	}

	root := t.TempDir()
	folders(t, root, "cloud", "mount", "data")
	cloud := filepath.Join(root, "cloud")
	big := makeBooks(t, cloud, 30)
	m := &mount{source: cloud, at: filepath.Join(root, "mount")}
	t.Cleanup(func() { m.unmount(t) })
	m.start(t, "2M")
	settings(t, filepath.Join(root, "almagest.yml"), m.at)
	c := serve(t, filepath.Join(root, "data"), filepath.Join(root, "almagest.yml"))
	c.scan(t)
	const first = 33
	c.nothingLost(t, "after the first scan", first)

	// New books arrive, and opening them is slow. rclone dies while the scan does that.
	m.unmount(t)
	run(t, nil, *madeup, "-dir", cloud, "-books", "80")
	m.start(t, "64k")
	c.startScan(t)
	eventually(t, "the scan opens books", time.Minute, func() bool {
		var now scanning
		c.ask(t, "GET", "/api/v1/scans", nil, 200, &now)

		if now.Running == nil {
			t.Fatal("the scan was over before rclone could be killed")
		}

		return now.Running.Phase == "OPENING"
	})
	m.kill()
	c.scanEnded(t)
	c.nothingLost(t, "rclone died during a scan", first)
	c.scan(t)
	c.nothingLost(t, "a scan of the dead mount", first)
	m.unmount(t)
	// After three failures in a row, Almagest leaves a storage alone for 30 seconds. Without this wait the scans below would not ask it.
	time.Sleep(31 * time.Second)
	// Two scans, because a file is missing only when two scans do not find it.
	c.scan(t)
	c.scan(t)
	c.nothingLost(t, "scans of the empty folder", first)

	// The detail names the kind of storage that should be there, so the scans really looked at the empty folder.
	if state, detail := c.source(t); state != "UNREACHABLE" || !strings.Contains(detail, "fuse.rclone") {
		t.Fatalf("an empty folder in the place of the mount: state %s %q", state, detail)
	}

	// The mount comes back at the same place. The server was not restarted.
	m.start(t, "2M")
	c.scan(t)
	c.nothingLost(t, "after the mount came back", 83)

	if state, _ := c.source(t); state != "OK" {
		t.Fatalf("state %s after the mount came back", state)
	}

	small, other, large := c.fileNamed(t, "small.mobi"), c.fileNamed(t, "other.mobi"), c.fileNamed(t, "big.mobi")

	if status, data, err := c.download(t, small.ID); status != 200 || string(data) != "a small book" || err != nil {
		t.Fatalf("small = %d %q %v", status, data, err)
	}

	// rclone dies while the large book is copied and sent at the same time.
	answer := c.request(t, "GET", "/api/v1/files/"+large.ID+"/download", nil)
	start := make([]byte, 1<<20)

	if _, err := io.ReadFull(answer.Body, start); err != nil || answer.StatusCode != 200 || answer.ContentLength != bigSize {
		t.Fatalf("the start of the large book: %d, %v", answer.StatusCode, err)
	}

	m.kill()
	rest, err := io.ReadAll(answer.Body)
	answer.Body.Close()
	got := len(start) + len(rest)

	if err == nil || got >= bigSize {
		t.Fatalf("a broken copy gave %d of %d bytes, error %v", got, bigSize, err)
	}

	eventually(t, "the half copy is removed", 2*time.Minute, func() bool {
		left, err := os.ReadDir(filepath.Join(root, "data", "blobs", "tmp"))

		return err == nil && len(left) == 0
	})

	if file := c.fileNamed(t, "big.mobi"); file.Copy.State != "FAILED" || file.Copy.Reason == nil || *file.Copy.Reason != "storage-off" {
		t.Fatalf("the copy of the large book: %+v", file.Copy)
	}

	// A copied book needs no mount. The others say why they cannot come.
	if status, data, err := c.download(t, small.ID); status != 200 || string(data) != "a small book" || err != nil {
		t.Fatalf("a copied book with a dead mount = %d %v", status, err)
	}

	if status, data, _ := c.download(t, other.ID); status != 503 || !strings.Contains(string(data), "storage-off") {
		t.Fatalf("an uncopied book with a dead mount = %d %s", status, data)
	}

	m.unmount(t)
	m.start(t, "100M")
	// The server notices with the next question that the folder is back. The door may wait 30 seconds after three failures.
	var data []byte
	eventually(t, "the large book comes", 2*time.Minute, func() bool {
		var status int
		status, data, err = c.download(t, large.ID)

		return status == 200
	})

	if err != nil || sha256.Sum256(data) != sha256.Sum256(big) {
		t.Fatalf("the large book: %d bytes, %v", len(data), err)
	}

	c.nothingLost(t, "at the end", 83)
}

// TestReplacedMountInContainer is storage case 12: the container gets the folder around the mount with "rslave", so a new mount reaches
// it without a restart.
func TestReplacedMountInContainer(t *testing.T) {
	if *image == "" || *madeup == "" {
		t.Skip("needs -image and -madeup")
	}

	root := t.TempDir()
	folders(t, root, "cloud", "parent/books", "config")
	cloud := filepath.Join(root, "cloud")
	makeBooks(t, cloud, 5)
	m := &mount{source: cloud, at: filepath.Join(root, "parent", "books")}
	t.Cleanup(func() { m.unmount(t) })
	m.start(t, "100M")
	settings(t, filepath.Join(root, "config", "almagest.yml"), "/library/books")

	// The container runs as another user, so it must be able to reach the folders of this test.
	for _, path := range []string{filepath.Dir(root), root, filepath.Join(root, "parent"), filepath.Join(root, "config")} {
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	name := "almagest-drill-" + strings.ToLower(rand.Text()[:8])
	t.Cleanup(func() {
		if t.Failed() {
			output, _ := exec.Command("docker", "logs", name).CombinedOutput()
			t.Logf("the container said:\n%s", output)
		}

		exec.Command("docker", "rm", "-f", "-v", name).Run()
	})
	run(t, nil, "docker", "run", "--detach", "--name", name, "--publish", "127.0.0.1::8080", "--read-only", "--cap-drop", "ALL",
		"--volume", "/data", "--volume", filepath.Join(root, "parent")+":/library:ro,rslave",
		"--volume", filepath.Join(root, "config")+":/config:ro", "--env", "ALMAGEST_CONFIG=/config/almagest.yml", *image)
	c := &client{address: "http://" + strings.TrimSpace(run(t, nil, "docker", "port", name, "8080/tcp"))}
	eventually(t, "the server is ready", 30*time.Second, func() bool {
		answer, err := http.Get(c.address + "/readyz")

		if err == nil {
			answer.Body.Close()
		}

		return err == nil && answer.StatusCode == 200
	})
	c.signUp(t, codePattern.FindString(run(t, nil, "docker", "exec", name, "/almagest", "setup")))
	c.scan(t)
	c.nothingLost(t, "in the container", 8)
	other := c.fileNamed(t, "other.mobi")

	// rclone starts again and makes a new mount at the same place.
	m.unmount(t)
	c.scan(t)
	c.nothingLost(t, "without the mount", 8)

	if status, _, _ := c.download(t, other.ID); status != 503 {
		t.Fatalf("without the mount: %d", status)
	}

	m.start(t, "100M")
	eventually(t, "the book comes through the new mount", 2*time.Minute, func() bool {
		status, data, err := c.download(t, other.ID)

		return status == 200 && err == nil && string(data) == "another small book"
	})
}

// TestRefreshThenScan runs the example script against a mount that keeps its list of folders for an hour, like a real PikPak mount.
func TestRefreshThenScan(t *testing.T) {
	if *program == "" || *madeup == "" {
		t.Fatal("this test needs -program and -madeup")
	}

	root := t.TempDir()
	folders(t, root, "cloud", "mount", "data")
	cloud := filepath.Join(root, "cloud")
	makeBooks(t, cloud, 3)
	control := freeAddress(t)
	m := &mount{source: cloud, at: filepath.Join(root, "mount")}
	t.Cleanup(func() { m.unmount(t) })
	m.start(t, "100M", "--dir-cache-time", "1h", "--rc", "--rc-addr", control, "--rc-no-auth")
	settings(t, filepath.Join(root, "almagest.yml"), m.at)
	c := serve(t, filepath.Join(root, "data"), filepath.Join(root, "almagest.yml"))
	c.scan(t)
	const first = 6
	c.nothingLost(t, "after the first scan", first)
	var made struct{ Token string }
	c.ask(t, "POST", "/api/v1/credentials", map[string]string{"kind": "scan_token", "label": "uploads"}, 201, &made)
	token := filepath.Join(root, "token")

	if err := os.WriteFile(token, []byte(made.Token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(cloud, "new-upload.mobi"), []byte("a new book"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Without a refresh, the mount still shows its old list.
	c.scan(t)

	if got := len(c.books(t)); got != first {
		t.Fatalf("the mount showed the new file without a refresh: %d books", got)
	}

	output := run(t, []string{"MOUNT_DIR=" + m.at, "SCAN_URL=" + c.address + "/", "SCAN_TOKEN_FILE=" + token, "RC_URL=http://" + control, "WAIT_SECONDS=2"},
		"sh", "../../../scripts/refresh-then-scan.sh")

	if strings.Contains(output, made.Token) {
		t.Fatalf("the script printed the token: %s", output)
	}

	eventually(t, "the new book is there", time.Minute, func() bool { return len(c.books(t)) == first+1 })
}
