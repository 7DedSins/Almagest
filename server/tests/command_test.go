package tests

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// commandTest is the real program with its own data folder, settings file and books.
type commandTest struct {
	exe, dataDir, root string
	env                []string
}

func newCommandTest(t *testing.T, settings string) *commandTest {
	t.Helper()
	c := &commandTest{exe: filepath.Join(testDir(t), "almagest"), dataDir: testDir(t), root: filepath.Join(testDir(t), "library")}

	if runtime.GOOS == "windows" {
		c.exe += ".exe"
	}

	build := exec.CommandContext(t.Context(), "go", "build", "-o", c.exe, "./cmd/almagest")
	build.Dir = ".."

	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	storeOK(t, os.MkdirAll(c.root, 0o755))
	c.settings(t, settings)
	return c
}

func (c *commandTest) settings(t *testing.T, text string) {
	t.Helper()
	c.env = almagestEnv("127.0.0.1:0", c.dataDir)

	if text != "" {
		file := filepath.Join(filepath.Dir(c.root), "almagest.yml")
		storeOK(t, os.WriteFile(file, []byte(strings.ReplaceAll(text, "ROOT", c.root)), 0o600))
		c.env = append(c.env, "ALMAGEST_CONFIG="+file)
	}
}

func (c *commandTest) book(t *testing.T, name string) string {
	t.Helper()
	file := filepath.Join(c.root, filepath.FromSlash(name))
	storeOK(t, os.MkdirAll(filepath.Dir(file), 0o755))
	storeOK(t, os.WriteFile(file, []byte(goodBook), 0o644))
	return file
}

// migrate does what the server does at its first start.
func (c *commandTest) migrate(t *testing.T) *store.Catalog {
	t.Helper()
	db, catalog := storeTestDB(t, c.dataDir)
	t.Cleanup(func() { db.Close() })
	return catalog
}

// run starts the program and compares its exit code. ROOT in the output stands for the library folder.
func (c *commandTest) run(t *testing.T, code int, args ...string) (out, errOut string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.exe, args...)
	cmd.Env = c.env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError

	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}

	if got := cmd.ProcessState.ExitCode(); got != code {
		t.Errorf("%v ended with %d, want %d\n%s%s", args, got, code, stdout.String(), stderr.String())
	}

	return strings.ReplaceAll(stdout.String(), c.root, "ROOT"), strings.ReplaceAll(stderr.String(), c.root, "ROOT")
}

const commandSettings = "libraries:\n  - id: novels\n    name: Novels\n    kind: ebooks\n    folders:\n      - ROOT\n"

