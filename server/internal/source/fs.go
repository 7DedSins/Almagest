package source

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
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
	// A cancelled context stops here. os.ReadDir is not called.
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// dir "" resolves to the root, for example "D:\library". dir "sub" resolves under that root.
	full, err := f.full(dir)

	if err != nil {
		return nil, err
	}

	listed, err := os.ReadDir(full)

	if err != nil {
		return nil, err
	}

	// entries starts empty. Children "b.txt" and "a.epub" are appended, then sorted below.
	entries := make([]Entry, 0, len(listed))

	for _, item := range listed {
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
	// A cancelled context stops here. os.Open is not called.
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// name "a.epub" becomes "D:\library\a.epub". name "../secret" fails in full.
	full, err := f.full(name)

	if err != nil {
		return nil, err
	}

	info, err := os.Stat(full)

	if err != nil {
		return nil, err
	}

	if info.IsDir() {
		// name "sub" is a directory. Open returns an error and does not return a file.
		return nil, fmt.Errorf("path %q is a directory", name)
	}

	file, err := os.Open(full)

	if err != nil {
		return nil, err
	}

	// file is the *os.File for that path. It is a ReadAtCloser. The caller closes it.
	return file, nil
}

func (f *FS) full(rel string) (string, error) {
	if rel == "" || rel == "." {
		// rel "" and rel "." are the root itself. The result is f.root, for example "D:\library".
		return f.root, nil
	}

	if strings.Contains(rel, `\`) || strings.Contains(rel, ":") {
		// rel `..\secret` or rel "C:secret" is rejected. A source path uses forward slashes.
		return "", fmt.Errorf("path %q is not a source-relative path", rel)
	}

	// path.Clean("shelf/book.epub") stays "shelf/book.epub". path.Clean("foo/../../x") becomes "../x".
	cleaned := path.Clean(rel)

	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned) {
		// "../x" has the prefix "../", so it is rejected. "shelf/book.epub" continues.
		return "", fmt.Errorf("path %q escapes the source", rel)
	}

	// "shelf/book.epub" under root "D:\library" becomes "D:\library\shelf\book.epub".
	full := filepath.Join(f.root, filepath.FromSlash(cleaned))

	if full != f.root && !strings.HasPrefix(full, f.root+string(os.PathSeparator)) {
		// A result such as "D:\secret" does not have the prefix "D:\library\".
		return "", fmt.Errorf("path %q escapes the source", rel)
	}

	return full, nil
}

// (*FS)(nil) is not called. The build fails here if *FS is missing a Source method.
var _ Source = (*FS)(nil)
