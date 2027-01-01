package library

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

var (
	// ErrFromFile is for a library that is in the settings file. The file wins, so a change here would be gone after the next start.
	ErrFromFile = errors.New("this library is in the settings file")
	// ErrFolderUsed is for a folder that is a library already, or lies in one or around one. Its books would be there twice.
	ErrFolderUsed = errors.New("this folder belongs to another library")
	// ErrName is for a name that is empty, too long or invisible.
	ErrName = errors.New("A library needs a name with 1 to 100 characters")
)

// cloudKinds are the kinds of storage that are far away, as Linux calls them. They are read slowly, and the kind is saved: when a cloud drive is not connected, its
// folder is there but is an ordinary, empty one.
var cloudKinds = []string{"fuse.rclone", "fuse.sshfs", "fuse.s3fs", "fuse.gcsfuse", "fuse.davfs2", "davfs", "nfs", "nfs4", "cifs", "smb3", "smbfs", "ceph", "fuse.glusterfs"}

// Editable is false for a library that is in the settings file now.
func (s *Service) Editable(id string) bool {
	return !s.fileIDs[id]
}

// Add makes a library from a folder. It is not scanned yet.
func (s *Service) Add(ctx context.Context, name string, kind format.Kind, path string, textFiles bool) (libraryID string, err error) {
	s.editMu.Lock()
	defer s.editMu.Unlock()

	if !store.ValidName(name) {
		return "", ErrName
	}

	root, path, err := s.findRoot(path)

	if err != nil {
		return "", err
	}

	var real string
	settings, err := mountio.Ask(ctx, root.gate, func(context.Context) (store.FolderSettings, error) {
		var err error
		real, err = s.realFolder(root, path)

		if err != nil {
			return store.FolderSettings{}, err
		}

		mount, err := source.FolderMountKind(real)
		settings := store.FolderSettings{Root: path, TextFiles: textFiles}

		if slices.Contains(cloudKinds, mount) {
			settings.Slow, settings.Type = true, mount
		}

		return settings, err
	})

	if err != nil {
		return "", err
	}

	folders, _ := s.snapshot()

	for _, folder := range folders {
		// Ebooks and audiobooks may lie in the same folder. Each library lists only its own kind.
		if folder.library.Kind == kind && (overlap(folder.folder.Path, path) || overlap(folder.folder.Path, real)) {
			return "", ErrFolderUsed
		}
	}

	saved, err := s.catalog.AddBrowserLibrary(ctx, name, kind, settings)

	if err != nil {
		return "", err
	}

	folder, err := s.browserFolder(saved)

	if err != nil {
		return "", err
	}

	s.change(func() {
		s.folders = append(s.folders, folder)
		s.ids = append(s.ids, saved.ID)
	})

	return saved.ID, nil
}

// Rename gives a browser library another name.
func (s *Service) Rename(ctx context.Context, id, name string) error {
	return s.Edit(ctx, id, &name, nil)
}

// Edit applies the name and sort order supplied by the owner.
func (s *Service) Edit(ctx context.Context, id string, name, sortBy *string) error {
	s.editMu.Lock()
	defer s.editMu.Unlock()

	if !s.Editable(id) {
		return ErrFromFile
	}

	if name != nil && !store.ValidName(*name) {
		return ErrName
	}

	if err := s.catalog.UpdateBrowserLibrary(ctx, id, name, sortBy); err != nil {
		return err
	}

	s.change(func() {
		for i := range s.folders {
			library := &s.folders[i].library

			if library.ID == id {
				if name != nil {
					library.Name = *name
				}

				if sortBy != nil {
					library.SortBy = *sortBy
				}
			}
		}
	})

	return nil
}

// Remove hides a library and ends its scans. Its books and everybody's places stay in the database.
func (s *Service) Remove(ctx context.Context, id string) error {
	s.editMu.Lock()
	defer s.editMu.Unlock()

	if !s.Editable(id) {
		return ErrFromFile
	}

	if err := s.catalog.RemoveLibrary(ctx, id, time.Now()); err != nil {
		return err
	}

	s.change(func() {
		s.folders = slices.DeleteFunc(s.folders, func(folder scanFolder) bool { return folder.library.ID == id })
		s.ids = slices.DeleteFunc(s.ids, func(known string) bool { return known == id })
	})

	return nil
}

// change does work on the list of folders while nobody reads it, and then wakes the timetable.
func (s *Service) change(work func()) {
	s.mu.Lock()
	work()
	s.mu.Unlock()

	// The channel has room for one signal. When one is waiting already, a second one would tell nothing new.
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

// browserFolder makes everything that a scan needs from a saved library.
func (s *Service) browserFolder(saved store.BrowserLibrary) (scanFolder, error) {
	storage := config.Storage{Profile: source.ProfileLocal, Type: saved.Folder.Type}

	if saved.Folder.Slow {
		storage.Profile = source.ProfileSlow
	}

	// All ordinary disks share the door "". All folders of one kind of cloud share one too, because they are probably the same drive. "type " in front
	// keeps it apart from the doors of the settings file, whose names have no space.
	doorName := ""

	if saved.Folder.Slow {
		doorName = "type " + saved.Folder.Type
	}

	door, err := s.door(doorName, storage.Profile)

	if err != nil {
		return scanFolder{}, err
	}

	folder := config.Folder{ID: saved.SourceID, Path: saved.Folder.Root}
	src, err := openFS(folder, storage)

	if err != nil {
		return scanFolder{}, err
	}

	return scanFolder{
		library: config.Library{ID: saved.ID, Name: saved.Name, Kind: saved.Kind, SortBy: strings.ToLower(saved.SortBy), TextFiles: saved.Folder.TextFiles, Folders: []config.Folder{folder}},
		folder:  folder, source: door.Source(src), schedule: s.schedule,
	}, nil
}

// door gives the door with this name and makes it the first time.
func (s *Service) door(name, profile string) (*mountio.Door, error) {
	if door := s.doors[name]; door != nil {
		return door, nil
	}

	door, err := mountio.NewDoor(mountio.LimitsFor(profile))

	if err != nil {
		return nil, err
	}

	s.doors[name] = door

	return door, nil
}
