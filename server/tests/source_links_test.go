package tests

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/source"
)

func folderLink(t *testing.T, link, target string) {
	t.Helper()

	if runtime.GOOS == "windows" {
		if output, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("make junction %q: %v\n%s", link, err, output)
		}

		return
	}

	symbolicLink(t, link, target)
}

func symbolicLink(t *testing.T, link, target string) {
	t.Helper()

	if err := os.Symlink(target, link); err != nil {
		t.Skipf("system refused to create symbolic link %q: %v", link, err)
	}
}

func linkBook(t *testing.T, file, content string) fs.FileInfo {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	stamp := time.Date(2020, 2, 3, 4, 5, 6, 0, time.UTC)

	if err := os.Chtimes(file, stamp, stamp); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(file)

	if err != nil {
		t.Fatal(err)
	}

	return info
}

func linkLibrary(t *testing.T, root string) *source.FS {
	t.Helper()
	lib, err := source.NewFS("books", root, source.ProfileLocal)

	if err != nil {
		t.Fatal(err)
	}

	return lib
}

func linkEntries(t *testing.T, lib *source.FS, dir string) []source.Entry {
	t.Helper()
	entries, err := source.ListAll(t.Context(), lib, dir)

	if err != nil {
		t.Fatalf("List(%q): %v", dir, err)
	}

	return entries
}

func linkEntry(t *testing.T, entries []source.Entry, name string) source.Entry {
	t.Helper()

	for _, entry := range entries {
		if entry.Name == name {
			return entry
		}
	}

	t.Fatalf("missing entry %q in %+v", name, entries)
	return source.Entry{}
}

func checkLinkError(t *testing.T, entry source.Entry, want error) {
	t.Helper()

	if !errors.Is(entry.Err, want) || entry.Dir || entry.Size != 0 || !entry.ModTime.IsZero() {
		t.Errorf("entry %+v, want %v and zero metadata", entry, want)
	}
}

func checkLinkOpenError(t *testing.T, lib *source.FS, name string, want error) error {
	t.Helper()
	file, err := lib.Open(t.Context(), name)

	if file != nil {
		_ = file.Close()
	}

	if !errors.Is(err, want) || file != nil {
		t.Errorf("Open(%q) = %v, %v, want nil and %v", name, file, err, want)
	}

	return err
}

func checkLinkBook(t *testing.T, lib *source.FS, entry source.Entry, name, content string, target fs.FileInfo) {
	t.Helper()

	if entry.Err != nil || entry.Dir || entry.Size != int64(len(content)) ||
		!entry.ModTime.Equal(target.ModTime()) || entry.ModTime.Location() != time.UTC {
		t.Errorf("entry %+v, want file with size %d and time %v UTC", entry, len(content), target.ModTime())
	}

	file, err := lib.Open(t.Context(), name)

	if err != nil {
		t.Fatalf("Open(%q): %v", name, err)
	}

	defer file.Close()
	buf := make([]byte, len(content))

	if n, err := file.ReadAt(buf, 0); err != nil || n != len(buf) || string(buf) != content {
		t.Errorf("ReadAt(%q) = %d, %q, %v, want %q", name, n, buf, err, content)
	}
}

func checkLinkFolder(t *testing.T, entry source.Entry, target string) {
	t.Helper()
	info, err := os.Stat(target)

	if err != nil {
		t.Fatal(err)
	}

	if entry.Err != nil || !entry.Dir || entry.Size != info.Size() ||
		!entry.ModTime.Equal(info.ModTime()) || entry.ModTime.Location() != time.UTC {
		t.Errorf("entry %+v, want metadata of folder %q", entry, target)
	}
}

func walkLinkedFolders(t *testing.T, lib *source.FS) {
	t.Helper()
	pending := []string{"."}

	for count := 0; len(pending) > 0; count++ {
		if count == 200 {
			t.Fatal("walk did not finish within 200 folders")
		}

		dir := pending[0]
		pending = pending[1:]

		for _, entry := range linkEntries(t, lib, dir) {
			if entry.Dir && entry.Err == nil {
				pending = append(pending, path.Join(dir, entry.Name))
			}
		}
	}
}