func TestScanCommand(t *testing.T) {
	c := newCommandTest(t, commandSettings)
	var files []string

	for i := range 10 {
		files = append(files, c.book(t, fmt.Sprintf("Author/Book %d.epub", i)))
	}

	c.book(t, "readme.txt")

	// The command never upgrades a database. A second program could do the same at that moment.
	if _, errOut := c.run(t, 1, "scan"); errOut != "scan: the database is not ready for this version. Start the server once with \"almagest serve\", then try again\n" {
		t.Errorf("without a database: %q", errOut)
	}

	c.migrate(t)
	out, errOut := c.run(t, 0, "scan")
	storeWant(t, out, "Novels\n  folder ROOT\n  10 files: 10 new, 0 changed, 0 the same\n  left out: 1 text files\n  opening 10 new or changed books in ROOT\n  10 books opened\n")
	storeWant(t, errOut, "")
	out, _ = c.run(t, 0, "scan", "--files", "novels")
	want := "Novels\n  folder ROOT\n  10 files: 0 new, 0 changed, 10 the same\n  left out: 1 text files\n"

	for i := range 10 {
		want += fmt.Sprintf("    Author/Book %d.epub\n", i)
	}

	storeWant(t, out, want)

	// A bad book is no failure of the scan. It is named once, and then left alone.
	bad := c.book(t, "Author/Bad.epub")
	storeOK(t, os.WriteFile(bad, []byte("<html>not found</html>"), 0o644))
	out, _ = c.run(t, 0, "scan")
	storeWant(t, out, "Novels\n  folder ROOT\n  11 files: 1 new, 0 changed, 10 the same\n  left out: 1 text files\n"+
		"  opening 1 new or changed books in ROOT\n  1 books opened, 1 with a problem\n    Author/Bad.epub: the content is not EPUB\n")
	storeOK(t, os.Remove(bad))
	out, _ = c.run(t, 0, "scan")
	storeWant(t, out, "Novels\n  folder ROOT\n  10 files: 0 new, 0 changed, 10 the same\n  left out: 1 text files\n"+
		"  1 files were not found. If the next scan does not find them either, they are missing\n")

	// The title is inside the book. Invisible signs in it are left out. \u202e would turn the rest of the line around. "A b" is sorted as "b, A".
	storeOK(t, os.WriteFile(c.book(t, "Author/x1.epub"), []byte(smallBook("<dc:title>The Hobbit</dc:title>", "")), 0o644))
	storeOK(t, os.WriteFile(c.book(t, "Author/x2.epub"), []byte(smallBook("<dc:title>\u202eA\u00a0b\ufff9</dc:title>", "")), 0o644))
	out, _ = c.run(t, 0, "scan", "--books", "novels")
	want = "  opening 2 new or changed books in ROOT\n  2 books opened\n    A b, Author (Author/x2.epub)\n"

	for i := range 10 {
		want += fmt.Sprintf("    Book %d, Author %d (Author/Book %d.epub)\n", i, i, i)
	}

	want += "    The Hobbit, Author (Author/x1.epub)\n"

	if !strings.HasSuffix(out, want) {
		t.Errorf("--books gave\n%s\nwant at the end\n%s", out, want)
	}

	storeOK(t, os.Remove(filepath.Join(c.root, "Author", "x1.epub")))
	storeOK(t, os.Remove(filepath.Join(c.root, "Author", "x2.epub")))

	for _, file := range files[:6] {
		storeOK(t, os.Remove(file))
	}

	out, _ = c.run(t, 3, "scan")
	storeWant(t, out, "Novels\n  folder ROOT\n  4 files: 0 new, 0 changed, 4 the same\n  left out: 1 text files\n  SUSPECT: 9 known files were not found. Nothing was marked. Check the folder first\n"+
		"  If they are really gone: almagest scan novels --accept 9\n")
	out, _ = c.run(t, 0, "scan", "novels", "--accept", "9")

	if !strings.Contains(out, "  9 files are missing now. Their books and reading places stay\n") {
		t.Errorf("after the yes: %s", out)
	}

	storeOK(t, os.Rename(c.root, c.root+"-away"))
	out, _ = c.run(t, 1, "scan", "--files")
	storeWant(t, out, "Novels\n  folder ROOT\n  NOT REACHABLE: the library folder is not there. Nothing was marked\n")
	unlock, err := store.LockScans(t.Context(), c.dataDir)
	storeOK(t, err)
	defer unlock()

	if _, errOut := c.run(t, 1, "scan"); errOut != "scan: a scan is already running\n" {
		t.Errorf("during another scan: %q", errOut)
	}
}

func TestScanCommandArguments(t *testing.T) {
	c := newCommandTest(t, "")
	const usage = "usage: almagest scan [library or folder] [--files] [--books] [--accept number]\n"

	for _, args := range [][]string{{"a", "b"}, {"--accept"}, {"--accept", "0"}, {"--accept=x"}, {"--accept", "-1"}, {"--file"}, {"-x"}, {"--books", "--books"}, {"--book"}} {
		if out, errOut := c.run(t, 2, append([]string{"scan"}, args...)...); out != "" || !strings.HasSuffix(errOut, usage) || errOut == usage {
			t.Errorf("%v: %q, want the problem and the usage", args, errOut)
		}
	}

	if _, errOut := c.run(t, 2, "help"); !strings.Contains(errOut, usage) {
		t.Errorf("usage = %s, want a line for scan", errOut)
	}

	// Libraries can also come from the browser, so a new database must be made ready first.
	if _, errOut := c.run(t, 1, "scan"); !strings.Contains(errOut, "almagest serve") {
		t.Errorf("before the first start: %q, want the advice to start the server", errOut)
	}

	c.migrate(t)
	// Without libraries, the example must be one that works.
	_, errOut := c.run(t, 1, "scan")
	_, example, found := strings.Cut(errOut, "libraries:\n")
	example, _, _ = strings.Cut(example, "\nSave it")

	if !found || !strings.Contains(errOut, "ALMAGEST_CONFIG") {
		t.Fatalf("message = %s, want an example and the variable", errOut)
	}

	c.settings(t, "libraries:\n"+strings.ReplaceAll(example, "/library/Novels", "ROOT"))
	c.book(t, "a.epub")
	c.migrate(t)
	out, _ := c.run(t, 0, "scan", "--accept=5", "novels")

	if !strings.Contains(out, "1 files: 1 new") {
		t.Errorf("the example gave %s", out)
	}

	if _, errOut := c.run(t, 1, "scan", "x"); errOut != "scan: there is no library or folder \"x\" to scan. There are: novels\n" {
		t.Errorf("unknown library: %q", errOut)
	}

	c.settings(t, "libraries: 5")

	if _, errOut := c.run(t, 1, "scan"); !strings.HasPrefix(errOut, "scan: ") {
		t.Errorf("wrong settings: %q", errOut)
	}
}

