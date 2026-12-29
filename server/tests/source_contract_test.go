package tests

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/source"
)

// sourceCase is one new, empty library of the driver under test. write creates or replaces a file, and mkdir makes a folder.
// many is a number of files that does not fit in one page of this driver.
type sourceCase struct {
	src   source.Source
	write func(path, content string, modTime time.Time)
	mkdir func(path string)
	many  int
}

// A fixed time on a whole second can be stored by the folder driver without rounding.
var sourceStamp = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

// TestSourceContract runs the same tests for every driver. A new driver, such as WebDAV, adds its own few lines here.
func TestSourceContract(t *testing.T) {
	for _, profile := range []string{source.ProfileLocal, source.ProfileSlow} {
		t.Run(profile, func(t *testing.T) {
			checkSourceContract(t, func(t *testing.T) sourceCase {
				return newFolderSourceCase(t, profile)
			})
		})
	}

	t.Run("memory", func(t *testing.T) {
		checkSourceContract(t, newMemorySourceCase)
	})

	t.Run("slow gate around folder", func(t *testing.T) {
		checkSourceContract(t, func(t *testing.T) sourceCase {
			c := newFolderSourceCase(t, source.ProfileSlow)
			door, err := mountio.NewDoor(mountio.LimitsFor(source.ProfileSlow))

			if err != nil {
				t.Fatalf("NewDoor(slow) error = %v, want nil", err)
			}

			c.src = door.Source(c.src)
			return c
		})
	})

	t.Run("slow gate around memory", func(t *testing.T) {
		checkSourceContract(t, func(t *testing.T) sourceCase {
			c := newMemorySourceCase(t)
			door, err := mountio.NewDoor(mountio.LimitsFor(source.ProfileSlow))

			if err != nil {
				t.Fatalf("NewDoor(slow) error = %v, want nil", err)
			}

			c.src = door.Source(c.src)
			return c
		})
	})
}

func newFolderSourceCase(t *testing.T, profile string) sourceCase {
	root := t.TempDir()
	src, err := source.NewFS("books", root, profile)

	if err != nil {
		t.Fatal(err)
	}

	mkdir := func(name string) {
		t.Helper()

		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(name)), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	return sourceCase{
		src:   src,
		mkdir: mkdir,
		// 250 files need three pages, because the folder driver gives 100 at a time.
		many: 250,
		write: func(name, content string, modTime time.Time) {
			t.Helper()
			file := filepath.Join(root, filepath.FromSlash(name))
			mkdir(path.Dir(name))

			if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}

			if err := os.Chtimes(file, modTime, modTime); err != nil {
				t.Fatal(err)
			}
		},
	}
}

