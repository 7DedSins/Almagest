package source

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// ProfileLocal is the text "local". ProfileSlow is the text "slow".
// Both use this driver. Later code reads the string to decide which limits apply.
const (
	ProfileLocal = "local"
	ProfileSlow  = "slow"
)

// FS is one library folder. id "books" and root "D:\library" with profile "local" is ordinary disk.
// profile "slow" does the same reads. The mount limits are not in this type.
type FS struct {
	id      string
	root    string
	profile string
}

func NewFS(id, root, profile string) (*FS, error) {
	if id == "" {
		return nil, fmt.Errorf("source id is empty")
	}

	if profile != ProfileLocal && profile != ProfileSlow {
		return nil, fmt.Errorf("source profile %q", profile)
	}

	if !filepath.IsAbs(root) {
		return nil, fmt.Errorf("source root is not absolute")
	}

	// id is "books". profile is "local" or "slow".
	// root "D:\library\" cleans to "D:\library". The same call with "/library/" cleans to "/library".
	return &FS{
		id:      id,
		root:    filepath.Clean(root),
		profile: profile,
	}, nil
}

// ID() is "books" when NewFS was called with that id.
func (f *FS) ID() string {
	return f.id
}

// Profile() is "local" or "slow", the same string NewFS stored.
func (f *FS) Profile() string {
	return f.profile
}

func (f *FS) Probe(ctx context.Context) (ProbeResult, error) {
	// A cancelled context stops here. ctx.Err() is context.Canceled, and os.Stat is not called.
	if err := ctx.Err(); err != nil {
		return ProbeResult{}, err
	}

	info, err := os.Stat(f.root)

	if err != nil {
		if os.IsNotExist(err) {
			// The root is not on disk. ProbeResult{} means Reachable is false. err is nil on purpose.
			return ProbeResult{}, nil
		}

		return ProbeResult{}, err
	}

	if !info.IsDir() {
		// The root path is a file, not a folder. That is an error, not an empty library.
		return ProbeResult{}, fmt.Errorf("source root is not a directory")
	}

	listed, err := os.ReadDir(f.root)

	if err != nil {
		return ProbeResult{}, err
	}

	// listed holds the children. len 0 makes Empty true. One child "a.epub" makes Empty false.
	return ProbeResult{Reachable: true, Empty: len(listed) == 0}, nil
}

func (f *FS) List(ctx context.Context, dir string) ([]Entry, error) {
	// A cancelled context stops here. os.OpenRoot is not called.
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// dir "" is the library folder. cleanName rejects name "../secret" before disk access.
	name, err := cleanName(dir)

	if err != nil {
		return nil, err
	}

	// An os.Root is a folder that no path or link opened through it can leave.
	// It is opened again for each call. A cloud mount that restarts becomes a new folder,
	// and an os.Root kept from before would still point at the old, dead one.
	root, err := os.OpenRoot(f.root)

	if err != nil {
		return nil, err
	}

	defer root.Close()

	// When "fav" is a link to "shelf", name "fav" gives resolved "shelf". Without links both are equal.
	resolved, err := f.resolve(root, name)

	if err != nil {
		return nil, err
	}

	info, err := root.Stat(filepath.FromSlash(resolved))

	if err != nil {
		return nil, err
	}

	if !info.IsDir() {
		return nil, fmt.Errorf("path %q is not a directory", dir)
	}

	// FromSlash turns "shelf/a.epub" into `shelf\a.epub` on Windows. On Linux it changes nothing.
	folder, err := root.Open(filepath.FromSlash(resolved))

	if err != nil {
		return nil, err
	}

	// -1 reads everything. An error halfway must not look like a short folder.
	listed, err := folder.ReadDir(-1)
	closeErr := folder.Close()

	if err != nil {
		return nil, err
	}

	if closeErr != nil {
		return nil, closeErr
	}

	// parents is nil until the first linked folder needs it. linkEntry then fills it once,
	// through the pointer &parents, and the next links in this folder use the same list.
	var parents []string

	// entries starts empty. Children "b.txt" and "a.epub" are appended, then sorted below.
	entries := make([]Entry, 0, len(listed))

	for _, item := range listed {
		if item.Type()&linkModes != 0 {
			// A link shows the size, date and kind of its target. A bad link gets Err and stays in the list.
			entries = append(entries, f.linkEntry(root, name, resolved, item.Name(), &parents))
			continue
		}

		info, err := item.Info()

		if err != nil {
			return nil, err
		}

		// Name is the base name "a.epub". ModTime is UTC. Dir is false for that file.
		entries = append(entries, Entry{
			Name:    item.Name(),
			Size:    info.Size(),
			ModTime: info.ModTime().UTC(),
			Dir:     item.IsDir(),
		})
	}

	// After this sort, "a.epub" comes before "b.txt". A child folder "sub" is one entry.
	// "sub/c.txt" is not in this slice. List does not open the child.
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name < entries[j].Name
	})

	return entries, nil
}

