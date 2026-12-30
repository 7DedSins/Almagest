package scan

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// This file finds files that people renamed or moved, before the scan decides what is lost. The storage does not say "renamed": there is one file less and
// one file more. When both have the same size, format and fingerprint, it is the same file, and its book goes with it.

// renameSize is what two files must have in common before it is worth opening one of them. Two books rarely have the same size by chance.
type renameSize struct {
	size   int64
	format string
}

// followRenames looks for the lost files at other places. It deletes each one that it finds from unseen, so nobody calls it lost any more.
// files is the list from the start of the scan. With an error, state says what the source must show, as in walk.
func (r *Report) followRenames(ctx context.Context, catalog *store.Catalog, src source.Source, options Options, files []store.File, unseen map[string]store.File) (state string, err error) {
	unreadable, emptied := problemPaths(r.Problems)

	// The whole library folder is suddenly empty. A drive that is off looks the same, and only the owner can say what is true.
	if emptied["."] {
		return "", nil
	}

	var lost []store.File
	unseenIDs := make(map[string]bool)
	sizes := make(map[renameSize]bool)
	// excluded has the ids of all lost files with one fingerprint. The catalog still calls them present, but none of them is a place to move to.
	excluded := make(map[string][]string)

	for _, file := range unseen {
		unseenIDs[file.ID] = true

		if file.QuickHash == "" || atOrBelow(file.Path, unreadable) {
			continue
		}

		lost = append(lost, file)
		sizes[renameSize{file.Size, file.Format}] = true
		// An id stays on this list after its file was found, because the place where it is now is taken.
		excluded[file.QuickHash] = append(excluded[file.QuickHash], file.ID)
	}

	if len(lost) == 0 {
		return "", nil
	}

	current, err := catalog.Files(ctx, src.ID())

	if ctx.Err() != nil {
		return "UNREACHABLE", ctx.Err()
	}

	if err != nil {
		return "", err
	}

	var toCompare []store.File

	for _, file := range current {
		// A file with a fingerprint need not be opened: an earlier scan did that.
		if file.Presence == "PRESENT" && !unseenIDs[file.ID] && file.QuickHash == "" && sizes[renameSize{file.Size, file.Format}] {
			toCompare = append(toCompare, file)
		}
	}

	if state, err := compareFiles(ctx, catalog, src, options.Comparing, toCompare); err != nil {
		return state, err
	}

	// When several lost files have the same content, the first path chooses first. A map gives its files in a new order every time.
	slices.SortFunc(lost, func(a, b store.File) int { return strings.Compare(a.Path, b.Path) })
	knownIDs := make(map[string]bool)

	for _, file := range files {
		knownIDs[file.ID] = true
	}

	for _, file := range lost {
		to, moved, err := catalog.FollowLost(ctx, file.ID, excluded[file.QuickHash])

		if moved {
			delete(unseen, file.Path)

			switch {
			case to.SourceID != src.ID():
				r.Moved++
			// The new place was counted already: as "the same" when an earlier scan knew it, otherwise as new.
			case knownIDs[to.ID]:
				r.Renamed++
				r.Same = max(0, r.Same-1)
			default:
				r.Renamed++
				r.New = max(0, r.New-1)
			}
		}

		if ctx.Err() != nil {
			return "UNREACHABLE", ctx.Err()
		}

		if err != nil {
			return "", err
		}
	}

	r.Problems = slices.DeleteFunc(r.Problems, func(problem Problem) bool {
		return errors.Is(problem.Err, ErrEmptied) && !anyBelow(unseen, problem.Path)
	})

	return "", nil
}

// anyBelow tells whether a lost file is left in a folder. An empty folder is no problem any more when all its files were found at other places.
func anyBelow(unseen map[string]store.File, folder string) bool {
	for name := range unseen {
		if atOrBelow(name, map[string]bool{folder: true}) {
			return true
		}
	}

	return false
}

// compareFiles opens each file that may be a lost one and saves its fingerprint. A file that cannot be opened now is left out.
// When the storage is gone, or three files in a row take too long, the scan ends.
func compareFiles(ctx context.Context, catalog *store.Catalog, src source.Source, progress func(done, total int), files []store.File) (state string, err error) {
	if progress != nil && len(files) > 0 {
		progress(0, len(files))
	}

	var slowInARow int

	for i, file := range files {
		hash, openErr := compareFile(ctx, src, file)
		var saveErr error

		if openErr == nil {
			saveErr = catalog.SaveQuickHash(ctx, file.ID, file.Tag, hash)
		}

		if progress != nil {
			progress(i+1, len(files))
		}

		switch {
		case ctx.Err() != nil:
			return "UNREACHABLE", ctx.Err()
		case errors.Is(openErr, mountio.ErrUnreachable), errors.Is(openErr, source.ErrNotMounted):
			return "UNREACHABLE", fmt.Errorf("compare %q: %w", file.Path, openErr)
		case errors.Is(openErr, bookfile.ErrTooSlow):
			slowInARow++

			if slowInARow == 3 {
				return "UNREACHABLE", fmt.Errorf("compare %q: %w", file.Path, ErrSlowStorage)
			}
		default:
			slowInARow = 0
		}

		if saveErr != nil && !errors.Is(saveErr, store.ErrChanged) && !errors.Is(saveErr, store.ErrNotFound) {
			return "", saveErr
		}
	}

	return "", nil
}

// compareFile gives the fingerprint of one file.
func compareFile(ctx context.Context, src source.Source, file store.File) (string, error) {
	opened, err := bookfile.Open(ctx, src, file.Path, file.Tag, bookfile.DefaultLimits())

	if err != nil {
		return "", err
	}

	defer opened.Close()

	return opened.QuickHash()
}
