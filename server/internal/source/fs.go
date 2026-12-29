package source

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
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
	// kind is "" for a folder that may be on any storage. OnMount sets it.
	kind string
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

	// The folder is opened again at each call, as in List.
	root, err := os.OpenRoot(f.root)

	if err != nil {
		if os.IsNotExist(err) {
			// The folder disappeared after os.Stat.
			return ProbeResult{}, nil
		}

		return ProbeResult{}, err
	}

	defer root.Close()

	if err := f.checkMount(root); err != nil {
		return ProbeResult{}, err
	}

	folder, err := root.Open(".")

	if err != nil {
		return ProbeResult{}, err
	}

	defer folder.Close()

	for {
		if err := ctx.Err(); err != nil {
			return ProbeResult{}, err
		}

		// One name, such as "a.epub", is enough to tell that the folder has something in it.
		listed, err := folder.ReadDir(1)

		if err == io.EOF {
			return ProbeResult{Reachable: true, Empty: true}, nil
		}

		if err != nil {
			return ProbeResult{}, err
		}

		// If "a.epub" was deleted during ReadDir, try the next name.
		if len(listed) != 0 {
			return ProbeResult{Reachable: true}, nil
		}
	}
}

// listPage is the most entries in one page. A folder with 250 books gives pages of 100, 100 and 50.
// On Linux, ReadDir also reads the size of every file in the page, and a cancel must wait for that.
// On a slow mount, 1,000 at a time would be a long wait.
const listPage = 100

// List has a named result, err, so that the deferred function below can still change it.
func (f *FS) List(ctx context.Context, dir string, page func([]Entry) error) (err error) {
	// A cancelled context stops here. os.OpenRoot is not called.
	if err := ctx.Err(); err != nil {
		return err
	}

	// dir "" is the library folder. cleanName rejects name "../secret" before disk access.
	name, err := cleanName(dir)

	if err != nil {
		return err
	}

	// An os.Root is a folder that no path or link opened through it can leave.
	// It is opened again for each call. A cloud mount that restarts becomes a new folder,
	// and an os.Root kept from before would still point at the old, dead one.
	root, err := os.OpenRoot(f.root)

	if err != nil {
		return err
	}

	defer root.Close()

	if err := f.checkMount(root); err != nil {
		return err
	}

	// When "fav" is a link to "shelf", name "fav" gives resolved "shelf". Without links both are equal.
	resolved, err := f.resolve(root, name)

	if err != nil {
		return err
	}

	info, err := root.Stat(filepath.FromSlash(resolved))

	if err != nil {
		return err
	}

	if !info.IsDir() {
		return &PathError{Path: dir, Problem: "is not a directory"}
	}

	// FromSlash turns "shelf/a.epub" into `shelf\a.epub` on Windows. On Linux it changes nothing.
	folder, err := root.Open(filepath.FromSlash(resolved))

	if err != nil {
		return err
	}

	// This runs at every return below. An error from Close counts only when nothing failed before.
	defer func() {
		closeErr := folder.Close()

		if err == nil {
			err = closeErr
		}
	}()

	// parents is nil until the first linked folder needs it. linkEntry then fills it once,
	// through the pointer &parents, and the next links in this folder use the same list.
	var parents []string

	for {
		// This also catches a cancel during the last page, because the loop always comes back here once more.
		if err := ctx.Err(); err != nil {
			return err
		}

		// ReadDir(100) gives at most 100 names, and io.EOF when none are left. A single file that is deleted
		// at this moment is left out. A folder that is deleted gives an error.
		listed, err := folder.ReadDir(listPage)

		if err == io.EOF {
			return nil
		}

		// An error can come with some names. They are not handed over: a broken list must not look like a short folder.
		if err != nil {
			return err
		}

		// All 100 files were deleted at this moment, so none is left to hand over. There may be more after them.
		if len(listed) == 0 {
			continue
		}

		// entries starts empty with room for this page. It is a new slice each time, because the receiver may keep it.
		entries := make([]Entry, 0, len(listed))

		for _, item := range listed {
			// Following a link needs more requests to a slow mount. Check before that work.
			if err := ctx.Err(); err != nil {
				return err
			}

			if item.Type()&linkModes != 0 {
				// A link shows the size, date and kind of its target. A bad link gets Err and stays in the list.
				entries = append(entries, f.linkEntry(root, name, resolved, item.Name(), &parents))
				continue
			}

			// ReadDir already read the size and the date. Info only hands them over.
			info, err := item.Info()

			if err != nil {
				return err
			}

			// Name is the base name "a.epub". ModTime is UTC. Dir is false for that file.
			entries = append(entries, Entry{
				Name:    item.Name(),
				Size:    info.Size(),
				ModTime: info.ModTime().UTC(),
				Dir:     item.IsDir(),
				Tag:     fileTag(info),
			})
		}

		if err := page(entries); err != nil {
			return err
		}
	}
}

