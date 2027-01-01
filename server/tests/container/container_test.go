//go:build container

// Package container tests the built Almagest image. Run from the repository root:
//
//	docker build -t almagest .
//	cd server
//	go test -tags container ./tests/container -count=1 -image almagest
//
// The first line keeps this file out of the normal "go test ./...", which must work without Docker.
package container

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"debug/buildinfo"
	"encoding/json"
	"flag"
	"fmt"
	picture "image" // The name image belongs to the variable below.
	"image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// image points to the text after -image, for example "almagest". It points to "" without the flag.
var image = flag.String("image", "", "local Almagest image to test")

// TestContainerKeepsData stops, cuts off and replaces the container. The database must survive each time.
func TestContainerKeepsData(t *testing.T) {
	volume := createVolume(t)

	if !t.Run("restart", func(t *testing.T) {
		ctx := t.Context()
		name := startServer(t, volume+":/data", true)
		baseURL := healthyURL(t, name)
		checkDatabase(t, name, 1, true)
		checkHTTP(t, baseURL)

		// "docker stop" sends SIGTERM and kills after 10 seconds. A killed program gives exit code 137, not 0.
		docker(t, ctx, "stop", name)
		exitCode := docker(t, ctx, "inspect", "--format", "{{.State.ExitCode}}", name)
		logs := docker(t, ctx, "logs", name)
		// LastIndexByte is the place of the last line end. The text after it is {"msg":"stopped",...}.
		lastLine := logs[strings.LastIndexByte(logs, '\n')+1:]
		var last logRecord

		if exitCode != "0" || json.Unmarshal([]byte(lastLine), &last) != nil || last.Message != "stopped" {
			t.Fatalf("%s stopped with exit code %s, want 0 and a final stopped record\n%s", name, exitCode, logs)
		}

		docker(t, ctx, "start", name)
		healthyURL(t, name)
		checkDatabase(t, name, 2, false)

		// "docker kill" gives the program no time to close the database, like a power cut.
		docker(t, ctx, "kill", name)
		docker(t, ctx, "wait", name)
		docker(t, ctx, "start", name)
		healthyURL(t, name)
		checkDatabase(t, name, 3, false)
	}) {
		return
	}

	// The restart part above has removed its container. The volume stays until this test ends.
	// A new container on an old volume is what an update does.
	name := startServer(t, volume+":/data", true)
	healthyURL(t, name)
	checkDatabase(t, name, 1, false)
}

// TestContainerEasyStart uses only a port and a volume, like the README, and the image's own user.
func TestContainerEasyStart(t *testing.T) {
	name := startServer(t, createVolume(t)+":/data", false)
	healthyURL(t, name)
}

