package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/source"
)

// The errors about a folder that somebody chose. A door counts strange errors of a storage and closes after three. These are no fault of the storage, and wrapping
// ErrInvalid or ErrNotExist tells the door so.
var (
	// ErrFolderPlace is for a folder that is not below the allowed ones, or too close to the data folder.
	ErrFolderPlace = fmt.Errorf("this folder is not in an allowed place: %w", fs.ErrInvalid)
	// ErrFolderMissing is for a path without a folder.
	ErrFolderMissing = fmt.Errorf("this folder does not exist: %w", fs.ErrNotExist)
)

// maxFolders is how many folders one answer has.
const maxFolders = 1000

// FolderList is what is directly inside a folder. Path and Parent are "" for the list of the allowed folders themselves.
type FolderList struct {
	Path, Parent string
	Folders      []FolderName
	More         bool // There are more than maxFolders.
}

// FolderName is one folder in the list: "Herbert" and "/library/Novels/Herbert".
type FolderName struct{ Name, Path string }

// browserRoot is a folder below which the browser may add libraries, for example "/library". It has its own gate with the limits of a slow storage, so looking
// around in a dead cloud drive does not hold back a scan.
type browserRoot struct {
	path string
	gate *mountio.Gate
}

func newBrowserRoot(path string) (browserRoot, error) {
	door, err := mountio.NewDoor(mountio.LimitsFor(source.ProfileSlow))

	if err != nil {
		return browserRoot{}, err
	}

	src, err := source.NewFS("folders", path, source.ProfileSlow)

	if err != nil {
		return browserRoot{}, err
	}

	return browserRoot{path: path, gate: door.Source(src)}, nil
}

// findRoot gives the allowed folder that path is in, and the path without extra slashes. It looks at the text only and not at the disk.
func (s *Service) findRoot(path string) (browserRoot, string, error) {
	// ".." has no use here, and with links in the path it can lead to another place than it seems.
	if !filepath.IsAbs(path) || slices.Contains(strings.Split(filepath.ToSlash(path), "/"), "..") {
		return browserRoot{}, "", ErrFolderPlace
	}

	path = filepath.Clean(path)

	for _, root := range s.roots {
		if config.FolderInside(path, root.path) {
			return root, path, nil
		}
	}

	return browserRoot{}, "", ErrFolderPlace
}

// realFolder follows all links and gives the real path. A link inside /library can point to /data or to /etc, so only the real path decides whether a folder is
// allowed. It touches the storage, so it must run behind the gate of root.
func (s *Service) realFolder(root browserRoot, path string) (string, error) {
	realRoot, err := filepath.EvalSymlinks(root.path)

	if err != nil {
		return "", folderError(err)
	}

	real, err := filepath.EvalSymlinks(path)

	if err != nil {
		return "", folderError(err)
	}

	data, err := filepath.EvalSymlinks(s.dataDir)

	if err != nil {
		return "", err
	}

	if !config.FolderInside(real, realRoot) || overlap(real, data) {
		return "", ErrFolderPlace
	}

	info, err := os.Stat(real)

	if err != nil {
		return "", folderError(err)
	}

	if !info.IsDir() {
		return "", ErrFolderMissing
	}

	return real, nil
}

// folderError says ErrFolderMissing when a path does not exist. "/library/book.epub/x" gives ENOTDIR, because a file is where a folder should be.
func folderError(err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return ErrFolderMissing
	}

	return err
}

// overlap is true when two folders are the same or one lies in the other.
func overlap(a, b string) bool {
	return config.FolderInside(a, b) || config.FolderInside(b, a)
}

// Folders lists the folders directly inside path, so that a person can choose one. "" gives the allowed folders.
func (s *Service) Folders(ctx context.Context, path string) (FolderList, error) {
	if path == "" {
		list := FolderList{Folders: make([]FolderName, 0, len(s.roots))}

		for _, root := range s.roots {
			list.Folders = append(list.Folders, FolderName{Name: filepath.Base(root.path), Path: root.path})
		}

		return list, nil
	}

	root, path, err := s.findRoot(path)

	if err != nil {
		return FolderList{}, err
	}

	return mountio.Ask(ctx, root.gate, func(ctx context.Context) (FolderList, error) {
		real, err := s.realFolder(root, path)

		if err != nil {
			return FolderList{}, err
		}

		entries, err := os.ReadDir(real)

		if err != nil {
			return FolderList{}, folderError(err)
		}

		list := FolderList{Path: path, Folders: []FolderName{}}

		if path != root.path {
			list.Parent = filepath.Dir(path)
		}

		// Some storages tell capitals apart, and people do not: "A", "Audio", "b".
		slices.SortFunc(entries, func(a, b fs.DirEntry) int {
			return strings.Compare(strings.ToLower(a.Name()), strings.ToLower(b.Name()))
		})

		for _, entry := range entries {
			if ctx.Err() != nil {
				return FolderList{}, ctx.Err()
			}

			child := filepath.Join(path, entry.Name())

			if !s.canBeChosen(root, child, entry) {
				continue
			}

			if len(list.Folders) == maxFolders {
				list.More = true
				break
			}

			list.Folders = append(list.Folders, FolderName{Name: entry.Name(), Path: child})
		}

		return list, nil
	})
}

// canBeChosen says whether an entry belongs in the list. Asking the storage about each folder would take long on a cloud drive, so it does that only for links.
// Add checks every folder again.
func (s *Service) canBeChosen(root browserRoot, path string, entry fs.DirEntry) bool {
	// JSON can only hold valid text, so an old name with other bytes could not come back.
	if scan.Ignored(source.Entry{Name: entry.Name(), Dir: true}) || !utf8.ValidString(entry.Name()) {
		return false
	}

	// On Windows, a junction is a link that calls itself irregular.
	if entry.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		_, err := s.realFolder(root, path)

		return err == nil
	}

	return entry.IsDir() && !overlap(path, s.dataDir)
}
