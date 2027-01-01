package tests

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/release"
)

// TestReleaseTags checks that "0.1.0" skips "0", trials get one tag and invalid versions fail.
func TestReleaseTags(t *testing.T) {
	cases := []struct {
		version string
		want    []string
	}{
		{"0.1.0", []string{"0.1.0", "0.1", "latest"}},
		{"1.2.3", []string{"1.2.3", "1.2", "1", "latest"}},
		{"0.1.0-rc.1", []string{"0.1.0-rc.1"}},
		{"12.34.56-A1.02.B", []string{"12.34.56-A1.02.B"}},
		{"", nil}, {"1.2", nil}, {"v0.1.0", nil}, {"01.2.3", nil}, {"1.02.3", nil}, {"1.2.03", nil},
		{"0.1.0-", nil}, {"0.1.0+build", nil}, {"0.1.0 ", nil}, {"0.1.0\n", nil}, {"latest", nil},
		{"0.1.0-rc..1", nil}, {"0.1.0-rc-1", nil}, {"0.1.0-rc.", nil},
	}

	for _, tc := range cases {
		got, err := release.Tags(tc.version)

		if tc.want == nil {
			wantErr := "version " + strconv.Quote(tc.version) +
				` must look like 0.1.0 or 0.1.0-rc.1, without a "v"`

			if err == nil || err.Error() != wantErr || len(got) != 0 {
				t.Errorf("Tags(%q) = %q, %v, want no tags and %q", tc.version, got, err, wantErr)
			}

			continue
		}

		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("Tags(%q) = %q, %v, want %q and no error", tc.version, got, err, tc.want)
		}
	}
}

// TestReleaseNotes checks that "0.1.0" uses its own body or falls back to "Unreleased" when absent.
func TestReleaseNotes(t *testing.T) {
	cases := []struct {
		name, changelog, notes, section string
		errorParts                      []string
	}{
		{"next heading", "## 0.1.0\n\n### Fixes\nOne\n\n## Other\nTwo", "### Fixes\nOne", "0.1.0", nil},
		{"dated at EOF", "## Unreleased\nLater\n## 0.1.0 - 2027-01-31\n  One  ", "One", "0.1.0", nil},
		{"CRLF", "## 0.1.0\r\n\r\nOne\r\nTwo\r\n## Other\r\nThree", "One\nTwo", "0.1.0", nil},
		{"unreleased", "## Unreleased\nLater", "Later", "Unreleased", nil},
		{"longer version", "## 0.1.01\nOther\n## Unreleased\nLater", "Later", "Unreleased", nil},
		{"trial heading", "## 0.1.0-rc.1\nTrial\n## Unreleased\nLater", "Later", "Unreleased", nil},
		{"empty version", "## 0.1.0\n \n## Unreleased\nLater", "", "", []string{"0.1.0", "empty"}},
		{"empty fallback", "## Unreleased\n\n", "", "", []string{"Unreleased", "empty"}},
		{"missing both", "# Changelog\n## Other\nText", "", "", []string{"0.1.0", "Unreleased"}},
	}

	for _, tc := range cases {
		notes, section, err := release.Notes(tc.changelog, "0.1.0")

		if tc.errorParts != nil {
			if err == nil {
				t.Errorf("%s: want an error containing %q", tc.name, tc.errorParts)
				continue
			}

			for _, part := range tc.errorParts {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("%s: error %q must contain %q", tc.name, err, part)
				}
			}

			continue
		}

		if err != nil || notes != tc.notes || section != tc.section {
			t.Errorf("%s: Notes = %q, %q, %v, want %q, %q, nil", tc.name, notes, section, err, tc.notes, tc.section)
		}
	}
}

// TestReleaseNotesOfATrial: 0.1.0-rc.1 uses its own section, then that of 0.1.0, then Unreleased. An empty one stops it.
func TestReleaseNotesOfATrial(t *testing.T) {
	for _, tc := range []struct{ changelog, notes, section string }{
		{"## Unreleased\nLater\n## 0.1.0 - 2027-01-31\nFull\n## 0.1.0-rc.1\nTrial", "Trial", "0.1.0-rc.1"},
		{"## Unreleased\nLater\n## 0.1.0 - 2027-01-31\nFull\n## 0.1.0-rc.2\nTrial", "Full", "0.1.0"},
		{"## Unreleased\nLater\n## 0.1.1\nOther", "Later", "Unreleased"},
		{"## Unreleased\nLater\n## 0.1.0\n\n## 0.0.9\nOld", "", ""},
	} {
		notes, section, err := release.Notes(tc.changelog, "0.1.0-rc.1")

		if (err != nil) != (tc.notes == "") || notes != tc.notes || tc.notes != "" && section != tc.section {
			t.Errorf("Notes(%q) = %q, %q, %v, want %q from %q", tc.changelog, notes, section, err, tc.notes, tc.section)
		}
	}
}