// TestServeScansByTimetable starts the real server. A folder that was never scanned is due at once with "every".
func TestServeScansByTimetable(t *testing.T) {
	c := newCommandTest(t, commandSettings+"scan: every 6h\n")
	c.book(t, "a.epub")
	ln := loopbackListener(t)
	addr := ln.Addr().String()
	storeOK(t, ln.Close())
	c.env = append(c.env, "ALMAGEST_SERVER_LISTEN="+addr)
	cmd := exec.Command(c.exe, "serve")
	cmd.Env = c.env
	stderr, err := cmd.StderrPipe()
	storeOK(t, err)
	storeOK(t, cmd.Start())
	t.Cleanup(func() { cmd.Process.Kill() })
	serving, done := make(chan struct{}, 1), make(chan restartResult, 1)
	go readRestartLog(cmd, stderr, serving, done)

	select {
	case <-serving:
	case result := <-done:
		t.Fatalf("serve ended: %v\n%s", result.err, result.log)
	case <-time.After(20 * time.Second):
		t.Fatal("the server did not start")
	}

	catalog := c.migrate(t)
	deadline := time.Now().Add(20 * time.Second)

	for {
		runs, err := catalog.Runs(t.Context(), "novels", 1)
		storeOK(t, err)

		if len(runs) == 1 && runs[0].Outcome == "OK" {
			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("runs = %+v, want one good scan by the server", runs)
		}

		time.Sleep(20 * time.Millisecond)
	}

	// The names are saved, but the server still opens the books. While it does, no other scan can start.
	for {
		unlock, err := store.LockScans(t.Context(), c.dataDir)

		if err == nil {
			storeOK(t, unlock())
			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("the server is still opening books: %v", err)
		}

		time.Sleep(20 * time.Millisecond)
	}

	// The command works while the server uses the same database.
	out, _ := c.run(t, 0, "scan")
	log := stopAlmagest(t, cmd, done)

	if !bytes.Contains(log, []byte(`"msg":"books opened","folder":"novels","opened":1,"bad":0,"later":0`)) {
		t.Errorf("log of the server: %s\nwant a line about the opened book", log)
	}

	if !strings.Contains(out, "1 files: 0 new, 0 changed, 1 the same") || !bytes.Contains(log, []byte(`"msg":"scan finished","folder":"novels","new":1`)) {
		t.Errorf("command said %s\nlog of the server: %s", out, log)
	}
}

func TestServeRefusesWrongFolder(t *testing.T) {
	c := newCommandTest(t, "libraries: [{id: novels, kind: ebooks, folders: [books]}]")

	if _, errOut := c.run(t, 1, "serve"); !strings.Contains(errOut, `library "novels": folder "books" must be a full path`) {
		t.Errorf("serve said %q, want the mistake", errOut)
	}

	// This mistake is only visible in the catalog: the library has ebooks already.
	c.settings(t, commandSettings)
	c.book(t, "a.epub")
	c.migrate(t)
	c.run(t, 0, "scan")
	c.settings(t, strings.ReplaceAll(commandSettings, "ebooks", "audiobooks"))

	for _, command := range []string{"serve", "scan"} {
		if _, errOut := c.run(t, 1, command); !strings.Contains(errOut, "library \"novels\" already has files, so its kind cannot change") {
			t.Errorf("%s said %q, want the mistake", command, errOut)
		}
	}
}
