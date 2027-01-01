// Package library scans libraries from the settings file and the browser, when somebody asks or at a set time.
package library

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/cover"
	"github.com/7DedSins/Almagest/server/internal/events"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// Opener makes the source for one folder. OpenFolder is the real one. Tests pass another one.
type Opener func(folder config.Folder, storage config.Storage) (source.Source, error)

// OpenFolder makes the source for a folder on a disk or a mount. It does not look at the folder: its disk may be off now.
func OpenFolder(folder config.Folder, storage config.Storage) (source.Source, error) {
	src, err := openFS(folder, storage)

	if err != nil {
		return nil, fmt.Errorf("folder %q: %w", folder.ID, err)
	}

	return src, nil
}

func openFS(folder config.Folder, storage config.Storage) (source.Source, error) {
	src, err := source.NewFS(folder.ID, folder.Path, storage.Profile)

	if err != nil {
		return nil, err
	}

	if storage.Type != "" {
		mounted, err := src.OnMount(storage.Type)

		if err != nil {
			return nil, err
		}

		return mounted, nil
	}

	return src, nil
}

// Service knows all libraries and their folders. The ones from the settings file come first and stay. The browser can add and remove others while the program runs.
type Service struct {
	// ctx ends with the program. Scans that were started over the API live as long as it.
	ctx      context.Context
	logger   *slog.Logger
	catalog  *store.Catalog
	events   *events.Hub
	dataDir  string
	fileIDs  map[string]bool // The libraries of the settings file. They cannot be changed here.
	roots    []browserRoot
	schedule config.Schedule // For libraries from the browser.

	// editMu lets one change after the other happen, from its checks to its end. doors is only used by New and by such a change.
	editMu sync.Mutex
	doors  map[string]*mountio.Door // One for each storage by name, for example "cloud". All folders on ordinary disks share the one under "".

	// mu guards the two lists below. It is held only for a moment, never while a storage or the database is asked.
	mu      sync.RWMutex
	folders []scanFolder
	ids     []string // Everything that people can name in the command: "novels", "listening", "listening/cloud".
	// changed wakes the timetable after a change of the folders.
	changed chan struct{}

	// background counts the scans from Start. activeMu guards the scan that runs now. stop is nil when none does.
	background sync.WaitGroup
	activeMu   sync.Mutex
	active     Active
	stop       context.CancelCauseFunc
	told       time.Time // When "scan-progress" was sent the last time.
}

// scanFolder is one folder with all that a scan of it needs. source is already behind its door.
type scanFolder struct {
	library  config.Library
	folder   config.Folder
	source   *mountio.Gate
	schedule config.Schedule
}

// Options are the parts of a Service that can be left out.
type Options struct {
	Open   Opener       // OpenFolder when it is nil. Tests pass another one.
	Logger *slog.Logger // Without it, nothing is written.
	Events *events.Hub  // Hears when a scan begins, moves on and ends. The scan command has none.
}