// checkSourceContract holds the rules written above source.Source. Nothing in it may depend on one driver.
func checkSourceContract(t *testing.T, newCase func(t *testing.T) sourceCase) {
	t.Run("pages", func(t *testing.T) {
		c := newCase(t)
		want := populateSourceShelf(c)
		c.write("shelf/sub/inside", "nested", sourceStamp)
		want = append(want, "sub")

		// Each name starts with a count of zero and must appear exactly once.
		seen := make(map[string]int)
		var pages int
		var first []source.Entry
		err := c.src.List(t.Context(), "shelf", func(page []source.Entry) error {
			pages++

			if len(page) == 0 {
				t.Fatal("List handed over an empty page")
			}

			for _, entry := range page {
				seen[entry.Name]++

				if entry.Err != nil {
					t.Errorf("%q has error %v", entry.Name, entry.Err)
				}

				if entry.Name == "sub" {
					if !entry.Dir || entry.Tag != "" {
						t.Errorf("sub = %+v, want a directory with an empty tag", entry)
					}

					continue
				}

				if entry.Dir || entry.Size != int64(len(entry.Name)) || entry.Tag == "" {
					t.Errorf("file entry = %+v, want size %d and a non-empty tag", entry, len(entry.Name))
				}
			}

			if pages == 1 {
				first = page
				// No real child is called "changed by receiver". The first page belongs to this test.
				first[0].Name = "changed by receiver"
			}

			return nil
		})

		if err != nil || pages < 2 {
			t.Fatalf("List gave %d pages and error %v, want multiple pages and no error", pages, err)
		}

		if first[0].Name != "changed by receiver" {
			t.Error("a later page overwrote the first page")
		}

		if len(seen) != len(want) {
			t.Errorf("List gave %d distinct names, want %d", len(seen), len(want))
		}

		for _, name := range want {
			if seen[name] != 1 {
				t.Errorf("List gave %q %d times, want once", name, seen[name])
			}
		}

		entries, err := source.ListAll(t.Context(), c.src, "shelf")

		if err != nil {
			t.Fatal(err)
		}

		slices.Sort(want)

		if len(entries) != len(want) {
			t.Fatalf("ListAll gave %d entries, want %d", len(entries), len(want))
		}

		for i, entry := range entries {
			if entry.Name != want[i] {
				t.Fatalf("ListAll entry %d = %q, want %q", i, entry.Name, want[i])
			}
		}
	})

	t.Run("empty folder", func(t *testing.T) {
		c := newCase(t)
		c.mkdir("empty")

		if err := c.src.List(t.Context(), "empty", noSourcePage(t)); err != nil {
			t.Fatal(err)
		}

		if entries, err := source.ListAll(t.Context(), c.src, "empty"); err != nil || entries == nil || len(entries) != 0 {
			t.Fatalf("ListAll(empty) = %#v, %v, want a non-nil empty slice and no error", entries, err)
		}
	})

	t.Run("missing folder", func(t *testing.T) {
		c := newCase(t)
		ctx := t.Context()
		c.write("shelf/book", "book", sourceStamp)

		if err := c.src.List(ctx, "missing", noSourcePage(t)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("List(missing) = %v, want fs.ErrNotExist", err)
		}

		if entries, err := source.ListAll(ctx, c.src, "missing"); entries != nil || !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("ListAll(missing) = %#v, %v, want nil and fs.ErrNotExist", entries, err)
		}

		if file, err := c.src.Open(ctx, "shelf/missing"); !errors.Is(err, fs.ErrNotExist) {
			if file != nil {
				file.Close()
			}

			t.Errorf("Open(shelf/missing) = %v, want fs.ErrNotExist", err)
		}

		if err := c.src.List(ctx, "shelf/book", noSourcePage(t)); err == nil {
			t.Error("List accepted a file")
		}

		if file, err := c.src.Open(ctx, "shelf"); err == nil {
			file.Close()
			t.Error("Open accepted a folder")
		}
	})

	t.Run("receiver error", func(t *testing.T) {
		c := newCase(t)
		populateSourceShelf(c)
		stop := errors.New("receiver stopped")
		pages := 0
		err := c.src.List(t.Context(), "shelf", func([]source.Entry) error {
			pages++
			return stop
		})

		if !errors.Is(err, stop) || pages != 1 {
			t.Fatalf("List gave %d pages and error %v, want one page and the receiver error", pages, err)
		}
	})

	t.Run("cancel", func(t *testing.T) {
		c := newCase(t)
		populateSourceShelf(c)
		c.write("small/book", "book", sourceStamp)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		if err := c.src.List(ctx, "shelf", noSourcePage(t)); !errors.Is(err, context.Canceled) {
			t.Errorf("List with a cancelled context = %v, want context.Canceled", err)
		}

		if entries, err := source.ListAll(ctx, c.src, "shelf"); entries != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("ListAll with a cancelled context = %#v, %v, want nil and context.Canceled", entries, err)
		}

		// "shelf" needs multiple pages. "small" has one file and can only give one page.
		for _, dir := range []string{"shelf", "small"} {
			ctx, cancel := context.WithCancel(t.Context())
			pages := 0
			err := c.src.List(ctx, dir, func([]source.Entry) error {
				pages++
				cancel()
				return nil
			})

			cancel()

			if !errors.Is(err, context.Canceled) || pages != 1 {
				t.Errorf("List(%q) gave %d pages and error %v, want one page and context.Canceled", dir, pages, err)
			}
		}
	})

	t.Run("tag", func(t *testing.T) {
		c := newCase(t)
		c.write("book", "abc", sourceStamp)
		first := listedSourceBook(t, c.src).Tag

		if got := listedSourceBook(t, c.src).Tag; got != first {
			t.Errorf("unchanged tag = %q, want %q", got, first)
		}

		c.write("book", "abcd", sourceStamp)
		larger := listedSourceBook(t, c.src).Tag

		if larger == first {
			t.Errorf("changing size kept tag %q", larger)
		}

		c.write("book", "abcd", sourceStamp.Add(2*time.Second))

		if got := listedSourceBook(t, c.src).Tag; got == larger {
			t.Errorf("changing modification time kept tag %q", got)
		}
	})

	t.Run("open", func(t *testing.T) {
		c := newCase(t)
		c.write("book", "abc", sourceStamp)
		listed := listedSourceBook(t, c.src)
		file := openSourceBook(t, t.Context(), c.src)

		if file.Size() != listed.Size || file.Tag() != listed.Tag {
			t.Errorf("open size and tag = %d, %q, want %d, %q", file.Size(), file.Tag(), listed.Size, listed.Tag)
		}

		if err := file.Close(); err != nil {
			t.Fatal(err)
		}

		c.write("book", "xyz", sourceStamp.Add(2*time.Second))
		replacement := openSourceBook(t, t.Context(), c.src)
		defer replacement.Close()

		if replacement.Tag() == listed.Tag || replacement.Tag() == "" {
			t.Errorf("replacement tag = %q, want a non-empty tag different from %q", replacement.Tag(), listed.Tag)
		}
	})

	t.Run("read", func(t *testing.T) {
		c := newCase(t)
		const content = "abcdef"
		c.write("book", content, sourceStamp)
		file := openSourceBook(t, t.Context(), c.src)
		defer file.Close()

		// size is the buffer length. want contains only the bytes that should be read.
		for _, read := range []struct {
			name   string
			offset int64
			size   int
			want   string
		}{
			{"whole file", 0, 6, content},
			{"middle", 2, 2, "cd"},
			{"up to end", 4, 2, "ef"},
			{"over end", 4, 4, "ef"},
			{"past end", 7, 2, ""},
		} {
			t.Run(read.name, func(t *testing.T) {
				buf := make([]byte, read.size)
				n, err := file.ReadAt(buf, read.offset)
				// A short read requires EOF. A full read may give EOF only at the end.
				wantEOF := len(read.want) < read.size
				allowEOF := read.offset+int64(read.size) == int64(len(content))

				if n != len(read.want) || string(buf[:len(read.want)]) != read.want ||
					(wantEOF && !errors.Is(err, io.EOF)) ||
					(!wantEOF && err != nil && !(allowEOF && errors.Is(err, io.EOF))) {
					t.Errorf("ReadAt(%d) = %q, %d, %v, want %q", read.offset, buf, n, err, read.want)
				}
			})
		}

		if _, err := file.ReadAt(make([]byte, 1), -1); err == nil {
			t.Error("ReadAt accepted a negative offset")
		}

		if got, err := io.ReadAll(io.NewSectionReader(file, 0, file.Size())); err != nil || string(got) != content {
			t.Errorf("ReadAll = %q, %v, want %q and no error", got, err, content)
		}
	})

	t.Run("cancel read", func(t *testing.T) {
		c := newCase(t)
		c.write("book", "abc", sourceStamp)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		file := openSourceBook(t, ctx, c.src)
		other := openSourceBook(t, t.Context(), c.src)
		defer other.Close()
		cancel()
		buf := make([]byte, 1)

		if n, err := file.ReadAt(buf, 0); n != 0 || !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled ReadAt = %d, %v, want 0 and context.Canceled", n, err)
		}

		if err := file.Close(); err != nil {
			t.Errorf("Close after cancelling = %v", err)
		}

		if n, err := other.ReadAt(buf, 0); n != 1 || err != nil || buf[0] != 'a' {
			t.Errorf("other ReadAt = %q, %d, %v, want one byte 'a' and no error", buf, n, err)
		}
	})

	t.Run("outside", func(t *testing.T) {
		t.Run("list", func(t *testing.T) {
			c := newCase(t)
			// The folder "secret" would give a page if List stripped the outside path prefix.
			c.write("secret/book", "book", sourceStamp)

			for _, name := range []string{"../secret", "/secret"} {
				if err := c.src.List(t.Context(), name, noSourcePage(t)); err == nil {
					t.Errorf("List accepted %q", name)
				}
			}
		})

		t.Run("open", func(t *testing.T) {
			c := newCase(t)
			// The file "secret" would open if Open stripped the outside path prefix.
			c.write("secret", "book", sourceStamp)

			for _, name := range []string{"../secret", "/secret"} {
				if file, err := c.src.Open(t.Context(), name); err == nil {
					file.Close()
					t.Errorf("Open accepted %q", name)
				}
			}
		})
	})
}

