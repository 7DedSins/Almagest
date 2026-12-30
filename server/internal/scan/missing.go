package scan

import (
	"context"
	"errors"
	"fmt"
	"path"
	"time"

	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// This file decides which books are missing. A wrong "missing" is the worst mistake a scan can make, so there are several brakes:
// a place that was not seen says nothing, an empty folder is not believed, the storage is asked again at the end, and when
// very much is gone at once, only the owner can say that it is true.

// ErrEmptied says that a folder has no content any more, but books are known in it. The folder of a cloud drive that is off looks the same.
var ErrEmptied = errors.New("the folder is empty, but files are known there")

// RestTime is the shortest time between the two scans that make a file missing. Somebody who starts a scan twice in a row has looked only once:
// a disk that is just starting up can be wrong both times.
const RestTime = 10 * time.Minute

// knownFiles is what earlier scans found. Files that are already missing are not in it.
type knownFiles struct {
	// unseen starts with all files, by path. The walk deletes each one that it sees, and what is left at the end is lost.
	// Comparing LastSeenAt with the time of the scan would be shorter, but the clock of a computer can jump back.
	unseen map[string]store.File
	// folders has every folder with a known file in it or anywhere below it.
	folders map[string]bool
}

func findKnown(files []store.File) knownFiles {
	known := knownFiles{unseen: make(map[string]store.File), folders: make(map[string]bool)}

	for _, file := range files {
		if file.Presence == "MISSING" {
			continue
		}

		known.unseen[file.Path] = file

		// "shelf/author/Dune.epub" marks "shelf/author", "shelf" and ".". When a folder is marked already, so are all above it.
		for dir := path.Dir(file.Path); !known.folders[dir]; dir = path.Dir(dir) {
			known.folders[dir] = true

			if dir == "." || dir == "/" {
				break
			}
		}
	}

	return known
}

// probeSource asks whether the library folder is there.
func probeSource(ctx context.Context, src source.Source) error {
	probe, err := src.Probe(ctx)

	if err != nil {
		return fmt.Errorf("look at the library folder: %w", err)
	}

	if !probe.Reachable {
		return ErrNoFolder
	}

	return nil
}

// scanSource does the work of a scan and says how it ended. When State is "", the catalog failed, and nothing can be said about the source.
func scanSource(ctx context.Context, catalog *store.Catalog, src source.Source, options Options, files []store.File, lastGoodScanAt time.Time, report *Report) (store.ScanEnd, error) {
	if err := probeSource(ctx, src); err != nil {
		return store.ScanEnd{State: "UNREACHABLE"}, err
	}

	known := findKnown(files)
	total := len(known.unseen)
	state, err := walk(ctx, catalog, src, options, report, known)

	if err != nil {
		return store.ScanEnd{State: state}, err
	}

	// A renamed file is not lost. This must come before anybody counts the lost ones, or a renamed folder would look like a broken disk.
	state, err = report.followRenames(ctx, catalog, src, options, files, known.unseen)

	if err != nil {
		return store.ScanEnd{State: state}, err
	}

	lost, gone, judged, rootEmptied := findLost(files, known.unseen, report.Problems)
	report.Lost = len(lost)

	// The storage may have gone away during the walk. With nothing lost, a slow storage is spared the question.
	if report.Lost > 0 {
		if err := probeSource(ctx, src); err != nil {
			return store.ScanEnd{State: "UNREACHABLE"}, err
		}
	}

	// A negative gap means that the clock jumped back. Then nobody knows how long ago it was, and a file must not wait for years.
	gap := report.StartedAt.Sub(lastGoodScanAt)
	tooSoon := gap >= 0 && gap < RestTime

	return report.scanEnd(options.Accept, total, judged, rootEmptied, tooSoon, lost, gone), nil
}

// findLost gives the known files that are lost, and among them those that are gone from a folder with other content.
// judged is the number of known files in folders that can be trusted.
func findLost(files []store.File, unseen map[string]store.File, problems []Problem) (lost, gone []store.File, judged int, rootEmptied bool) {
	unreadable, emptied := problemPaths(problems)

	for _, file := range files {
		if file.Presence == "MISSING" || atOrBelow(file.Path, unreadable) {
			continue
		}

		held := atOrBelow(file.Path, emptied)

		if !held {
			judged++
		}

		if missing, ok := unseen[file.Path]; ok {
			lost = append(lost, missing)

			if !held {
				gone = append(gone, missing)
			}
		}
	}

	return lost, gone, judged, emptied["."]
}

// problemPaths sorts the paths of problems: unreadable places, and folders that are suddenly empty.
func problemPaths(problems []Problem) (unreadable, emptied map[string]bool) {
	// Both hold the paths of problems. Files below an unreadable place are left alone. Files below an emptied one count as
	// lost, so that the owner sees them, but only the owner can say that they are really gone.
	unreadable = make(map[string]bool)
	emptied = make(map[string]bool)

	for _, problem := range problems {
		if errors.Is(problem.Err, ErrEmptied) {
			emptied[problem.Path] = true
		} else {
			unreadable[problem.Path] = true
		}
	}

	return unreadable, emptied
}

// atOrBelow tells whether a file lies at one of the paths or below it.
func atOrBelow(name string, paths map[string]bool) bool {
	// Check "shelf2/Dune.epub", then "shelf2", then ".". "shelf" is never checked.
	for ; ; name = path.Dir(name) {
		if paths[name] {
			return true
		}

		if name == "." || name == "/" {
			return false
		}
	}
}

// scanEnd decides which files are marked.
func (r *Report) scanEnd(accept, total, judged int, rootEmptied, tooSoon bool, lost, gone []store.File) store.ScanEnd {
	end := store.ScanEnd{Good: true, Lost: r.Lost}
	// The owner said yes to a number. When more is lost by now, the yes does not count.
	accepted := accept > 0 && accept >= len(lost)

	switch {
	case accepted:
		for _, file := range lost {
			end.Missing = append(end.Missing, file.ID)
		}
	case suspectLoss(rootEmptied, len(gone), judged):
		r.Suspect = true

		outcome := "REJECTED_SHRINK"

		if rootEmptied {
			outcome = "REJECTED_EMPTY"
		}

		// Not Good, so the time and the number of the last good scan stay.
		return store.ScanEnd{State: "STALE", Lost: r.Lost, Outcome: outcome, Detail: fmt.Sprintf("%d of %d known files were not found", len(lost), total)}
	default:
		for _, file := range gone {
			switch {
			case file.Presence == "PRESENT":
				end.Absent = append(end.Absent, file.ID)
			case tooSoon:
				r.TooSoon++
			default:
				end.Missing = append(end.Missing, file.ID)
			}
		}
	}

	end.State, end.Detail = problemState(r.Problems, accepted)
	end.Outcome = "OK"

	if end.State == "DEGRADED" {
		end.Outcome = "PARTIAL"
	}

	return end
}

func suspectLoss(rootEmptied bool, gone, judged int) bool {
	// 5 of 24 is more than a fifth and suspect. 5 of 25 is exactly a fifth and allowed. In a tiny library, 4 lost files are ordinary.
	return rootEmptied || (gone >= 5 && gone*5 > judged)
}

// problemState gives the state of a source after a scan that is not suspect.
func problemState(problems []Problem, accepted bool) (state, detail string) {
	var first Problem
	count := 0

	for _, problem := range problems {
		if accepted && errors.Is(problem.Err, ErrEmptied) {
			// The owner just said that these folders are really empty.
			continue
		}

		if count == 0 {
			first = problem
		}

		count++
	}

	if count == 0 {
		return "OK", ""
	}

	return "DEGRADED", fmt.Sprintf("places that could not be seen: %d. The first is %s: %v", count, first.Path, first.Err)
}

// finishScan saves the end of a scan. A scan that was cancelled says nothing about the source, so its state stays as it was.
func finishScan(ctx context.Context, catalog *store.Catalog, sourceID string, report *Report, end store.ScanEnd, scanErr error) error {
	if err := ctx.Err(); err != nil {
		if scanErr != nil {
			return failRun(ctx, catalog, end.RunID, scanErr)
		}

		return failRun(ctx, catalog, end.RunID, err)
	}

	if end.State == "" {
		return failRun(ctx, catalog, end.RunID, scanErr)
	}

	end.At = report.StartedAt
	// 2 new, 1 changed, 5 the same and 2 renamed make 10 seen.
	end.Seen = report.New + report.Changed + report.Same + report.Renamed
	end.New, end.Changed, end.Lost = report.New, report.Changed, report.Lost

	if scanErr != nil {
		end.Detail = scanErr.Error()
		end.Outcome = "FAILED"

		if errors.Is(scanErr, ErrTooManyFolders) {
			end.Outcome = "PARTIAL"
		}
	}

	err := catalog.FinishScan(ctx, sourceID, end)

	if err != nil {
		if scanErr != nil {
			err = errors.Join(scanErr, err)
		}

		return failRun(ctx, catalog, end.RunID, err)
	}

	// Counted only now, when the marks are really saved.
	report.Absent = len(end.Absent)
	report.Missing = len(end.Missing)

	return scanErr
}

// failRun writes into the record why the scan failed, and gives the same error back.
func failRun(ctx context.Context, catalog *store.Catalog, id string, scanErr error) error {
	// ctx may be cancelled already, and nothing could be saved with it. WithoutCancel removes that, and the program still ends within 3 seconds.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()

	detail := scanErr.Error()

	// A cancelled scan only knows "context canceled". The cause can say more, for example that somebody stopped it.
	if cause := context.Cause(ctx); cause != nil {
		detail = cause.Error()
	}

	if err := catalog.FailRun(saveCtx, id, detail); err != nil {
		return errors.Join(scanErr, err)
	}

	return scanErr
}
