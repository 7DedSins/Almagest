package tests

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

func TestSourceLinuxLegalNames(t *testing.T) {
	root := t.TempDir()

	if err := os.Mkdir(filepath.Join(root, "a:b"), 0o755); err != nil {
		t.Fatal(err)
	}

	names := []string{"Dune: Part One.epub", `a\b.epub`, `..\secret.txt`, "C:secret", "what?.epub", "bad\xff.epub", "line\nbreak.epub"}
	lib, err := source.NewFS("books", root, source.ProfileLocal)

	if err != nil {
		t.Fatal(err)
	}

	for i, name := range names {
		content := []byte{byte('a' + i)}

		if err := os.WriteFile(filepath.Join(root, name), content, 0o644); err != nil {
			t.Fatalf("create %q: %v", name, err)
		}

		if err := os.WriteFile(filepath.Join(root, "a:b", name), content, 0o644); err != nil {
			t.Fatalf("create nested %q: %v", name, err)
		}
	}

	for _, dir := range []string{".", "a:b"} {
		entries, err := source.ListAll(context.Background(), lib, dir)

		if err != nil {
			t.Fatalf("List(%q): %v", dir, err)
		}

		for i, name := range names {
			found := false

			for _, entry := range entries {
				if entry.Name == name {
					found = true
				}
			}

			if !found {
				t.Errorf("List(%q) omitted exact name %q", dir, name)
			}

			path := name

			if dir != "." {
				path = dir + "/" + name
			}

			rc, err := lib.Open(context.Background(), path)

			if err != nil {
				t.Fatalf("Open(%q): %v", path, err)
			}

			buf := make([]byte, 1)

			if _, err := rc.ReadAt(buf, 0); err != nil {
				t.Fatalf("ReadAt(%q): %v", path, err)
			}

			_ = rc.Close()

			if buf[0] != byte('a'+i) {
				t.Errorf("Open(%q) content = %q", path, buf)
			}
		}
	}
}

func TestSourceLinuxPipeOpenReturns(t *testing.T) {
	root := t.TempDir()
	pipe := filepath.Join(root, "waiting.pipe")

	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}

	lib, err := source.NewFS("books", root, source.ProfileLocal)

	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { _, err := lib.Open(context.Background(), "waiting.pipe"); done <- err }()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Open on a pipe succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Open on a pipe hung for more than two seconds")
	}

	done = make(chan error, 1)
	go func() { _, err := source.ListAll(context.Background(), lib, "waiting.pipe"); done <- err }()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("List on a pipe succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("List on a pipe hung for more than two seconds")
	}

	if err := os.Symlink("waiting.pipe", filepath.Join(root, "pipe-link")); err != nil {
		t.Fatal(err)
	}

	linkDone := make(chan error, 1)

	go func() {
		_, err := lib.Open(context.Background(), "pipe-link")
		linkDone <- err
	}()

	select {
	case err := <-linkDone:
		if err == nil {
			t.Fatal("Open on a link to a pipe succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Open on a link to a pipe hung for more than two seconds")
	}
}

// TestSourceLinuxInvalidUTF8CatalogPath follows a real file with a name that is not valid UTF-8:
// listed, saved in the database, read back and opened.
func TestSourceLinuxInvalidUTF8CatalogPath(t *testing.T) {
	root := t.TempDir()
	const name = "caf\xe9.epub"
	const content = "ebook bytes"

	if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	lib, err := source.NewFS("s", root, source.ProfileLocal)

	if err != nil {
		t.Fatal(err)
	}

	entries, err := source.ListAll(t.Context(), lib, ".")

	if err != nil || len(entries) != 1 || entries[0].Name != name {
		t.Fatalf("List = %+v, error = %v, want one file named %q", entries, err, name)
	}

	db := catalogDB(t)
	catalogExec(t, db, catalogInsertFile, "f", "s", store.EncodePath(entries[0].Name), "EPUB", nil, nil)
	var saved string

	if err := db.QueryRow("SELECT path FROM files WHERE id = 'f'").Scan(&saved); err != nil || saved != `caf\xE9.epub` {
		t.Fatalf("saved path = %q, error = %v", saved, err)
	}

	decoded, err := store.DecodePath(saved)

	if err != nil || decoded != name {
		t.Fatalf("DecodePath(%q) = %q, error = %v, want %q", saved, decoded, err, name)
	}

	file, err := lib.Open(t.Context(), decoded)

	if err != nil {
		t.Fatal(err)
	}

	defer file.Close()
	buf := make([]byte, len(content))

	if n, err := file.ReadAt(buf, 0); err != nil || n != len(content) || string(buf) != content {
		t.Fatalf("ReadAt = %q (%d bytes), error = %v, want %q", buf, n, err, content)
	}
}

// TestSourceLinuxFolderDisappearsWhileListing deletes a folder while its first page is handed over, as when a disk is
// unplugged. List must give an error. Without one, the books that were not listed yet would look deleted.
func TestSourceLinuxFolderDisappearsWhileListing(t *testing.T) {
	root := t.TempDir()

	for i := range 1000 {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("book-%04d", i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	lib, err := source.NewFS("books", root, source.ProfileLocal)

	if err != nil {
		t.Fatal(err)
	}

	pages := 0
	err = lib.List(t.Context(), ".", func([]source.Entry) error {
		pages++
		return os.RemoveAll(root)
	})

	if !errors.Is(err, os.ErrNotExist) || pages != 1 {
		t.Errorf("List gave %d pages and error %v, want one page and os.ErrNotExist", pages, err)
	}
}