// populateSourceShelf fills the folder "shelf" with many files and returns their names.
func populateSourceShelf(c sourceCase) []string {
	// "book-0000" is the first direct child. Its name is also its content.
	names := make([]string, 0, c.many)

	for i := 0; i < c.many; i++ {
		name := fmt.Sprintf("book-%04d", i)
		c.write("shelf/"+name, name, sourceStamp)
		names = append(names, name)
	}

	return names
}

// noSourcePage is a receiver for a listing that must not hand over anything.
func noSourcePage(t *testing.T) func([]source.Entry) error {
	return func(entries []source.Entry) error {
		t.Fatalf("List handed over an unexpected page with %d entries", len(entries))
		return nil
	}
}

func listedSourceBook(t *testing.T, src source.Source) source.Entry {
	t.Helper()
	entries, err := source.ListAll(t.Context(), src, ".")

	if err != nil || len(entries) != 1 || entries[0].Name != "book" || entries[0].Tag == "" {
		t.Fatalf("ListAll(.) = %+v, %v, want one tagged entry named book", entries, err)
	}

	return entries[0]
}

func openSourceBook(t *testing.T, ctx context.Context, src source.Source) source.File {
	t.Helper()
	file, err := src.Open(ctx, "book")

	if err != nil {
		t.Fatal(err)
	}

	return file
}