func TestSourceAbsoluteFolderLinks(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "library")
	outside := filepath.Join(parent, "private")
	prefix := filepath.Join(parent, "library-secret")
	shelf := filepath.Join(root, "shelf")
	book := linkBook(t, filepath.Join(root, "book.epub"), "plain book")
	shelfBook := linkBook(t, filepath.Join(shelf, "inside.epub"), "shelf book")
	linkBook(t, filepath.Join(outside, "secret.txt"), "secret")
	linkBook(t, filepath.Join(outside, "deep", "secret.txt"), "deep secret")
	linkBook(t, filepath.Join(prefix, "secret.txt"), "prefix secret")
	folderLink(t, filepath.Join(root, "out"), outside)
	folderLink(t, filepath.Join(root, "prefix"), prefix)
	folderLink(t, filepath.Join(root, "inside"), shelf)
	folderLink(t, filepath.Join(root, "broken"), filepath.Join(root, "missing"))
	folderLink(t, filepath.Join(root, "one"), filepath.Join(root, "two"))
	folderLink(t, filepath.Join(root, "two"), filepath.Join(root, "one"))
	lib := linkLibrary(t, root)
	entries := linkEntries(t, lib, ".")

	for name, want := range map[string]error{
		"out": source.ErrLinkOutside, "prefix": source.ErrLinkOutside,
		"broken": fs.ErrNotExist, "one": source.ErrLinkLoop, "two": source.ErrLinkLoop,
	} {
		entry := linkEntry(t, entries, name)
		checkLinkError(t, entry, want)

		if entry.Err != nil && (strings.Contains(entry.Err.Error(), outside) ||
			strings.Contains(entry.Err.Error(), prefix)) {
			t.Errorf("entry %q exposes the outside path: %v", name, entry.Err)
		}
	}

	for _, name := range []string{"out", "out/deep", "prefix"} {
		_, err := source.ListAll(t.Context(), lib, name)

		if !errors.Is(err, source.ErrLinkOutside) {
			t.Errorf("List(%q) = %v, want ErrLinkOutside", name, err)
		}

		if err != nil && (strings.Contains(err.Error(), outside) || strings.Contains(err.Error(), prefix)) {
			t.Errorf("List(%q) exposes the outside path: %v", name, err)
		}
	}

	err := checkLinkOpenError(t, lib, "out/secret.txt", source.ErrLinkOutside)

	if err != nil && strings.Contains(err.Error(), outside) {
		t.Errorf("Open exposes the outside path: %v", err)
	}

	checkLinkOpenError(t, lib, "broken/book.epub", fs.ErrNotExist)
	checkLinkOpenError(t, lib, "one/book.epub", source.ErrLinkLoop)
	checkLinkOpenError(t, lib, "two/book.epub", source.ErrLinkLoop)
	checkLinkBook(t, lib, linkEntry(t, entries, "book.epub"), "book.epub", "plain book", book)
	checkLinkFolder(t, linkEntry(t, entries, "inside"), shelf)

	if tag := linkEntry(t, entries, "inside").Tag; tag != "" {
		t.Errorf("folder link tag = %q, want an empty tag", tag)
	}

	inside := linkEntries(t, lib, "inside")
	checkLinkBook(t, lib, linkEntry(t, inside, "inside.epub"), "inside/inside.epub", "shelf book", shelfBook)
}

func TestSourceLinkedFolderWalk(t *testing.T) {
	root := t.TempDir()
	book := linkBook(t, filepath.Join(root, "shelf", "a.epub"), "shelf book")
	linkBook(t, filepath.Join(root, "a", "a.epub"), "a book")
	linkBook(t, filepath.Join(root, "b", "b.epub"), "b book")
	linkBook(t, filepath.Join(root, "x", "y", "y.epub"), "y book")
	shelf := filepath.Join(root, "shelf")
	folderLink(t, filepath.Join(shelf, "again"), shelf)
	folderLink(t, filepath.Join(shelf, "up"), root)
	folderLink(t, filepath.Join(root, "a", "toB"), filepath.Join(root, "b"))
	folderLink(t, filepath.Join(root, "b", "toA"), filepath.Join(root, "a"))
	folderLink(t, filepath.Join(root, "x", "y", "toX"), filepath.Join(root, "x"))
	folderLink(t, filepath.Join(root, "aliasY"), filepath.Join(root, "x", "y"))
	folderLink(t, filepath.Join(root, "first"), shelf)
	folderLink(t, filepath.Join(root, "second"), shelf)
	lib := linkLibrary(t, root)
	entries := linkEntries(t, lib, "shelf")
	checkLinkError(t, linkEntry(t, entries, "again"), source.ErrLinkLoop)
	checkLinkError(t, linkEntry(t, entries, "up"), source.ErrLinkLoop)
	checkLinkBook(t, lib, linkEntry(t, entries, "a.epub"), "shelf/again/a.epub", "shelf book", book)
	checkLinkError(t, linkEntry(t, linkEntries(t, lib, "a/toB"), "toA"), source.ErrLinkLoop)
	checkLinkError(t, linkEntry(t, linkEntries(t, lib, "x/y"), "toX"), source.ErrLinkLoop)
	checkLinkError(t, linkEntry(t, linkEntries(t, lib, "aliasY"), "toX"), source.ErrLinkLoop)
	entries = linkEntries(t, lib, ".")
	checkLinkFolder(t, linkEntry(t, entries, "first"), shelf)
	checkLinkFolder(t, linkEntry(t, entries, "second"), shelf)
	walkLinkedFolders(t, lib)
}