// New makes a door for each storage and a source for each folder, and brings the libraries into the catalog. It scans nothing. ctx must live as long as the program.
func New(ctx context.Context, cfg config.Config, catalog *store.Catalog, dataDir string, options Options) (*Service, error) {
	open, logger := options.Open, options.Logger

	if open == nil {
		// Use the same opener as OpenFolder and add the folder name below, once.
		open = openFS
	}

	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	s := &Service{
		ctx: ctx, logger: logger, catalog: catalog, events: options.Events, dataDir: dataDir, schedule: cfg.Scan, fileIDs: make(map[string]bool),
		doors: make(map[string]*mountio.Door), changed: make(chan struct{}, 1),
	}

	for _, path := range cfg.LibraryRoots {
		// The default "/library" is no full path on Windows. Nothing can be there, so it is left out.
		if !filepath.IsAbs(path) {
			continue
		}

		root, err := newBrowserRoot(path)

		if err != nil {
			return nil, fmt.Errorf("library_roots: %w", err)
		}

		s.roots = append(s.roots, root)
	}

	for _, library := range cfg.Libraries {
		s.ids = append(s.ids, library.ID)
		s.fileIDs[library.ID] = true

		for _, folder := range library.Folders {
			storage := config.Storage{Profile: source.ProfileLocal}

			if folder.Storage != "" {
				storage = cfg.Storages[folder.Storage]
			}

			door, err := s.door(folder.Storage, storage.Profile)

			if err != nil {
				return nil, fmt.Errorf("folder %q: %w", folder.ID, err)
			}

			src, err := open(folder, storage)

			if err != nil {
				return nil, fmt.Errorf("folder %q: %w", folder.ID, err)
			}

			s.folders = append(s.folders, scanFolder{
				library: library, folder: folder, source: door.Source(src), schedule: cfg.ScheduleOf(folder),
			})

			// The folder without an own id has the id of its library, which is in the list already.
			if folder.ID != library.ID {
				s.ids = append(s.ids, folder.ID)
			}
		}
	}

	// This comes after the loop. Settings with a mistake must not change the catalog.
	if err := catalog.ApplySettings(ctx, catalogSettings(cfg.Libraries)); err != nil {
		return nil, err
	}

	browser, err := catalog.BrowserLibraries(ctx)

	if err != nil {
		return nil, err
	}

	for _, saved := range browser {
		folder, err := s.browserFolder(saved)

		// The settings file can be repaired before the next try, but this comes from the database. Perhaps it moved here from another system. The other
		// libraries must work all the same.
		if err != nil {
			logger.WarnContext(ctx, "a library from the browser cannot be scanned", "library", saved.ID, "error", err)
			continue
		}

		s.folders = append(s.folders, folder)
		s.ids = append(s.ids, saved.ID)
	}

	return s, nil
}

// Source returns the current source behind the door for a folder such as "novels/cloud".
func (s *Service) Source(folderID string) (source.Source, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, folder := range s.folders {
		if folder.folder.ID == folderID {
			return folder.source, true
		}
	}

	return nil, false
}

// HasFolders is false when there is nothing to scan.
func (s *Service) HasFolders() bool {
	folders, _ := s.snapshot()

	return len(folders) != 0
}

// snapshot copies the two lists. Whoever works with a copy is not disturbed when a library is added at the same moment. A scan keeps the folders it began with.
func (s *Service) snapshot() ([]scanFolder, []string) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return slices.Clone(s.folders), slices.Clone(s.ids)
}

// catalogSettings gives the part of the settings that the catalog keeps.
func catalogSettings(libraries []config.Library) []store.LibrarySetting {
	settings := make([]store.LibrarySetting, 0, len(libraries))

	for _, library := range libraries {
		setting := store.LibrarySetting{ID: library.ID, Name: library.Name, Kind: library.Kind, SortBy: library.SortBy}

		for _, folder := range library.Folders {
			setting.Sources = append(setting.Sources, store.SourceSetting{ID: folder.ID, Path: folder.Path})
		}

		settings = append(settings, setting)
	}

	return settings
}

// Request says what to scan.
type Request struct {
	ID     string // "" for all, a library id, or a folder id such as "listening/cloud".
	Accept int    // The owner says: up to this many lost files are really gone. Only for one folder.
}

// Result is what the scan of one folder gave.
type Result struct {
	Library config.Library
	Folder  config.Folder
	Report  scan.Report
	Err     error // Why this folder could not be scanned. The other folders go on.
}

// Watch is told what happens during a scan. Every function may be nil.
type Watch struct {
	Scanned   func(Result)       // After the list of a folder was saved.
	Comparing func(OpenProgress) // Before comparing files with lost ones (Done is 0) and after each file.
	Opening   func(OpenProgress) // Before the first book of a folder (Done is 0) and after each one.
	Opened    func(OpenResult)   // After the books of a folder, also when it ended early.
}

// OpenProgress says how far the opening of one folder is: 120 of 512.
type OpenProgress struct {
	Library     config.Library
	Folder      config.Folder
	Done, Total int
}

// OpenResult is what the opening of one folder gave.
type OpenResult struct {
	Library config.Library
	Folder  config.Folder
	Report  scan.ReadReport
	Err     error // Why it ended early. The next scan goes on from there.
}

// Scan first saves the file names of all folders, one folder after the other. Then it opens their new and changed books. A folder that fails does not
// stop the others.
// It returns store.ErrScanRunning when another scan is running, also one in another program.
func (s *Service) Scan(ctx context.Context, request Request, watch Watch) error {
	folders, err := s.requestFolders(request)

	if err != nil {
		return err
	}

	ctx, finish, err := s.beginScan(ctx, folders)

	if err != nil {
		return err
	}

	err = s.scanFolders(ctx, folders, request.Accept, watch)

	if finishErr := finish(); err == nil {
		err = finishErr
	}

	return err
}

