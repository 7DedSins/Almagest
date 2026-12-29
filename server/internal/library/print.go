package library

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// WriteResult writes a result for people. header is for the first folder of a library and adds the line with its name.
func WriteResult(w io.Writer, r Result, header bool) {
	if header {
		fmt.Fprintln(w, TerminalText(r.Library.Name))
	}

	fmt.Fprintf(w, "  folder %s\n", TerminalText(r.Folder.Path))

	if r.Err != nil {
		writeFailure(w, r.Err)

		return
	}

	report := r.Report
	fmt.Fprintf(w, "  %d files: %d new, %d changed, %d the same\n",
		report.New+report.Changed+report.Same, report.New, report.Changed, report.Same)

	skipped := []fileCount{
		{report.TextSkipped, "text files"}, {report.KindSkipped, "files of the other kind"}, {report.OtherSkipped, "other files"},
	}

	if report.TextSkipped != 0 || report.KindSkipped != 0 || report.OtherSkipped != 0 {
		writeCounts(w, "  left out:", skipped)
	}

	if report.Absent != 0 {
		fmt.Fprintf(w, "  %d files were not found. If the next scan does not find them either, they are missing\n", report.Absent)
	}

	if report.Missing != 0 {
		fmt.Fprintf(w, "  %d files are missing now. Their books and reading places stay\n", report.Missing)
	}

	if report.TooSoon != 0 {
		fmt.Fprintf(w, "  %d files were not found again. The last scan was less than 10 minutes ago, so this does not count yet\n", report.TooSoon)
	}

	if report.Suspect {
		fmt.Fprintf(w, "  SUSPECT: %d known files were not found. Nothing was marked. Check the folder first\n", report.Lost)
		fmt.Fprintf(w, "  If they are really gone: almagest scan %s --accept %d\n", TerminalText(r.Folder.ID), report.Lost)
	}

	writeProblems(w, report.Problems)
}

type fileCount struct {
	number int
	label  string
}

func writeCounts(w io.Writer, prefix string, counts []fileCount) {
	var parts []string

	for _, count := range counts {
		if count.number != 0 {
			parts = append(parts, fmt.Sprintf("%d %s", count.number, count.label))
		}
	}

	fmt.Fprintf(w, "%s %s\n", prefix, strings.Join(parts, ", "))
}

// writeFailure says why a folder could not be scanned. The first words tell a disk that is off from a mistake.
func writeFailure(w io.Writer, err error) {
	label := "FAILED"

	switch {
	case errors.Is(err, source.ErrNotMounted):
		label = "NOT CONNECTED"
	case errors.Is(err, mountio.ErrUnreachable), errors.Is(err, mountio.ErrStalled), errors.Is(err, scan.ErrNoFolder):
		label = "NOT REACHABLE"
	}

	fmt.Fprintf(w, "  %s: %s. Nothing was marked\n", label, TerminalText(err.Error()))
}

func writeProblems(w io.Writer, problems []scan.Problem) {
	if len(problems) == 0 {
		return
	}

	fmt.Fprintf(w, "  places that could not be seen: %d\n", len(problems))

	// With 12 problems, show the first 10 and count the other 2 below.
	for _, problem := range problems[:min(len(problems), 10)] {
		fmt.Fprintf(w, "    %s: %s\n", TerminalText(problem.Path), TerminalText(fmt.Sprint(problem.Err)))
	}

	if len(problems) > 10 {
		fmt.Fprintf(w, "    and %d more\n", len(problems)-10)
	}
}

// WriteFiles writes the path of each file that is there.
func WriteFiles(w io.Writer, files []store.File) {
	for _, file := range files {
		if file.Presence == "PRESENT" {
			fmt.Fprintf(w, "    %s\n", TerminalText(file.Path))
		}
	}
}

// TerminalText makes a text safe for a terminal. The names of files come from outside, and one with the control code "\x1b[2J" would clear the
// screen. Such a text is written in quotes, with "\x1b" as four ordinary characters.
func TerminalText(text string) string {
	// A bad byte such as 0xff must be escaped even though the replacement rune is printable.
	if !utf8.ValidString(text) {
		return strconv.Quote(text)
	}

	for _, char := range text {
		// A carriage return in "a\rb.epub" is shown as an escape, so it cannot move the cursor.
		if !strconv.IsPrint(char) {
			return strconv.Quote(text)
		}
	}

	return text
}