// smallEPUB builds an EPUB that has only a title, an author and a cover.
func smallEPUB(t *testing.T, title string) string {
	t.Helper()
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	var cover bytes.Buffer

	if err := png.Encode(&cover, picture.NewGray(picture.Rect(0, 0, 20, 30))); err != nil {
		t.Fatal(err)
	}

	for name, text := range map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="content.opf"/></rootfiles></container>`,
		"content.opf": "<package><metadata><title>" + title + "</title><creator>Frank Herbert</creator></metadata>" +
			`<manifest><item id="c" href="c.png" media-type="image/png" properties="cover-image"/></manifest></package>`,
		"c.png": cover.String(),
	} {
		out, err := w.Create(name)

		if err != nil {
			t.Fatal(err)
		}

		if _, err := out.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	return archive.String()
}

// TestContainerScan uses the strict container as in the README: books and settings are mounted read-only, and the command runs inside.
func TestContainerScan(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "almagest.yml")
	// 0755 and 0644 let every user read, also the user 10002 of the container.
	files := map[string]string{
		settings: "libraries:\n  - id: novels\n    name: Novels\n    kind: ebooks\n    folders:\n      - /library/Novels\n",
		filepath.Join(dir, "books", "Novels", "Herbert", "dune_v2.epub"): smallEPUB(t, "Dune"),
		filepath.Join(dir, "books", "Novels", "Emma.pdf"):                "%PDF-1.7 made up",
	}

	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	name := startServer(t, createVolume(t)+":/data", true, "--volume", filepath.Join(dir, "books")+":/library:ro",
		"--volume", settings+":/config/almagest.yml:ro", "--env", "ALMAGEST_CONFIG=/config/almagest.yml", "--env", "TZ=Asia/Tokyo")
	healthyURL(t, name)
	const want = `Novels
  folder /library/Novels
  2 files: 2 new, 0 changed, 0 the same
    Emma.pdf
    Herbert/dune_v2.epub
  opening 2 new or changed books in /library/Novels
  2 books opened, 1 with a cover
    Dune, Frank Herbert (Herbert/dune_v2.epub)
    Emma (Emma.pdf)`

	if got := docker(t, t.Context(), "exec", name, "/almagest", "scan", "--files", "--books"); got != want {
		t.Fatalf("scan printed\n%s\nwant\n%s", got, want)
	}

	// "daily 02:00" uses this clock. The image must know the time zones, and Tokyo is always 9 hours ahead of UTC.
	if logs := docker(t, t.Context(), "logs", name); !strings.Contains(logs, "+09:00\"") {
		t.Fatalf("the log does not use the time of Tokyo\n%s", logs)
	}

	// The catalog survives a restart, so nothing is new the second time, and no book is opened again.
	docker(t, t.Context(), "restart", name)
	healthyURL(t, name)

	if got := docker(t, t.Context(), "exec", name, "/almagest", "scan", "novels"); !strings.Contains(got, "2 files: 0 new, 0 changed, 2 the same") || strings.Contains(got, "opening") {
		t.Fatalf("second scan printed\n%s\nwant 2 the same and no opened book", got)
	}
}

// TestContainerSetup makes the first account in the strict container, with a code from "docker exec". The account survives a new start.
func TestContainerSetup(t *testing.T) {
	name := startServer(t, createVolume(t)+":/data", true)
	baseURL := healthyURL(t, name)
	printed := docker(t, t.Context(), "exec", name, "/almagest", "setup")
	code := regexp.MustCompile(`[A-Z2-7]{5}(-[A-Z2-7]{5}){3}`).FindString(printed)

	if code == "" {
		t.Fatalf("setup printed %q, want a code", printed)
	}

	// A new password for each run. The body stays the same for both requests.
	password := rand.Text()
	body := fmt.Sprintf(`{"code":%q,"username":"anna","password":%q}`, code, password)
	client := &http.Client{Timeout: 30 * time.Second}
	defer client.CloseIdleConnections()
	post := func(baseURL string, want int) {
		t.Helper()
		begin := time.Now()
		resp, err := client.Post(baseURL+"/api/v1/auth/setup", "application/json", strings.NewReader(body))

		if err != nil {
			t.Fatal(err)
		}

		defer resp.Body.Close()
		t.Logf("setup answered %s after %s", resp.Status, time.Since(begin))

		if resp.StatusCode != want {
			t.Fatalf("setup = %s, want %d", resp.Status, want)
		}
	}
	post(baseURL, http.StatusCreated)
	docker(t, t.Context(), "restart", name)
	// The port can change with a restart, so the address is asked again. 409 means that the account is still there.
	post(healthyURL(t, name), http.StatusConflict)

	if logs := docker(t, t.Context(), "logs", name); !strings.Contains(logs, "no account yet") || strings.Contains(logs, code) || strings.Contains(logs, password) {
		t.Fatal("want the hint about the command in the log, and neither the code nor the password")
	}
}

// TestContainerReadOnlyData checks that a data folder without write access stops the start with advice.
func TestContainerReadOnlyData(t *testing.T) {
	name := startServer(t, createVolume(t)+":/data:ro", true)
	// "docker wait" waits until the container ends and prints its exit code, here "1".
	code := docker(t, t.Context(), "wait", name)
	logs := docker(t, t.Context(), "logs", name)

	if code != "1" || !strings.Contains(logs, "cannot write to /data") || !strings.Contains(logs, `Mount the data folder /data without ":ro"`) {
		t.Fatalf("%s wait returned %q, want 1 with the read-only /data message\n%s", name, code, logs)
	}
}

// TestContainerLabels compares the labels with what the program inside says about itself.
func TestContainerLabels(t *testing.T) {
	ctx := t.Context()
	output := docker(t, ctx, "image", "inspect", "--format", "{{json .Config}}", *image)
	var config struct {
		User   string
		Labels map[string]string
	}

	if err := json.Unmarshal([]byte(output), &config); err != nil {
		t.Fatalf("read image config: %v\n%s", err, output)
	}

	// "nonroot" has no colon, so user is "nonroot". "0:0" would give "0", which is root.
	user, _, _ := strings.Cut(config.User, ":")

	if user == "" || user == "0" || user == "root" {
		t.Fatalf("image user = %q, want a non-root user", config.User)
	}

	version := config.Labels["org.opencontainers.image.version"]
	revision := config.Labels["org.opencontainers.image.revision"]

	if strings.TrimSpace(version) == "" || strings.TrimSpace(revision) == "" {
		t.Fatalf("image version = %q, revision = %q, want both labels set", version, revision)
	}

	name := containerName(t)
	output = docker(t, ctx, "run", "--name", name, "--pull", "never", *image, "version")
	lines := strings.Split(output, "\n")

	if len(lines) < 2 || lines[0] != "almagest "+version || lines[1] != "commit "+revision {
		t.Fatalf("version output = %q, want almagest %s and commit %s", output, version, revision)
	}
}

// TestContainerNotices reads from the finished program which packages are in it, and looks for each one in the notices that the same program serves.
func TestContainerNotices(t *testing.T) {
	name := startServer(t, createVolume(t)+":/data", true)
	baseURL := healthyURL(t, name)
	program := filepath.Join(t.TempDir(), "almagest")
	docker(t, t.Context(), "cp", name+":/almagest", program)
	info, err := buildinfo.ReadFile(program)

	if err != nil {
		t.Fatal(err)
	}

	read := func(file string) string {
		t.Helper()
		client := &http.Client{Timeout: 5 * time.Second}
		defer client.CloseIdleConnections()
		resp, err := client.Get(baseURL + "/licences/" + file)

		if err != nil {
			t.Fatal(err)
		}

		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)

		// A page that does not exist is answered with the app, and that is HTML.
		if err != nil || resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
			t.Fatalf("GET /licences/%s: %s, %s, error %v", file, resp.Status, resp.Header.Get("Content-Type"), err)
		}

		return string(body)
	}
	server := read("server.txt")

	if len(info.Deps) < 5 || !strings.Contains(server, "\nThe Go standard library\n") {
		t.Fatalf("%d packages in the program, want more, and the licence of Go", len(info.Deps))
	}

	for _, module := range info.Deps {
		if !strings.Contains(server, "\n"+module.Path+" "+module.Version+"\n") {
			t.Errorf("no licence of %s %s", module.Path, module.Version)
		}
	}

	web := read("web.txt")

	for _, part := range []string{"## svelte - ", "## @sveltejs/kit - ", "Permission is hereby granted"} {
		if !strings.Contains(web, part) {
			t.Errorf("no %q in the licences of the web page", part)
		}
	}

	for _, file := range []string{"fraunces.txt", "dm-sans.txt", "lucide.txt"} {
		if read(file) == "" {
			t.Errorf("%s is empty", file)
		}
	}
}

// createVolume returns a name such as "almagest-test-k3v9..." and removes that volume after the test.
func createVolume(t *testing.T) string {
	t.Helper()
	name := "almagest-test-" + strings.ToLower(rand.Text())
	docker(t, t.Context(), "volume", "create", name)
	t.Cleanup(func() { cleanupDocker(t, "volume", "rm", name) })
	return name
}

// containerName returns a new name and removes the container with that name after the test.
// Cleanup runs the newest entry first, so a container is gone before its volume is removed.
func containerName(t *testing.T) string {
	t.Helper()
	name := "almagest-test-" + strings.ToLower(rand.Text())
	t.Cleanup(func() {
		if t.Failed() {
			cleanupDocker(t, "logs", name)
		}

		cleanupDocker(t, "rm", "--force", name)
	})
	return name
}

// startServer starts the image and returns at once. healthyURL then waits until it works. options are more words for "docker run".
func startServer(t *testing.T, mount string, strict bool, options ...string) string {
	t.Helper()
	name := containerName(t)
	// 127.0.0.1::8080 has no port in the middle, so Docker picks a free one on this computer only.
	args := []string{"run", "--detach", "--name", name, "--pull", "never",
		"--publish", "127.0.0.1::8080", "--health-start-interval", "1s", "--volume", mount}

	if strict {
		// 10002 is not the image's own user 65532. It shows that any user can write to a new volume.
		args = append(args, "--user", "10002:10002", "--read-only", "--cap-drop", "ALL",
			"--security-opt", "no-new-privileges", "--pids-limit", "128", "--memory", "512m",
			"--tmpfs", "/tmp:rw,nosuid,nodev,size=64m,mode=1777")
	}

	args = append(args, options...)
	docker(t, t.Context(), append(args, *image)...)
	return name
}

// healthyURL waits for the health check inside the image and returns "http://127.0.0.1:49153".
func healthyURL(t *testing.T, name string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	for {
		// A container without a check has no Health object. JSON leaves Health nil.
		// ctx is not used here. It would end this command after 40 seconds and hide the reason printed below.
		output := docker(t, t.Context(), "inspect", "--format", "{{json .State}}", name)
		var state struct {
			Running bool
			Health  *struct{ Status string }
		}

		switch err := json.Unmarshal([]byte(output), &state); {
		case err != nil:
			t.Fatalf("read %s state: %v\n%s", name, err, output)
		case state.Health == nil:
			t.Fatalf("%s has no Docker health check\n%s", name, output)
		case !state.Running || state.Health.Status == "unhealthy":
			t.Fatalf("%s stopped or became unhealthy\n%s", name, output)
		case state.Health.Status == "healthy":
			// The port can be 127.0.0.1:49153 on this start. Docker assigns it at each start.
			return "http://" + docker(t, t.Context(), "port", name, "8080/tcp")
		}

		select {
		case <-ctx.Done():
			t.Fatalf("%s did not become healthy: %v\n%s", name, ctx.Err(), output)
		case <-ticker.C:
		}
	}
}

// logRecord is the part of a JSON log line that the tests read. Other fields are ignored.
type logRecord struct {
	Message string          `json:"msg"`
	Path    string          `json:"path"`
	Applied json.RawMessage `json:"applied"`
}

// checkDatabase reads the log of every start so far. count is 2 after one restart, because Docker keeps old lines.
func checkDatabase(t *testing.T, name string, count int, fresh bool) {
	t.Helper()
	logs := docker(t, t.Context(), "logs", name)
	var last logRecord
	var seen int

	for _, line := range strings.Split(logs, "\n") {
		var record logRecord

		if json.Unmarshal([]byte(line), &record) == nil && record.Message == "database" {
			last = record
			seen++
		}
	}

	if seen != count || last.Path != "/data/db/almagest.db" {
		t.Fatalf("%s has %d database records, want %d with last path /data/db/almagest.db\n%s", name, seen, count, logs)
	}

	// A fresh volume logs a list of migrations. Later starts log null.
	var applied []string
	err := json.Unmarshal(last.Applied, &applied)

	if err != nil || (fresh && len(applied) == 0) || (!fresh && string(last.Applied) != "null") {
		t.Fatalf("%s applied = %s, want a nonempty list on a fresh volume and null on restart", name, last.Applied)
	}
}

func checkHTTP(t *testing.T, baseURL string) {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	defer client.CloseIdleConnections()

	// The fallback page has the display: contents wrapper from app.html.
	for _, page := range []struct{ path, marker string }{
		{"/healthz", ""}, {"/readyz", ""}, {"/", "Almagest"}, {"/library/1", `<div style="display: contents">`},
	} {
		resp, err := client.Get(baseURL + page.path)

		if err != nil {
			t.Fatalf("GET %s: %v", page.path, err)
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()

		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: %s, read error %v, want 200", page.path, resp.Status, err)
		}

		media := resp.Header.Get("Content-Type")
		appBody := bytes.Contains(body, []byte(page.marker)) || bytes.Contains(body, []byte("Almagest"))

		if page.marker != "" && (!strings.HasPrefix(media, "text/html") || !appBody) {
			t.Fatalf("GET %s: Content-Type = %q, want HTML with the app markup", page.path, media)
		}
	}
}

func docker(t *testing.T, ctx context.Context, args ...string) string {
	t.Helper()

	if *image == "" {
		t.Fatal("set -image to the local image to test:\ndocker build -t almagest .\ncd server\ngo test -tags container ./tests/container -count=1 -image almagest")
	}

	output, err := runDocker(ctx, args)

	if err != nil {
		t.Fatal(err)
	}

	return output
}

// cleanupDocker does not use t.Context(), because Go cancels that one before the cleanup starts.
func cleanupDocker(t *testing.T, args ...string) {
	t.Helper()

	if output, err := runDocker(context.Background(), args); err != nil {
		t.Error(err)
	} else if args[0] == "logs" {
		t.Logf("docker logs %s:\n%s", args[1], output)
	}
}

// runDocker runs one command, for example "docker logs NAME", and returns its output without the last line end.
func runDocker(ctx context.Context, args []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	var output, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &stderr

	// Almagest writes its log to standard error, and "docker logs" does the same. Here it is the answer, not an error.
	if args[0] == "logs" {
		cmd.Stderr = &output
	}

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("docker %v: %w (context: %v)\n%s%s", args, err, ctx.Err(), output.Bytes(), stderr.Bytes())
	}

	return strings.TrimSpace(output.String()), nil
}
