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

// TestReleaseCommand checks that "0.1.0" writes notes and tags, and "1.2" exits 1 without either.
func TestReleaseCommand(t *testing.T) {
	dir := t.TempDir()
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
}
