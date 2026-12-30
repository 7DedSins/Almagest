package library

import (
	"context"
	"errors"
	"log/slog"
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
	timetable := s.appointments(ctx, logger)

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
			timetable = s.appointments(ctx, logger)
		case <-timer.C:
		}

		timer.Stop()
	}
}

// appointments gives every folder with a time. The time comes from the last scan in the catalog, so asking again after a change does not move the scans of the others.
func (s *Service) appointments(ctx context.Context, logger *slog.Logger) []appointment {
	var timetable []appointment
	folders, _ := s.snapshot()

	for _, folder := range folders {
		if folder.schedule.Off() {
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
	scanCtx, finish, err := s.beginScan(ctx, []scanFolder{folder})

	// When ctx ends just after the lock was taken, err is nil. Then the scan must begin, because only its end gives the lock back.
	if ctx.Err() != nil && err != nil {
		return
	}

	if errors.Is(err, store.ErrScanRunning) {
		// A busy scan at 10:00 is tried again at 10:05.
		item.due = started.Add(5 * time.Minute)
		logger.InfoContext(ctx, "scan postponed", "folder", folder.folder.ID)

		return
	}

	if err != nil {
		logger.WarnContext(ctx, "scan failed", "folder", folder.folder.ID, "error", err)
	} else if recorded := s.scanAndLog(scanCtx, logger, finish, []scanFolder{folder}, 0); !recorded.IsZero() {
		// The record in the catalog has this time too, so the plan stays the same after a restart.
		started = recorded.In(started.Location())
	}

	item.due = folder.schedule.Next(started, time.Now().Round(0))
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
