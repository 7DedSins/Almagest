package source

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// A symbolic link has ModeSymlink. A Windows junction (a folder link) has ModeIrregular.
// An ordinary OneDrive file also has ModeIrregular, so this only marks possible links.
const linkModes = fs.ModeSymlink | fs.ModeIrregular

// A ninth link gives ErrLinkLoop. The limit is 8, as in os.Root, since a loop never ends by itself.
const maxLinks = 8

// "fav/a.epub" gives "shelf/a.epub" when "fav" points to "shelf".
// os.Root refuses every link written as a full path, even one to a folder in the library.
// We resolve those links here and still open the result through os.Root, which keeps it inside.
// An outside link called "out" gives path "out" in the error. The outside target stays private
// because people may see the error text.
func (f *FS) resolve(root *os.Root, name string) (string, error) {
	// current is the path checked so far: ".", then "shelf", then "shelf/a.epub".
	current := "."
	// todo is the parts still to check: "fav" and "a.epub". Reading the link puts "shelf" in place of "fav".
	todo := strings.Split(name, "/")
	// links counts the links followed. It is 1 after "fav".
	links := 0

	for len(todo) > 0 {
		part := todo[0]
		todo = todo[1:]

		switch part {
		case "", ".":
			continue
		case "..":
			if current == "." {
				return "", fmt.Errorf("path %q: %w", name, ErrLinkOutside)
			}

			// "shelf/.." becomes ".". The parts in current have already been checked.
			current = path.Dir(current)
			continue
		}

		next := path.Join(current, part)
		native := filepath.FromSlash(next)
		info, err := root.Lstat(native)

		if err != nil {
			return "", fmt.Errorf("path %q: %w", name, err)
		}

		if info.Mode()&linkModes == 0 {
			current = next
			continue
		}

		target, err := root.Readlink(native)

		if err != nil {
			// An ordinary OneDrive file can have ModeIrregular. Readlink fails for it.
			if info.Mode()&fs.ModeSymlink == 0 {
				current = next
				continue
			}

			return "", fmt.Errorf("path %q: %w", name, err)
		}

		links++

		if links > maxLinks {
			return "", fmt.Errorf("path %q: %w", name, ErrLinkLoop)
		}

		if filepath.IsAbs(target) {
			target, err = f.relativeTarget(target)

			if err != nil {
				return "", fmt.Errorf("path %q: %w", name, err)
			}

			current = "."
		} else if runtime.GOOS == "windows" && (strings.HasPrefix(filepath.ToSlash(target), "/") || filepath.VolumeName(target) != "") {
			// "\shelf" and "D:shelf" depend on a drive or its working directory.
			return "", fmt.Errorf("path %q: %w", name, ErrLinkOutside)
		}

		// A relative "shelf" goes before "a.epub". It starts in the link's folder.
		todo = append(strings.Split(filepath.ToSlash(target), "/"), todo...)
	}

	return current, nil
}

// "/mnt/books/shelf" gives "shelf" when "/library" points to "/mnt/books".
// A full target can use the library path or the path that it points to.
func (f *FS) relativeTarget(target string) (string, error) {
	rel, ok := insideRoot(f.root, target)

	if ok {
		return rel, nil
	}

	// A junction "library" can point to "books". Readlink reads junctions too.
	for _, read := range []func(string) (string, error){filepath.EvalSymlinks, os.Readlink} {
		rootPath, err := read(f.root)

		if err != nil {
			continue
		}

		if rel, ok := insideRoot(rootPath, target); ok {
			return rel, nil
		}
	}

	return "", ErrLinkOutside
}

// "/library" and "/library/shelf" give "shelf". That path stays inside the library.
// "/library-secret" gives "../library-secret", so it goes outside.
func insideRoot(root, target string) (string, bool) {
	rel, err := filepath.Rel(root, target)
	rel = filepath.ToSlash(rel)
	return rel, err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// "shelf/again" points back to "shelf". Checking the parents keeps a scan from visiting
// "again/again/again" forever.
func (f *FS) linkParents(root *os.Root, name, resolved string) []string {
	parents := []string{resolved}

	// For "a/toB", the walk also visited the resolved forms of "a" and ".".
	for name != "." {
		name = path.Dir(name)
		parent, err := f.resolve(root, name)

		if err == nil {
			parents = append(parents, parent)
		}
	}

	// When "aliasY" points to "x/y", "x" is also a parent.
	for resolved != "." {
		resolved = path.Dir(resolved)
		parents = append(parents, resolved)
	}

	return parents
}

// "Shelf" and "shelf" are one folder on Windows. EqualFold matches both spellings.
func isLinkParent(target string, parents []string) bool {
	for _, parent := range parents {
		if target == parent || (runtime.GOOS == "windows" && strings.EqualFold(target, parent)) {
			return true
		}
	}

	return false
}

// "fav" that points to "shelf" gives an entry named "fav" with Dir true. When "shelf" is missing,
// the entry has Err set instead. There is no error result, so one bad link cannot stop List.
func (f *FS) linkEntry(root *os.Root, dir, resolved, name string, parents *[]string) Entry {
	child := path.Join(dir, name)
	target, err := f.resolve(root, child)

	if err != nil {
		return Entry{Name: name, Err: err}
	}

	info, err := root.Stat(filepath.FromSlash(target))

	if err != nil {
		return Entry{Name: name, Err: fmt.Errorf("path %q: %w", child, err)}
	}

	if info.IsDir() {
		if *parents == nil {
			*parents = f.linkParents(root, dir, resolved)
		}

		if isLinkParent(target, *parents) {
			return Entry{Name: name, Err: fmt.Errorf("path %q: %w", child, ErrLinkLoop)}
		}
	}

	return Entry{
		Name:    name,
		Size:    info.Size(),
		ModTime: info.ModTime().UTC(),
		Dir:     info.IsDir(),
		Tag:     fileTag(info),
	}
}
