// Package scan finds the books of a source, in two halves. Run walks through the folders and saves which book files are there. It looks only at
// names, sizes and dates, so a cloud folder has little work. It opens a file only when that file may be a lost one with a new name. Read then opens the
// new and changed files, one by one.
package scan

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

var (
	// ErrNoFolder says that the library folder does not exist. Its disk may be switched off. The books are not gone.
	ErrNoFolder = errors.New("the library folder is not there")

	// ErrTooDeep and ErrTooManyFolders stop a tree without an end. Links between folders can build one.
	ErrTooDeep        = errors.New("too many folders inside each other")
	ErrTooManyFolders = errors.New("too many folders")
)

// Options are the wishes for one scan.
type Options struct {
	Kind       format.Kind           // The kind of the library, format.Ebook or format.Audiobook. Files of the other kind are left out.
	TextFiles  bool                  // Also list .txt, .md and .html. Many of them are a readme or a licence and not a book.
	MaxDepth   int                   // 0 means 32 folders inside each other.
	MaxFolders int                   // 0 means 100,000 folders in one scan.
	Accept     int                   // The owner says: up to this many lost files are really gone. 0 accepts nothing.
	Listing    func(done int)        // How many book files were seen so far. It may be nil.
	Comparing  func(done, total int) // How many files were compared with lost ones. It may be nil.
}

// Problem is a place that the scan could not see, or a folder that is suddenly empty. Everything at Path and below it is unknown, not gone.
// In a ReadReport it is a book that could not be read.
type Problem struct {
	Path string // "shelf/a.epub", or "." for the library folder itself.
	Err  error
}

// Report says what a scan found. After an error it holds what was done until then.
type Report struct {
	StartedAt          time.Time // UTC.
	Folders            int       // Folders that were listed completely and saved.
	New, Changed, Same int       // Files.
	Renamed            int       // Files that are at another path of this source now. Their books went with them. They are not in New or Same.
	Moved              int       // Files that are in another folder of the library now, with their books.
	TextSkipped        int       // Text files left out because Options.TextFiles is false.
	KindSkipped        int       // Files for the other kind of library, such as an MP3 between ebooks.
	OtherSkipped       int       // Files that are no book, such as cover.jpg.
	Problems           []Problem
	Complete           bool // True when the scan saw every place.
	Lost               int  // Known files that were not found. Files at places that could not be seen are not in this number.
	Absent             int  // Lost for the first time. Nobody is told yet.
	TooSoon            int  // Lost again, but within RestTime. They are not missing yet.
	Missing            int  // Lost again, or accepted by the owner. The book stays, with every reading place.
	Suspect            bool // Too much is lost at once. Nothing was marked, and the owner has to look.
}

// Run scans one source and saves the result. Its id must already be in the catalog. Run never deletes a book that somebody uses.
func Run(ctx context.Context, catalog *store.Catalog, src source.Source, options Options) (Report, error) {
	// The database keeps milliseconds. With Truncate, this time equals the saved one.
	report := Report{StartedAt: time.Now().UTC().Truncate(time.Millisecond)}

	if options.Kind != format.Ebook && options.Kind != format.Audiobook {
		return report, fmt.Errorf("a scan needs the kind EBOOK or AUDIOBOOK, not %q", options.Kind)
	}

	if options.Accept < 0 {
		return report, errors.New("a scan cannot accept a negative number of lost files")
	}

	if options.MaxDepth == 0 {
		options.MaxDepth = 32
	}

	if options.MaxFolders == 0 {
		options.MaxFolders = 100_000
	}

	sourceID := src.ID()
	files, err := catalog.Files(ctx, sourceID)

	if err != nil {
		return report, err
	}

	// Read before this scan changes it: LastGoodScanAt is the time of the scan before.
	savedSource, err := catalog.Source(ctx, sourceID)

	if err != nil {
		return report, err
	}

	runID, err := catalog.StartRun(ctx, sourceID, report.StartedAt)

	if err != nil {
		return report, err
	}

	end, err := scanSource(ctx, catalog, src, options, files, savedSource.LastGoodScanAt, &report)
	end.RunID = runID
	err = finishScan(ctx, catalog, sourceID, &report, end, err)
	report.Complete = err == nil && len(report.Problems) == 0

	return report, err
}

// folder is a folder that the walk still has to visit. "Herbert/Dune" has depth 2, and the library folder "." has depth 0.
type folder struct {
	path  string
	depth int
}

// walk visits one folder after the other. A listing that breaks off gives an error and no entries, so half a folder is never saved.
// With an error, state says what the source must show. It is "" when the catalog failed and not the source.
func walk(ctx context.Context, catalog *store.Catalog, src source.Source, options Options, report *Report, known knownFiles) (state string, err error) {
	// waiting is a pile: the next folder is taken from its end, and the subfolders found there are put on top.
	// So "a", "a/x" and "a/y" come before "b", and the pile stays small.
	waiting := []folder{{path: "."}}
	var listed []string
	var covers []store.FolderCover
	seen := 0

	// visited also counts folders that could not be listed.
	for visited := 0; len(waiting) > 0; visited++ {
		if visited == options.MaxFolders {
			return "DEGRADED", fmt.Errorf("%w: stopped after %d", ErrTooManyFolders, visited)
		}

		top := len(waiting) - 1
		current := waiting[top]
		waiting = waiting[:top]
		entries, err := source.ListAll(ctx, src, current.path)

		if err != nil {
			if stops(ctx, current, err) {
				return "UNREACHABLE", fmt.Errorf("list folder %q: %w", current.path, err)
			}

			report.Problems = append(report.Problems, Problem{Path: current.path, Err: err})
			continue
		}

		files, folders, hasEntries := report.sortOut(current, entries, options, known.unseen)
		seen += len(files)

		if options.Listing != nil {
			options.Listing(seen)
		}

		// "shelf" with nothing but ".DS_Store" in it counts as empty. That is not believed when "shelf/Dune.epub" is known.
		if !hasEntries && known.folders[current.path] {
			report.Problems = append(report.Problems, Problem{Path: current.path, Err: ErrEmptied})
			continue
		}

		if len(files) > 0 {
			result, err := catalog.SaveFiles(ctx, src.ID(), files)

			if err != nil {
				return "", fmt.Errorf("save the files of folder %q: %w", current.path, err)
			}

			report.New += result.New
			report.Changed += result.Changed
			report.Same += result.Same
		}

		report.Folders++
		listed = append(listed, current.path)

		if found := pickFolderCover(current.path, entries); found.Name != "" {
			covers = append(covers, found)
		}

		// folders is a, b, c. Turned around, a lies on top of the pile and is visited first.
		slices.Reverse(folders)
		waiting = append(waiting, folders...)
	}

	if err := catalog.SaveFolderCovers(ctx, src.ID(), listed, covers); err != nil {
		return "", fmt.Errorf("save the folder covers: %w", err)
	}

	return "", nil
}

// stops tells whether the scan must end, because all other folders would fail too. One bad folder alone does not end it.
func stops(ctx context.Context, current folder, err error) bool {
	return current.path == "." || ctx.Err() != nil || errors.Is(err, mountio.ErrUnreachable) || errors.Is(err, source.ErrNotMounted)
}