func (f *FS) Open(ctx context.Context, name string) (File, error) {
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

	if err := f.checkMount(root); err != nil {
		return nil, err
	}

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
		return nil, &PathError{Path: name, Problem: "is a directory"}
	}

	if info.Mode()&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice|fs.ModeCharDevice) != 0 {
		// Opening a pipe waits for another program to write to it, maybe forever.
		return nil, &PathError{Path: name, Problem: "is not a regular file"}
	}

	// FromSlash turns "shelf/a.epub" into `shelf\a.epub` on Windows. On Linux it changes nothing.
	file, err := root.Open(filepath.FromSlash(resolved))

	if err != nil {
		return nil, err
	}

	// Stat on the open file, not on its path. The path can already belong to a newer file.
	info, err = file.Stat()

	if err != nil {
		file.Close()
		return nil, err
	}

	if info.IsDir() {
		file.Close()
		return nil, &PathError{Path: name, Problem: "is a directory"}
	}

	// The caller closes the file. The same ctx applies to every read.
	return &fsFile{ctx: ctx, file: file, size: info.Size(), tag: fileTag(info)}, nil
}

// fsFile is an open file together with the ctx that can end its reading.
type fsFile struct {
	ctx  context.Context
	file *os.File
	size int64
	tag  string
}

func (f *fsFile) Close() error {
	return f.file.Close()
}

func (f *fsFile) Size() int64 {
	return f.size
}

func (f *fsFile) Tag() string {
	return f.tag
}

// readPiece is 1 MiB: 1 << 20 is 1,048,576 bytes. A read of 3 MiB is made in three pieces.
const readPiece = 1 << 20

// ReadAt checks ctx before each piece, so a long read ends soon after ctx is cancelled.
// One piece that hangs inside a dead mount cannot be stopped from here. A later step guards against that.
func (f *fsFile) ReadAt(p []byte, off int64) (int, error) {
	// total is the number of bytes read across all pieces, starting at zero.
	total := 0

	for {
		if err := f.ctx.Err(); err != nil {
			return total, err
		}

		// The next piece is at most 1 MiB. For an empty buffer it has length zero.
		end := total + min(readPiece, len(p)-total)
		n, err := f.file.ReadAt(p[total:end], off+int64(total))
		total += n

		if err != nil || total == len(p) {
			return total, err
		}
	}
}

// fileTag gives a folder "" and a file a tag like "5-1798479915000000000".
func fileTag(info fs.FileInfo) string {
	if info.IsDir() {
		return ""
	}

	// 5 is the byte count, and 1798479915000000000 is the modification time in Unix nanoseconds.
	return fmt.Sprintf("%d-%d", info.Size(), info.ModTime().UnixNano())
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
		return "", &PathError{Path: rel, Problem: "is not a source-relative path"}
	}

	// path.Clean("shelf/book.epub") stays "shelf/book.epub". path.Clean("foo/../../x") becomes "../x".
	cleaned := path.Clean(rel)

	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned) {
		// "../x" has the prefix "../", so it is rejected. "shelf/book.epub" continues.
		return "", &PathError{Path: rel, Problem: "escapes the source"}
	}

	// "shelf/book.epub" stays that; it is still a slash path.
	return cleaned, nil
}

// (*FS)(nil) is not called. The build fails here if *FS is missing a Source method.
var _ Source = (*FS)(nil)
