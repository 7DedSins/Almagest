package tests

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/notices"
)

// noticeFolder makes a folder with the given files, for example {"LICENSE": "MIT"}.
func noticeFolder(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := testDir(t)

	for name, text := range files {
		storeOK(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755))
		storeOK(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644))
	}

	return dir
}

func TestNotices(t *testing.T) {
	goRoot := noticeFolder(t, map[string]string{"LICENSE": "Go licence\r\n\r\n", "PATENTS": "Go patents", "README.md": "Go readme"})
	first := noticeFolder(t, map[string]string{
		"License.txt": "First licence", "NOTICE": "First notice", "license_test.go": "code", "README": "First readme", "sub/LICENSE": "deeper", "AUTHORS": "people", "PATENTS": "First patents", "LICENSES/MIT.txt": "a folder",
	})
	second := noticeFolder(t, map[string]string{"COPYING": "Second licence\nline two\n\n\n", "LICENSE-SQLITE": "Third party"})
	var out bytes.Buffer
	storeOK(t, notices.Write(&out, goRoot, []notices.Module{{Path: "example.org/b", Version: "v2.0.0", Dir: second}, {Path: "example.org/a", Version: "v1.0.0", Dir: first}}))
	line := strings.Repeat("=", 80)
	want := "Almagest contains these packages. Each one is used under its own licence.\n" +
		"\n" + line + "\nThe Go standard library\n" + line + "\n\n--- LICENSE ---\n\nGo licence\n\n--- PATENTS ---\n\nGo patents\n" +
		"\n" + line + "\nexample.org/a v1.0.0\n" + line + "\n\n--- License.txt ---\n\nFirst licence\n\n--- NOTICE ---\n\nFirst notice\n\n--- PATENTS ---\n\nFirst patents\n" +
		"\n" + line + "\nexample.org/b v2.0.0\n" + line + "\n\n--- COPYING ---\n\nSecond licence\nline two\n\n--- LICENSE-SQLITE ---\n\nThird party\n"

	if got := out.String(); got != want {
		t.Errorf("notices =\n%s\nwant\n%s", got, want)
	}
}

// TestNoticesIncomplete: a licence that cannot be found must stop the build of the image, and not be left out.
func TestNoticesIncomplete(t *testing.T) {
	goRoot := noticeFolder(t, map[string]string{"LICENSE": "Go licence"})
	good := notices.Module{Path: "example.org/good", Version: "v1.0.0", Dir: goRoot}
	onlyNotice := noticeFolder(t, map[string]string{"NOTICE": "text", "PATENTS": "text", "sub/LICENSE": "text"})
	folder := noticeFolder(t, map[string]string{"LICENSE/readme": "LICENSE is a folder here"})

	for name, tc := range map[string]struct {
		goRoot  string
		modules []notices.Module
		want    string
	}{
		"no modules":        {goRoot, nil, ""},
		"no licence":        {goRoot, []notices.Module{good, {Path: "example.org/bad", Version: "v1.0.0", Dir: onlyNotice}}, "example.org/bad"},
		"licence folder":    {goRoot, []notices.Module{{Path: "example.org/bad", Version: "v1.0.0", Dir: folder}}, "example.org/bad"},
		"folder is missing": {goRoot, []notices.Module{{Path: "example.org/bad", Version: "v1.0.0", Dir: filepath.Join(folder, "gone")}}, "example.org/bad"},
		"no Dir":            {goRoot, []notices.Module{{Path: "example.org/bad", Version: "v1.0.0"}}, "example.org/bad"},
		"Go has none":       {onlyNotice, []notices.Module{good}, ""},
	} {
		if err := notices.Write(&bytes.Buffer{}, tc.goRoot, tc.modules); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want one with %q", name, err, tc.want)
		}
	}
}

// TestNoticesCommand writes the real file for the real program, as the Dockerfile does.
func TestNoticesCommand(t *testing.T) {
	dir := testDir(t)
	exe := filepath.Join(dir, "notices")

	if runtime.GOOS == "windows" {
		exe += ".exe"
	}

	build := exec.CommandContext(t.Context(), "go", "build", "-o", exe, "./cmd/notices")
	build.Dir = ".."

	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	run := func(args ...string) (string, error) {
		cmd := exec.CommandContext(t.Context(), exe, args...)
		cmd.Dir = ".."
		cmd.Env = append(os.Environ(), "NOTICES_GOOS=linux", "NOTICES_GOARCH=arm64")
		output, err := cmd.CombinedOutput()

		return string(output), err
	}

	if output, err := run(); err == nil || !strings.Contains(output, "-out is required") {
		t.Errorf("without -out: %v, %s", err, output)
	}

	file := filepath.Join(dir, "new", "folder", "server.txt")

	if output, err := run("-out", file); err != nil {
		t.Fatalf("notices: %v\n%s", err, output)
	}

	content, err := os.ReadFile(file)
	storeOK(t, err)
	text := string(content)

	// go.mod is read here too, so a new package cannot be forgotten. Indirect ones may be for tests only, so only some are named.
	for _, want := range []string{"The Go standard library", "modernc.org/sqlite v", "modernc.org/libc v", "golang.org/x/crypto v", "golang.org/x/image v", "gopkg.in/yaml.v3 v", "--- LICENSE-3RD-PARTY.md ---", "--- NOTICE ---", "--- PATENTS ---"} {
		if !strings.Contains(text, want) {
			t.Errorf("the notices have no %q", want)
		}
	}

	// Almagest uses many packages of this module, and the licence stands there once.
	if count := strings.Count(text, "\ngolang.org/x/crypto v"); count != 1 {
		t.Errorf("golang.org/x/crypto stands there %d times", count)
	}

	// kin-openapi is only in the tests, and Almagest itself has its licence elsewhere.
	for _, no := range []string{"kin-openapi", "7DedSins/Almagest/server", "\r"} {
		if strings.Contains(text, no) {
			t.Errorf("the notices contain %q", no)
		}
	}
}
