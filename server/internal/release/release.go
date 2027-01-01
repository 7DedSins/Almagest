// Package release works out what a new version needs: its image tags and its release notes.
package release

import (
	"fmt"
	"regexp"
	"strings"
)

// "1.2.3" gives three numbers. "1.2.3-rc.1" also gives the trial suffix.
var versionPattern = regexp.MustCompile(
	`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[A-Za-z0-9]+(\.[A-Za-z0-9]+)*)?$`,
)

// "2027-01-31" can follow a version heading. The date uses year, month and day digits.
var datePattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

// Tags returns "1.2.3", "1.2", "1" and "latest" for a stable 1.2.3 release.
func Tags(version string) ([]string, error) {
	// For "1.2.3" parts is ["1.2.3" "1" "2" "3" "" ""]: the whole text, then what each ( ) matched.
	// It is nil when the text does not fit the pattern.
	parts := versionPattern.FindStringSubmatch(version)

	if parts == nil {
		return nil, fmt.Errorf("version %q must look like 0.1.0 or 0.1.0-rc.1, without a %q", version, "v")
	}

	// "0.1.0-rc.1" gets only its own tag so users must ask for it by name.
	if parts[4] != "" {
		return []string{version}, nil
	}

	tags := []string{version, parts[1] + "." + parts[2]}

	// "0.1.0" gets no "0" tag because each 0.x release may break things.
	if parts[1] != "0" {
		tags = append(tags, parts[1])
	}

	return append(tags, "latest"), nil
}

// Newer refuses 0.1.0-rc.2 after v0.1.0 and 0.1.1 after v0.2.0.
func Newer(version string, tags []string) error {
	parts := versionPattern.FindStringSubmatch(version)

	if parts == nil {
		return fmt.Errorf("version %q must look like 0.1.0 or 0.1.0-rc.1, without a %q", version, "v")
	}

	newest := parts

	for _, tag := range tags {
		name, ok := strings.CutPrefix(tag, "v")

		if !ok || name == version {
			continue
		}

		full := versionPattern.FindStringSubmatch(name)

		if full != nil && full[4] == "" && compareNumbers(full[1:4], newest[1:4]) >= 0 {
			newest = full
		}
	}

	if newest[0] != version {
		return fmt.Errorf("version %q must be newer than %q", version, newest[0])
	}

	return nil
}

// compareNumbers compares the three numbers in order. "10" is higher than "9" because it is longer.
func compareNumbers(a, b []string) int {
	for i, number := range a {
		if len(number) != len(b[i]) {
			return len(number) - len(b[i])
		}

		if order := strings.Compare(number, b[i]); order != 0 {
			return order
		}
	}

	return 0
}

// Notes returns the body under "## 0.1.0" for version 0.1.0, or else that of "Unreleased".
// A trial such as 0.1.0-rc.1 first looks for its own heading and then for the one of 0.1.0.
func Notes(changelog, version string) (notes, section string, err error) {
	// "Text\r\nMore" becomes "Text\nMore" so both kinds of line endings work alike.
	lines := strings.Split(strings.ReplaceAll(changelog, "\r\n", "\n"), "\n")
	// "0.1.0-rc.1" gives full = "0.1.0". For "0.1.0" both are the same.
	full, _, _ := strings.Cut(version, "-")
	found := false

	// An empty "## 0.1.0" still counts as found. Only a missing heading leads to the next one.
	for _, section = range []string{version, full, "Unreleased"} {
		if notes, found = sectionBody(lines, section, section != "Unreleased"); found {
			break
		}
	}

	if !found {
		return "", "", fmt.Errorf("changelog has no section for %q or %q", version, section)
	}

	if notes == "" {
		return "", "", fmt.Errorf("changelog section %q is empty", section)
	}

	return notes, section, nil
}

// sectionBody keeps "### Fixes" in the body and stops at the next "## " heading.
func sectionBody(lines []string, section string, allowDate bool) (string, bool) {
	// start is -1 until the heading is found. end is the last line unless another "## " comes first.
	start, end := -1, len(lines)

	for index, line := range lines {
		heading, ok := strings.CutPrefix(line, "## ")

		if !ok {
			continue
		}

		if start >= 0 {
			end = index
			break
		}

		// "0.1.0 - 2027-01-31" can match "0.1.0". Other suffixes are part of the name.
		name, date, dated := strings.Cut(heading, " - ")

		if heading == section || (allowDate && dated && name == section && datePattern.MatchString(date)) {
			start = index + 1
		}
	}

	if start < 0 {
		return "", false
	}

	return strings.TrimSpace(strings.Join(lines[start:end], "\n")), true
}
