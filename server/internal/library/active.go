package library

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/7DedSins/Almagest/server/internal/store"
)

var (
	// ErrNoFolder is for an id that no library and no folder has.
	ErrNoFolder = errors.New("no library or folder has this id")
	// ErrAccept is for a number of lost files that is negative, or that does not belong to exactly one folder.
	ErrAccept = errors.New("this number of lost files cannot be accepted")
	// ErrNoScan is for stopping when this program does not scan.
	ErrNoScan = errors.New("no scan is running")

	// errStopped is the reason of a scan that somebody stopped. It stands in the record of the scan.
	errStopped = errors.New("somebody stopped the scan")
)

// requestError has a text for people, and one of the errors above for errors.Is.
type requestError struct {
	text string
	kind error
}

func (e requestError) Error() string { return e.text }
func (e requestError) Unwrap() error { return e.kind }

// Phase is what a scan does with a folder now.
type Phase string

const (
	// Listing reads the names of all files.
	Listing Phase = "LISTING"
	// Comparing looks into new files, because one of them may be a lost file with another name.
	Comparing Phase = "COMPARING"
	// Opening reads the titles and covers of new books.
	Opening Phase = "OPENING"
)

// Active is how far the running scan is. Total is 0 while nobody knows how much there is.
type Active struct {
	StartedAt time.Time `json:"startedAt"`
	LibraryID string    `json:"libraryId"`
	FolderID  string    `json:"folderId"`
	Phase     Phase     `json:"phase"`
	Done      int       `json:"done"`
	Total     int       `json:"total"`
	Stopping  bool      `json:"stopping"`
}

// Start begins a scan and returns at once. The scan belongs to the program: it goes on when the request that asked for it is over.
func (s *Service) Start(request Request) error {
	folders, err := s.requestFolders(request)

	if err != nil {
		return err
	}

	ctx, finish, err := s.beginScan(s.ctx, folders)

	if err != nil {
		return err
	}

	s.background.Go(func() { s.scanAndLog(ctx, s.logger, finish, folders, request.Accept) })

	return nil
}

// Wait returns when no scan from Start is running. The database may be closed only after that.
func (s *Service) Wait() {
	s.background.Wait()
}

// Active gives the scan that this program does now, also one of the timetable. A scan of the command "almagest scan" is in another program, so it is not seen here.
func (s *Service) Active() (Active, bool) {
	s.activeMu.Lock()
	defer s.activeMu.Unlock()

	return s.active, s.stop != nil
}

// Stop asks the running scan to end. What it has saved stays, and the next scan goes on from there.
func (s *Service) Stop() error {
	s.activeMu.Lock()
	defer s.activeMu.Unlock()

	if s.stop == nil {
		return ErrNoScan
	}

	s.active.Stopping = true
	s.stop(errStopped)

	return nil
}

// Runs gives the newest five scans of every folder, the newest first.
func (s *Service) Runs(ctx context.Context) ([]store.Run, error) {
	var runs []store.Run
	folders, _ := s.snapshot()

	for _, folder := range folders {
		some, err := s.catalog.Runs(ctx, folder.folder.ID, 5)

		if err != nil {
			return nil, err
		}

		runs = append(runs, some...)
	}

	slices.SortStableFunc(runs, func(a, b store.Run) int { return b.StartedAt.Compare(a.StartedAt) })

	return runs, nil
}

// beginScan takes the lock and makes the scan visible for Active and Stop. Only one scan can hold the lock, so there is only one active scan too. The caller works with the
// new ctx, which ends with Stop, and must call finish.
func (s *Service) beginScan(ctx context.Context, folders []scanFolder) (scanCtx context.Context, finish func() error, err error) {
	unlock, err := store.LockScans(ctx, s.dataDir)

	if err != nil {
		return nil, nil, err
	}

	ctx, stop := context.WithCancelCause(ctx)
	s.activeMu.Lock()
	defer s.activeMu.Unlock()
	s.active, s.stop = Active{StartedAt: time.Now().UTC(), Phase: Listing}, stop

	// A scan of everything can have no folder at all.
	if len(folders) != 0 {
		s.active.LibraryID, s.active.FolderID = folders[0].library.ID, folders[0].folder.ID
	}

	s.told = s.active.StartedAt
	s.events.Publish("scan-started", map[string]any{"running": s.active})

	return ctx, func() error {
		stop(nil)
		s.activeMu.Lock()
		s.active, s.stop = Active{}, nil

		s.events.Publish("scan-finished", map[string]any{"running": nil})

		s.activeMu.Unlock()

		// The lock is the last thing to go. The next scan may begin at that moment and becomes the active one.
		return unlock()
	}, nil
}

// progress says what the scan does now.
func (s *Service) progress(folder scanFolder, phase Phase, done, total int) {
	s.activeMu.Lock()
	defer s.activeMu.Unlock()
	moved := s.active.FolderID != folder.folder.ID || s.active.Phase != phase
	s.active.LibraryID, s.active.FolderID = folder.library.ID, folder.folder.ID
	s.active.Phase, s.active.Done, s.active.Total = phase, done, total

	// A scan of 10,000 small files would otherwise send thousands of events in a second.
	if moved || time.Since(s.told) >= time.Second {
		s.told = time.Now()
		s.events.Publish("scan-progress", map[string]any{"running": s.active})
	}
}

// scanAndLog does a scan that nobody watches, from beginScan to its end. The results go to the log. started is when the last folder began, or zero.
func (s *Service) scanAndLog(ctx context.Context, logger *slog.Logger, finish func() error, folders []scanFolder, accept int) (started time.Time) {
	err := s.scanFolders(ctx, folders, accept, Watch{
		Scanned: func(result Result) {
			started = result.Report.StartedAt
			logResult(ctx, logger, result)
		},
		Opened: func(result OpenResult) { logOpened(ctx, logger, result) },
	})
	stopped := errors.Is(context.Cause(ctx), errStopped)

	// When ctx has ended, err only says so.
	if ctx.Err() != nil {
		err = nil
	}

	if err = errors.Join(err, finish()); err != nil {
		logger.Warn("scan failed", "error", err)
	}

	if stopped {
		logger.Info("scan stopped")
	}

	return started
}
