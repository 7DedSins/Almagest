package library

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// appointment is a folder with the time of its next scan.
type appointment struct {
	folder scanFolder
	due    time.Time
}

// RunTimetable scans folders at the times from the settings until ctx is done. A scan that hangs in a dead mount does not hold it back: scan.Run returns as soon as ctx is cancelled.
func (s *Service) RunTimetable(ctx context.Context, logger *slog.Logger) {
	timetable := s.appointments(ctx, logger, nil)

	for ctx.Err() == nil {
		for i := range timetable {
			item := &timetable[i]

			if ctx.Err() == nil && !item.due.After(time.Now().Round(0)) {
				s.scanDue(ctx, logger, item)
			}
		}

		// A timer also stops while a laptop sleeps. So it never waits longer than a minute, and then the clock on the wall is read again.
		now := time.Now().Round(0)
		wait := time.Minute

		for _, item := range timetable {
			wait = min(wait, item.due.Sub(now))
		}

		timer := time.NewTimer(wait)

		select {
		case <-ctx.Done():
		case <-s.changed:
			timetable = s.appointments(ctx, logger, timetable)
		case <-timer.C:
		}

		timer.Stop()
	}
}

// appointments gives every folder with a time. A folder that was in the old list keeps its time, so adding a library does not move the scans of the others.
func (s *Service) appointments(ctx context.Context, logger *slog.Logger, old []appointment) []appointment {
	var timetable []appointment
	folders, _ := s.snapshot()

	for _, folder := range folders {
		if folder.schedule.Off() {
			continue
		}

		// A library that was removed and came back has a new source, so it counts as a new one.
		known := slices.IndexFunc(old, func(item appointment) bool { return item.folder.source == folder.source })

		if known >= 0 {
			timetable = append(timetable, appointment{folder: folder, due: old[known].due})
			continue
		}

		var last time.Time
		runs, err := s.catalog.Runs(ctx, folder.folder.ID, 1)

		if ctx.Err() != nil {
			return nil
		}

		if err != nil {
			logger.WarnContext(ctx, "scan failed", "folder", folder.folder.ID, "error", err)
		} else if len(runs) != 0 {
			last = runs[0].StartedAt
		}

		// Go keeps two clocks in a time. One of them stops while a laptop sleeps. Round(0) removes it, and only the clock on the wall counts.
		due := folder.schedule.Next(last, time.Now().Round(0))
		timetable = append(timetable, appointment{folder: folder, due: due})
	}

	return timetable
}

// scanDue scans one folder and sets the time of its next scan.
func (s *Service) scanDue(ctx context.Context, logger *slog.Logger, item *appointment) {
	folder := item.folder
	started := time.Now().Round(0)
	err := s.scanFolders(ctx, []scanFolder{folder}, 0, Watch{
		Scanned: func(result Result) {
			// The record in the catalog has this time too, so the plan stays the same after a restart.
			started = result.Report.StartedAt.In(started.Location())
			logResult(ctx, logger, result)
		},
		Opened: func(result OpenResult) { logOpened(ctx, logger, result) },
	})

	if ctx.Err() != nil {
		return
	}

	now := time.Now().Round(0)

	if errors.Is(err, store.ErrScanRunning) {
		// A busy scan at 10:00 is tried again at 10:05.
		item.due = now.Add(5 * time.Minute)
		logger.InfoContext(ctx, "scan postponed", "folder", folder.folder.ID)

		return
	}

	if err != nil {
		logger.WarnContext(ctx, "scan failed", "folder", folder.folder.ID, "error", err)
	}

	item.due = folder.schedule.Next(started, now)
}

func logResult(ctx context.Context, logger *slog.Logger, result Result) {
	if ctx.Err() != nil {
		return
	}

	id := result.Folder.ID

	if result.Err != nil {
		logger.WarnContext(ctx, "scan failed", "folder", id, "error", result.Err)

		return
	}

	report := result.Report
	logger.InfoContext(ctx, "scan finished", "folder", id, "new", report.New, "changed", report.Changed,
		"same", report.Same, "lost", report.Lost, "missing", report.Missing, "problems", len(report.Problems),
		"renamed", report.Renamed, "moved", report.Moved)

	if report.Suspect && ctx.Err() == nil {
		logger.WarnContext(ctx, "scan needs a look", "folder", id, "lost", report.Lost)
	}
}

// logOpened writes one line about the books of a folder. Most scans find nothing new, and then there is no line.
func logOpened(ctx context.Context, logger *slog.Logger, result OpenResult) {
	report := result.Report

	if ctx.Err() != nil || report.Total == 0 && result.Err == nil {
		return
	}

	id := result.Folder.ID

	if result.Err != nil {
		logger.WarnContext(ctx, "opening books stopped", "folder", id, "opened", report.Opened,
			"later", len(report.Later), "error", result.Err)

		return
	}

	logger.InfoContext(ctx, "books opened", "folder", id, "opened", report.Opened,
		"bad", len(report.Bad), "later", len(report.Later))
}
