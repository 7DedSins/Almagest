// Package scan walks through the folders of a source and saves which book files are there. It looks only at names, sizes and
// dates and opens no file, so a cloud folder has little work.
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
	Kind       format.Kind // The kind of the library, format.Ebook or format.Audiobook. Files of the other kind are left out.
	TextFiles  bool        // Also list .txt, .md and .html. Many of them are a readme or a licence and not a book.
	MaxDepth   int         // 0 means 32 folders inside each other.
	MaxFolders int         // 0 means 100,000 folders in one scan.
}

// Problem is a place that the scan could not see. Everything at Path and below it is unknown, not gone.
type Problem struct {
	Path string // "shelf/a.epub", or "." for the library folder itself.
	Err  error
}

// Report says what a scan found. After an error it holds what was done until then.
type Report struct {
	StartedAt          time.Time // UTC. Every file that this scan saw has a later LastSeenAt or the same.
	Folders            int       // Folders that were listed completely and saved.
	New, Changed, Same int       // Files.
	TextSkipped        int       // Text files left out because Options.TextFiles is false.
	KindSkipped        int       // Files for the other kind of library, such as an MP3 between ebooks.
	OtherSkipped       int       // Files that are no book, such as cover.jpg.
	Problems           []Problem
	Complete           bool // True when the scan saw every place. Only then can a file that was not found be gone.
}

// Run scans one source. Its id must already be in the catalog. Run only adds and updates files. It never marks one as missing.
func Run(ctx context.Context, catalog *store.Catalog, src source.Source, options Options) (Report, error) {
	// The database keeps milliseconds. Without Truncate, a file saved in the same millisecond would seem older than the scan.
	report := Report{StartedAt: time.Now().UTC().Truncate(time.Millisecond)}

	if options.Kind != format.Ebook && options.Kind != format.Audiobook {
		return report, fmt.Errorf("a scan needs the kind EBOOK or AUDIOBOOK, not %q", options.Kind)
	}

	if options.MaxDepth == 0 {
		options.MaxDepth = 32
	}

	if options.MaxFolders == 0 {
		options.MaxFolders = 100_000
	}

	probe, err := src.Probe(ctx)

	if err != nil {
		return report, fmt.Errorf("look at the library folder: %w", err)
	}

	if !probe.Reachable {
		return report, ErrNoFolder
	}

	err = walk(ctx, catalog, src, options, &report)
	report.Complete = err == nil && len(report.Problems) == 0

	return report, err
}

// folder is a folder that the walk still has to visit. "Herbert/Dune" has depth 2, and the library folder "." has depth 0.
type folder struct {
	path  string
	depth int
}

// walk visits one folder after the other. A listing that breaks off gives an error and no entries, so half a folder is never saved.
func walk(ctx context.Context, catalog *store.Catalog, src source.Source, options Options, report *Report) error {
	// waiting is a pile: the next folder is taken from its end, and the subfolders found there are put on top.
	// So "a", "a/x" and "a/y" come before "b", and the pile stays small.
	waiting := []folder{{path: "."}}

	// visited also counts folders that could not be listed.
	for visited := 0; len(waiting) > 0; visited++ {
		if visited == options.MaxFolders {
			return fmt.Errorf("%w: stopped after %d", ErrTooManyFolders, visited)
		}

		top := len(waiting) - 1
		current := waiting[top]
		waiting = waiting[:top]
		entries, err := source.ListAll(ctx, src, current.path)

		if err != nil {
			if stops(ctx, current, err) {
				return fmt.Errorf("list folder %q: %w", current.path, err)
			}

			report.Problems = append(report.Problems, Problem{Path: current.path, Err: err})
			continue
		}

		files, folders := report.sortOut(current, entries, options)

		if len(files) > 0 {
			result, err := catalog.SaveFiles(ctx, src.ID(), files)

			if err != nil {
				return fmt.Errorf("save the files of folder %q: %w", current.path, err)
			}

			report.New += result.New
			report.Changed += result.Changed
			report.Same += result.Same
		}

		report.Folders++

		// folders is a, b, c. Turned around, a lies on top of the pile and is visited first.
		slices.Reverse(folders)
		waiting = append(waiting, folders...)
	}

	return nil
}

// stops tells whether the scan must end, because all other folders would fail too. One bad folder alone does not end it.
func stops(ctx context.Context, current folder, err error) bool {
	return current.path == "." || ctx.Err() != nil || errors.Is(err, mountio.ErrUnreachable) || errors.Is(err, source.ErrNotMounted)
}
