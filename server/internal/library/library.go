// Package library scans the libraries from the settings file, when somebody asks or at a set time.
package library

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/cover"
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

// Service knows all folders from the settings, in the order of the file.
type Service struct {
	catalog *store.Catalog
	dataDir string
	folders []scanFolder
	ids     []string // Everything that people can name in the command: "novels", "listening", "listening/cloud".
}

// scanFolder is one folder with all that a scan of it needs. source is already behind its door.
type scanFolder struct {
	library  config.Library
	folder   config.Folder
	source   source.Source
	schedule config.Schedule
}

// New makes a door for each storage and a source for each folder, and brings the libraries into the catalog. It scans nothing.
// open is OpenFolder when it is nil.
func New(ctx context.Context, cfg config.Config, catalog *store.Catalog, dataDir string, open Opener) (*Service, error) {
	if open == nil {
		// Use the same opener as OpenFolder and add the folder name below, once.
		open = openFS
	}

	s := &Service{catalog: catalog, dataDir: dataDir}
	// doors has one door for each storage by name, for example "cloud". All folders on ordinary disks share the one under "".
	doors := make(map[string]*mountio.Door)

	for _, library := range cfg.Libraries {
		s.ids = append(s.ids, library.ID)

		for _, folder := range library.Folders {
			storage := config.Storage{Profile: source.ProfileLocal}

			if folder.Storage != "" {
				storage = cfg.Storages[folder.Storage]
			}

			door := doors[folder.Storage]

			if door == nil {
				var err error
				door, err = mountio.NewDoor(mountio.LimitsFor(storage.Profile))

				if err != nil {
					return nil, fmt.Errorf("folder %q: %w", folder.ID, err)
				}

				doors[folder.Storage] = door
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

	// This comes last. Settings with a mistake must not change the catalog.
	if err := catalog.ApplySettings(ctx, catalogSettings(cfg.Libraries)); err != nil {
		return nil, err
	}

	return s, nil
}

// catalogSettings gives the part of the settings that the catalog keeps.
func catalogSettings(libraries []config.Library) []store.LibrarySetting {
	settings := make([]store.LibrarySetting, 0, len(libraries))

	for _, library := range libraries {
		setting := store.LibrarySetting{ID: library.ID, Name: library.Name, Kind: library.Kind}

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
	if request.Accept < 0 {
		return errors.New("a scan cannot accept a negative number of lost files")
	}

	folders := s.matchFolders(request)

	if request.ID != "" && len(folders) == 0 {
		return fmt.Errorf("there is no library or folder %q in the settings. There are: %s",
			request.ID, strings.Join(s.ids, ", "))
	}

	if request.Accept > 0 && len(folders) != 1 {
		ids := make([]string, 0, len(folders))

		for _, folder := range folders {
			ids = append(ids, folder.folder.ID)
		}

		return fmt.Errorf("--accept needs exactly one folder: %s", strings.Join(ids, ", "))
	}

	return s.scanFolders(ctx, folders, request.Accept, watch)
}

// matchFolders gives the folders that the request means.
func (s *Service) matchFolders(request Request) []scanFolder {
	if request.ID == "" {
		return s.folders
	}

	var folders []scanFolder

	for _, folder := range s.folders {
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

// scanFolders holds the lock and scans. The timetable calls it directly, because it always means one folder and never a library.
func (s *Service) scanFolders(ctx context.Context, folders []scanFolder, accept int, watch Watch) (err error) {
	unlock, err := store.LockScans(ctx, s.dataDir)

	if err != nil {
		return err
	}

	defer func() {
		unlockErr := unlock()

		if err == nil {
			err = unlockErr
		}
	}()

	// ready has the folders whose books may be opened.
	var ready []scanFolder

	for _, folder := range folders {
		if err := ctx.Err(); err != nil {
			return err
		}

		var comparing func(done, total int)

		if watch.Comparing != nil {
			comparing = func(done, total int) {
				watch.Comparing(OpenProgress{Library: folder.library, Folder: folder.folder, Done: done, Total: total})
			}
		}

		report, err := scan.Run(ctx, s.catalog, folder.source, scan.Options{
			Kind: folder.library.Kind, TextFiles: folder.library.TextFiles, Accept: accept, Comparing: comparing,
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

		var progress func(done, total int)

		if watch.Opening != nil {
			progress = func(done, total int) {
				watch.Opening(OpenProgress{Library: folder.library, Folder: folder.folder, Done: done, Total: total})
			}
		}

		report, err := scan.Read(ctx, s.catalog, folder.source, covers, progress)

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
