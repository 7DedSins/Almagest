package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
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
	var renamed string

	if report.Renamed != 0 {
		renamed = fmt.Sprintf(", %d renamed", report.Renamed)
	}

	fmt.Fprintf(w, "  %d files: %d new, %d changed, %d the same%s\n",
		report.New+report.Changed+report.Same+report.Renamed, report.New, report.Changed, report.Same, renamed)

	skipped := []fileCount{
		{report.TextSkipped, "text files"}, {report.KindSkipped, "files of the other kind"}, {report.OtherSkipped, "other files"},
	}

	if report.TextSkipped != 0 || report.KindSkipped != 0 || report.OtherSkipped != 0 {
		writeCounts(w, "  left out:", skipped)
	}

	if report.Moved != 0 {
		fmt.Fprintf(w, "  %d files are in another folder of the library now. Their books went with them\n", report.Moved)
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

// fileCount is a number paired with the words to print after it, such as 3 and "text files".
type fileCount struct {
	number int
	label  string
}

// writeCounts writes counts such as "3 text files, 2 other files". A count of zero is left out.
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

// writeProblems writes the number of places that could not be seen, followed by their problems.
func writeProblems(w io.Writer, problems []scan.Problem) {
	if len(problems) == 0 {
		return
	}

	fmt.Fprintf(w, "  places that could not be seen: %d\n", len(problems))
	writeProblemList(w, problems)
}

// writeProblemList writes the path and reason for each problem it shows.
func writeProblemList(w io.Writer, problems []scan.Problem) {
	// With 12 problems, show the first 10 and count the other 2 below.
	for _, problem := range problems[:min(len(problems), 10)] {
		fmt.Fprintf(w, "    %s: %s\n", TerminalText(problem.Path), TerminalText(fmt.Sprint(problem.Err)))
	}

	if len(problems) > 10 {
		fmt.Fprintf(w, "    and %d more\n", len(problems)-10)
	}
}

// ProgressWriter gives a function for Watch.Opening. It writes a line at the start of a folder, and then "120 of 512" at most every 10 seconds.
func ProgressWriter(w io.Writer) func(OpenProgress) {
	return timedProgress(func(p OpenProgress) {
		fmt.Fprintf(w, "  opening %d new or changed books in %s\n", p.Total, TerminalText(p.Folder.Path))
	}, func(p OpenProgress) {
		fmt.Fprintf(w, "  %d of %d\n", p.Done, p.Total)
	})
}

// CompareWriter gives a function for Watch.Comparing. It writes nothing when the comparing takes less than 10 seconds. The name of the folder is in the
// line, because the result of the folder is printed only later.
func CompareWriter(w io.Writer) func(OpenProgress) {
	return timedProgress(nil, func(p OpenProgress) {
		fmt.Fprintf(w, "Looking for renamed files in %s: %d of %d\n", TerminalText(p.Folder.Path), p.Done, p.Total)
	})
}

// timedProgress calls start before the first file and then update at most every 10 seconds, but not for the last file. start may be nil.
func timedProgress(start, update func(OpenProgress)) func(OpenProgress) {
	// The function below keeps using this variable, so it remembers from call to call when it wrote the last line.
	var last time.Time

	return func(p OpenProgress) {
		now := time.Now()

		switch {
		case p.Done == 0:
			if start != nil {
				start(p)
			}
		case p.Done == p.Total || now.Sub(last) < 10*time.Second:
			return
		default:
			update(p)
		}

		last = now
	}
}

// WriteOpened writes for people how the opening of the books and cover images of one folder ended. When there was nothing to open, it writes nothing.
func WriteOpened(w io.Writer, r OpenResult) {
	report := r.Report

	if report.Total != 0 {
		fmt.Fprintf(w, "  %d", report.Opened)

		// 120 opened and 3 for later are fewer than 512, so the others were not even tried.
		if report.Opened+len(report.Later) < report.Total {
			fmt.Fprintf(w, " of %d", report.Total)
		}

		fmt.Fprint(w, " books opened")

		if report.Covers != 0 {
			fmt.Fprintf(w, ", %d with a cover", report.Covers)
		}

		if len(report.Bad) != 0 {
			fmt.Fprintf(w, ", %d with a problem", len(report.Bad))
		}

		fmt.Fprintln(w)
		writeProblemList(w, report.Bad)

		if len(report.Later) != 0 {
			fmt.Fprintf(w, "  %d books could not be opened now. The next scan tries again\n", len(report.Later))
			writeProblemList(w, report.Later)
		}
	}

	switch {
	case report.FolderCovers == 1:
		fmt.Fprintln(w, "  1 cover image from a folder")
	case report.FolderCovers > 1:
		fmt.Fprintf(w, "  %d cover images from folders\n", report.FolderCovers)
	}

	if len(report.FolderLater) != 0 {
		fmt.Fprintf(w, "  %d cover images could not be opened now. The next scan tries again\n", len(report.FolderLater))
		writeProblemList(w, report.FolderLater)
	}

	switch {
	case errors.Is(r.Err, context.Canceled):
		// Somebody pressed Ctrl+C and knows the reason.
		fmt.Fprintln(w, "  STOPPED. The next scan goes on from here")
	case r.Err != nil:
		fmt.Fprintf(w, "  STOPPED: %s. The next scan goes on from here\n", TerminalText(r.Err.Error()))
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

// WriteTitles writes each title, its authors and first series, and the path of its file in parentheses.
func WriteTitles(w io.Writer, files []store.TitledFile) {
	for _, file := range files {
		parts := []string{TerminalText(file.Title)}

		if len(file.Authors) != 0 {
			parts = append(parts, titleAuthors(file.Authors))
		}

		if file.Series.Name != "" {
			series := TerminalText(file.Series.Name)

			if file.Series.Number != "" {
				series += " " + file.Series.Number
			}

			parts = append(parts, series)
		}

		switch {
		case file.Pages == 1:
			parts = append(parts, "1 page")
		case file.Pages > 1:
			parts = append(parts, fmt.Sprintf("%d pages", file.Pages))
		}

		fmt.Fprintf(w, "    %s (%s)\n", strings.Join(parts, ", "), TerminalText(file.Path))
	}
}

// titleAuthors gives "A and B" or "A, B and C". When there are more than three names, it counts the rest.
func titleAuthors(authors []string) string {
	names := make([]string, min(len(authors), 3))

	for i := range names {
		names[i] = TerminalText(authors[i])
	}

	switch len(authors) {
	case 1:
		return names[0]
	case 2, 3:
		last := len(names) - 1
		return strings.Join(names[:last], ", ") + " and " + names[last]
	default:
		return fmt.Sprintf("%s and %d more", strings.Join(names, ", "), len(authors)-3)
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