// requestFolders checks a request and gives its folders.
func (s *Service) requestFolders(request Request) ([]scanFolder, error) {
	if request.Accept < 0 {
		return nil, requestError{"a scan cannot accept a negative number of lost files", ErrAccept}
	}

	all, known := s.snapshot()
	folders := matchFolders(all, request)

	if request.ID != "" && len(folders) == 0 {
		return nil, requestError{fmt.Sprintf("there is no library or folder %q to scan. There are: %s", request.ID, strings.Join(known, ", ")), ErrNoFolder}
	}

	if request.Accept > 0 && len(folders) != 1 {
		ids := make([]string, 0, len(folders))

		for _, folder := range folders {
			ids = append(ids, folder.folder.ID)
		}

		return nil, requestError{"--accept needs exactly one folder: " + strings.Join(ids, ", "), ErrAccept}
	}

	return folders, nil
}

// matchFolders gives the folders that the request means.
func matchFolders(all []scanFolder, request Request) []scanFolder {
	if request.ID == "" {
		return all
	}

	var folders []scanFolder

	for _, folder := range all {
		// "listening" can be a library and also its folder without an own id. A number of lost files belongs to one folder, so here it is the folder.
		if request.Accept > 0 && request.ID == folder.folder.ID {
			return []scanFolder{folder}
		}

		if request.ID == folder.library.ID || request.ID == folder.folder.ID {
			folders = append(folders, folder)
		}
	}

	return folders
}

// scanFolders does the work of a scan, between beginScan and finish.
func (s *Service) scanFolders(ctx context.Context, folders []scanFolder, accept int, watch Watch) error {
	// ready has the folders whose books may be opened.
	var ready []scanFolder

	for _, folder := range folders {
		if err := ctx.Err(); err != nil {
			return err
		}

		s.progress(folder, Listing, 0, 0)
		report, err := scan.Run(ctx, s.catalog, folder.source, scan.Options{
			Kind: folder.library.Kind, TextFiles: folder.library.TextFiles, Accept: accept,
			Listing: func(done int) { s.progress(folder, Listing, done, 0) },
			Comparing: func(done, total int) {
				s.progress(folder, Comparing, done, total)

				if watch.Comparing != nil {
					watch.Comparing(OpenProgress{Library: folder.library, Folder: folder.folder, Done: done, Total: total})
				}
			},
		})

		if watch.Scanned != nil {
			watch.Scanned(Result{Library: folder.library, Folder: folder.folder, Report: report, Err: err})
		}

		// When very much is gone at once, another disk may be in this place. Its files must not become books.
		if err == nil && !report.Suspect {
			ready = append(ready, folder)
		}
	}

	if len(ready) == 0 {
		return ctx.Err()
	}

	covers, err := s.openCovers(ctx)

	if err != nil {
		return err
	}

	for _, folder := range ready {
		if err := ctx.Err(); err != nil {
			return err
		}

		report, err := scan.Read(ctx, s.catalog, folder.source, covers, func(done, total int) {
			s.progress(folder, Opening, done, total)

			if watch.Opening != nil {
				watch.Opening(OpenProgress{Library: folder.library, Folder: folder.folder, Done: done, Total: total})
			}
		})

		if watch.Opened != nil {
			watch.Opened(OpenResult{Library: folder.library, Folder: folder.folder, Report: report, Err: err})
		}
	}

	return ctx.Err()
}

// openCovers gives the folder /data/derived/covers. Everything in it can be made again, so the owner may delete it at any time. Then the catalog forgets
// all covers first, and the scan opens those books again. When the program ends between the two steps, the folder is still missing, and the next scan
// begins with the same.
func (s *Service) openCovers(ctx context.Context) (*cover.Folder, error) {
	exists, err := cover.Exists(s.dataDir)

	if err != nil {
		return nil, err
	}

	if !exists {
		if err := s.catalog.ForgetCovers(ctx); err != nil {
			return nil, err
		}
	}

	return cover.Open(s.dataDir)
}