func TestSourceLinkedLibraryRoot(t *testing.T) {
	parent := t.TempDir()
	actualRoot := filepath.Join(parent, "real")
	root := filepath.Join(parent, "library")
	book := linkBook(t, filepath.Join(actualRoot, "book.epub"), "root book")
	shelf := filepath.Join(actualRoot, "shelf")
	shelfBook := linkBook(t, filepath.Join(shelf, "book.epub"), "shelf book")
	folderLink(t, root, actualRoot)
	folderLink(t, filepath.Join(actualRoot, "viaAlias"), filepath.Join(root, "shelf"))
	folderLink(t, filepath.Join(actualRoot, "viaReal"), shelf)
	lib := linkLibrary(t, root)
	entries := linkEntries(t, lib, ".")
	checkLinkBook(t, lib, linkEntry(t, entries, "book.epub"), "book.epub", "root book", book)

	for _, name := range []string{"viaAlias", "viaReal"} {
		checkLinkFolder(t, linkEntry(t, entries, name), shelf)
		checkLinkBook(t, lib, linkEntry(t, linkEntries(t, lib, name), "book.epub"), name+"/book.epub", "shelf book", shelfBook)
	}
}

func TestSourceLinkFromDriveRoot(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.VolumeName(tmp) + string(os.PathSeparator)
	dir := filepath.Join(tmp, "from")
	target := filepath.Join(tmp, "to")
	book := linkBook(t, filepath.Join(target, "book.epub"), "drive book")

	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	folderLink(t, filepath.Join(dir, "across"), target)
	rel, err := filepath.Rel(root, dir)

	if err != nil {
		t.Fatal(err)
	}

	rel = filepath.ToSlash(rel)
	lib := linkLibrary(t, root)
	checkLinkFolder(t, linkEntry(t, linkEntries(t, lib, rel), "across"), target)
	across := rel + "/across"
	checkLinkBook(t, lib, linkEntry(t, linkEntries(t, lib, across), "book.epub"), across+"/book.epub", "drive book", book)
}

func TestSourceSymbolicFileLinks(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "library")
	file := filepath.Join(root, "book.epub")
	secret := filepath.Join(parent, "secret.txt")
	book := linkBook(t, file, "target book")
	linkBook(t, secret, "secret")
	symbolicLink(t, filepath.Join(root, "relative"), "book.epub")
	symbolicLink(t, filepath.Join(root, "absolute"), file)
	symbolicLink(t, filepath.Join(root, "relativeOut"), filepath.FromSlash("../secret.txt"))
	symbolicLink(t, filepath.Join(root, "absoluteOut"), secret)
	symbolicLink(t, filepath.Join(root, "through"), "relativeOut")
	symbolicLink(t, filepath.Join(root, "broken"), "missing.epub")
	symbolicLink(t, filepath.Join(root, "one"), "two")
	symbolicLink(t, filepath.Join(root, "two"), "one")
	lib := linkLibrary(t, root)
	entries := linkEntries(t, lib, ".")

	if tag := linkEntry(t, entries, "relative").Tag; tag == "" {
		t.Error("file link has an empty tag")
	}

	for _, name := range []string{"book.epub", "relative", "absolute"} {
		checkLinkBook(t, lib, linkEntry(t, entries, name), name, "target book", book)
	}

	for name, want := range map[string]error{
		"relativeOut": source.ErrLinkOutside, "absoluteOut": source.ErrLinkOutside,
		"through": source.ErrLinkOutside, "broken": fs.ErrNotExist,
		"one": source.ErrLinkLoop, "two": source.ErrLinkLoop,
	} {
		checkLinkError(t, linkEntry(t, entries, name), want)
		checkLinkOpenError(t, lib, name, want)
	}
}

func TestSourceRelativeFolderLinks(t *testing.T) {
	root := filepath.Join(t.TempDir(), "library")
	shelf := filepath.Join(root, "shelf")
	book := linkBook(t, filepath.Join(shelf, "book.epub"), "shelf book")
	deep := filepath.Join(root, "x", "y")
	linkBook(t, filepath.Join(deep, "book.epub"), "deep book")
	symbolicLink(t, filepath.Join(root, "returns"), filepath.FromSlash("../library/shelf"))
	symbolicLink(t, filepath.Join(deep, "l"), filepath.FromSlash("../../shelf"))
	lib := linkLibrary(t, root)
	checkLinkError(t, linkEntry(t, linkEntries(t, lib, "."), "returns"), source.ErrLinkOutside)
	checkLinkOpenError(t, lib, "returns/book.epub", source.ErrLinkOutside)
	checkLinkFolder(t, linkEntry(t, linkEntries(t, lib, "x/y"), "l"), shelf)
	entries := linkEntries(t, lib, "x/y/l")
	checkLinkBook(t, lib, linkEntry(t, entries, "book.epub"), "x/y/l/book.epub", "shelf book", book)
}

func TestSourceLinkLimit(t *testing.T) {
	root := t.TempDir()
	book := linkBook(t, filepath.Join(root, "book.epub"), "target book")
	target := "book.epub"

	for _, name := range []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine"} {
		symbolicLink(t, filepath.Join(root, name), target)
		target = name
	}

	lib := linkLibrary(t, root)
	entries := linkEntries(t, lib, ".")
	checkLinkBook(t, lib, linkEntry(t, entries, "eight"), "eight", "target book", book)
	checkLinkError(t, linkEntry(t, entries, "nine"), source.ErrLinkLoop)
	checkLinkOpenError(t, lib, "nine", source.ErrLinkLoop)
}