// TestReleaseIsNewer: "latest" must never go back to an older version, so only the newest one is ever repaired.
func TestReleaseIsNewer(t *testing.T) {
	const big = "99999999999999999999999"

	for _, tc := range []struct {
		version string
		tags    []string
		newest  string // "" when the release is allowed
	}{
		{"0.1.0", nil, ""},
		{"0.1.0", []string{"v0.1.0"}, ""},
		{"0.1.0-rc.1", []string{"v0.1.0-rc.1"}, ""},
		{"0.1.0", []string{"v0.1.0-rc.1", "v0.1.0-rc.2", "v0.1.0"}, ""},
		{"0.1.0-rc.2", []string{"v0.1.0-rc.2", "v0.1.0"}, "0.1.0"},
		{"0.1.1", []string{"v0.1.0", "v0.2.0", "v0.1.9"}, "0.2.0"},
		{"0.1.1", []string{"v0.1.0", "v0.2.0-rc.1"}, ""},
		{"0.10.0", []string{"v0.9.0"}, ""},
		{"0.9.0", []string{"v0.10.0"}, "0.10.0"},
		{"1.0.0", []string{"v0.99.99"}, ""},
		{"0.99.99", []string{"v1.0.0"}, "1.0.0"},
		{"0.1.10", []string{"v0.1.9"}, ""},
		{"0.1.0", []string{"v" + big + ".0.0"}, big + ".0.0"},
		{big + ".0.1", []string{"v" + big + ".0.0"}, ""},
		{"0.1.0", []string{"0.2.0", "v0.2", "vv0.2.0", "v0.2.0+x", "version", "", " v0.3.0"}, ""},
	} {
		err := release.Newer(tc.version, tc.tags)

		if (err != nil) != (tc.newest != "") || err != nil && !strings.Contains(err.Error(), tc.newest) {
			t.Errorf("Newer(%q, %q) = %v, want %q in the error", tc.version, tc.tags, err, tc.newest)
		}
	}

	if err := release.Newer("0.1", nil); err == nil {
		t.Error("an incomplete version was accepted")
	}
}

// TestReleaseCommand checks that "0.1.0" writes notes and tags, and "1.2" exits 1 without either.
func TestReleaseCommand(t *testing.T) {
	dir := testDir(t)
	exe := filepath.Join(dir, "release")

	if runtime.GOOS == "windows" {
		exe += ".exe"
	}

	buildCtx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	build := exec.CommandContext(buildCtx, "go", "build", "-o", exe, "./cmd/release")
	build.Dir = ".."

	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	changelog := filepath.Join(dir, "CHANGELOG.md")

	if err := os.WriteFile(changelog, []byte("## Unreleased\n\nFix the parser\n\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, version := range []string{"0.1.0", "1.2"} {
		ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
		notesPath := filepath.Join(dir, version+".md")
		cmd := exec.CommandContext(ctx, exe, "-version", version, "-changelog", changelog, "-notes", notesPath)
		cmd.Dir = dir
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		stdout, err := cmd.Output()
		stop()

		if version == "1.2" {
			var exit *exec.ExitError

			if !errors.As(err, &exit) || exit.ExitCode() != 1 || len(stdout) != 0 {
				t.Fatalf("invalid version: exit %v, stdout %q, stderr %q", err, stdout, stderr.String())
			}

			if !strings.HasPrefix(stderr.String(), `release: version "1.2"`) {
				t.Fatalf("invalid version: stderr = %q, want version error", stderr.String())
			}

			if _, err := os.Stat(notesPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("invalid version: stat notes returned %v, want file not found", err)
			}

			continue
		}

		if err != nil || string(stdout) != "0.1.0\n0.1\nlatest\n" {
			t.Fatalf("valid version: exit %v, stdout %q, stderr %q", err, stdout, stderr.String())
		}

		if stderr.String() != "release: used changelog section \"Unreleased\"\n" {
			t.Fatalf("valid version: stderr = %q, want one Unreleased section line", stderr.String())
		}

		notes, err := os.ReadFile(notesPath)

		if err != nil || string(notes) != "Fix the parser\n" {
			t.Fatalf("notes file = %q, %v, want %q", notes, err, "Fix the parser\n")
		}
	}

	// run uses the flags of a real release. It gives the tags, the error text, and whether notes were written.
	run := func(changelogText, tags, version string, flags ...string) (string, string, bool) {
		storeOK(t, os.WriteFile(changelog, []byte(changelogText), 0o644))
		tagsPath, notesPath := filepath.Join(dir, "tags.txt"), filepath.Join(dir, "real.md")
		storeOK(t, os.WriteFile(tagsPath, []byte(tags), 0o644))
		os.Remove(notesPath)
		args := append([]string{"-version", version, "-changelog", changelog, "-notes", notesPath, "-tags", tagsPath}, flags...)
		cmd := exec.CommandContext(t.Context(), exe, args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		stdout, err := cmd.Output()
		_, statErr := os.Stat(notesPath)

		if (err == nil) != (len(stdout) != 0) || (err == nil) != (statErr == nil) {
			t.Errorf("%q: error %v, tags %q, notes %v, want all or nothing", args, err, stdout, statErr)
		}

		return string(stdout), stderr.String(), err == nil
	}
	const own, unreleased = "## Unreleased\n\n## 0.1.0 - 2027-01-31\nFirst", "## Unreleased\nLater"

	for _, tc := range []struct {
		changelog, tags, version string
		flags                    []string
		want, problem            string
	}{
		{own, "v0.1.0-rc.1\nv0.1.0\n", "0.1.0", []string{"-publish"}, "0.1.0\n0.1\nlatest\n", ""},
		{own, "v0.1.0\r\nv0.2.0\r\n", "0.1.0", []string{"-publish"}, "", "0.2.0"},
		{own, "v0.2.0", "0.1.0", nil, "", "0.2.0"},
		{unreleased, "", "0.1.0", []string{"-publish"}, "", `changelog has no section for "0.1.0"`},
		{unreleased, "", "0.1.0", nil, "0.1.0\n0.1\nlatest\n", ""},
		{unreleased, "v0.1.0-rc.1\n", "0.1.0-rc.1", []string{"-publish"}, "0.1.0-rc.1\n", ""},
	} {
		got, problem, ok := run(tc.changelog, tc.tags, tc.version, tc.flags...)

		if got != tc.want || ok != (tc.problem == "") || !strings.Contains(problem, tc.problem) {
			t.Errorf("%s with tags %q and %q = %q, %q, want %q, %q", tc.version, tc.tags, tc.flags, got, problem, tc.want, tc.problem)
		}
	}
}