func (f *FS) Open(ctx context.Context, name string) (ReadAtCloser, error) {
	// A cancelled context stops here. os.OpenRoot is not called.
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// name "../secret" fails here before disk access.
	rel, err := cleanName(name)

	if err != nil {
		return nil, err
	}

	// An os.Root is a folder that no path or link opened through it can leave.
	// It is opened again for each call. A cloud mount that restarts becomes a new folder,
	// and an os.Root kept from before would still point at the old, dead one.
	root, err := os.OpenRoot(f.root)

	if err != nil {
		return nil, err
	}

	defer root.Close()

	// When "fav" is a link to "shelf", rel "fav/a.epub" gives resolved "shelf/a.epub".
	resolved, err := f.resolve(root, rel)

	if err != nil {
		return nil, err
	}

	info, err := root.Stat(filepath.FromSlash(resolved))

	if err != nil {
		return nil, err
	}

	if info.IsDir() {
		// name "sub" is a directory. Open returns an error and does not return a file.
		return nil, fmt.Errorf("path %q is a directory", name)
	}

	if info.Mode()&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice|fs.ModeCharDevice) != 0 {
		// Opening a pipe waits for another program to write to it, maybe forever.
		return nil, fmt.Errorf("path %q is not a regular file", name)
	}

	// FromSlash turns "shelf/a.epub" into `shelf\a.epub` on Windows. On Linux it changes nothing.
	file, err := root.Open(filepath.FromSlash(resolved))

	if err != nil {
		return nil, err
	}

	// file is the *os.File for that path. It is a ReadAtCloser. The caller closes it.
	return file, nil
}

// "shelf/../a.epub" becomes "a.epub". cleanName only looks at the text; os.Root checks links on disk.
func cleanName(rel string) (string, error) {
	if rel == "" || rel == "." {
		// "" and "." both become ".", the library folder itself.
		return ".", nil
	}

	if runtime.GOOS == "windows" && (strings.Contains(rel, `\`) || strings.Contains(rel, ":")) {
		// "C:secret" can name another drive. "a.epub:x" can name a hidden stream.
		// "sub\a.epub" uses a Windows folder separator. On Linux, "Dune: Part One.epub" and "a\b.epub" are ordinary names.
		return "", fmt.Errorf("path %q is not a source-relative path", rel)
	}

	// path.Clean("shelf/book.epub") stays "shelf/book.epub". path.Clean("foo/../../x") becomes "../x".
	cleaned := path.Clean(rel)

	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned) {
		// "../x" has the prefix "../", so it is rejected. "shelf/book.epub" continues.
		return "", fmt.Errorf("path %q escapes the source", rel)
	}

	// "shelf/book.epub" stays that; it is still a slash path.
	return cleaned, nil
}

// (*FS)(nil) is not called. The build fails here if *FS is missing a Source method.
var _ Source = (*FS)(nil)
