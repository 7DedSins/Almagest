// The release command writes notes and prints image tags when making a release.
// It is a release tool kept outside the image.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/release"
)

// run writes the notes file before printing tags such as "0.1.0", "0.1" and "latest".
func run(args []string) error {
	flags := flag.NewFlagSet("release", flag.ContinueOnError)
	// Standard output holds only the tags, so a script can read it.
	// "release: ..." comes from main. Discard the flag parser's extra error and usage lines.
	flags.SetOutput(io.Discard)
	version := flags.String("version", "", "release version")
	changelog := flags.String("changelog", "", "path to the changelog")
	notesPath := flags.String("notes", "", "path to write the release notes")
	tagsPath := flags.String("tags", "", "path to existing git tags, one per line")
	publish := flags.Bool("publish", false, "require a changelog heading for a full release")

	if err := flags.Parse(args); err != nil {
		return err
	}

	if *version == "" || *changelog == "" || *notesPath == "" {
		return errors.New("-version, -changelog and -notes are required")
	}

	tags, err := release.Tags(*version)

	if err != nil {
		return err
	}

	if *tagsPath != "" {
		if err := checkTags(*version, *tagsPath); err != nil {
			return err
		}
	}

	data, err := os.ReadFile(*changelog)

	if err != nil {
		return err
	}

	notes, section, err := release.Notes(string(data), *version)

	if err != nil {
		return err
	}

	// A published 0.1.0 needs its own heading with a date. A trial such as 0.1.0-rc.1 has a "-" and may use "Unreleased".
	if *publish && section == "Unreleased" && !strings.Contains(*version, "-") {
		return fmt.Errorf("changelog has no section for %q", *version)
	}

	// "Fix the parser" becomes "Fix the parser\n". Notes has already trimmed the body.
	if err := os.WriteFile(*notesPath, []byte(notes+"\n"), 0o644); err != nil {
		return err
	}

	if _, err := fmt.Fprintln(os.Stdout, strings.Join(tags, "\n")); err != nil {
		return err
	}

	fmt.Fprintf(os.Stderr, "release: used changelog section %q\n", section)
	return nil
}

// checkTags reads tags such as "v0.1.0" and checks them against the requested version.
func checkTags(version, path string) error {
	data, err := os.ReadFile(path)

	if err != nil {
		return err
	}

	lines := strings.ReplaceAll(string(data), "\r\n", "\n")
	return release.Newer(version, strings.Split(lines, "\n"))
}

// main prints "release: ..." and exits 1 when run returns an error.
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "release: %v\n", err)
		os.Exit(1)
	}
}
