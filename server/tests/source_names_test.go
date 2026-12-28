package tests

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/source"
)

func TestSourceNamesAndEscapes(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(filepath.Dir(root), "secret.txt")

	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.Remove(outside) })

	if err := os.Mkdir(filepath.Join(root, "folder with space"), 0o755); err != nil {
		t.Fatal(err)
	}

	want := map[string]string{"The Left Hand.epub": "left", "Дюна.epub": "dune", "三体.epub": "three", "कथा.epub": "story"}

	for name, content := range want {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(root, "folder with space", name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	lib, err := source.NewFS("books", root, source.ProfileLocal)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := source.ListAll(context.Background(), lib, "The Left Hand.epub"); err == nil {
		t.Fatal("List of an ordinary file succeeded")
	}

	for _, dir := range []string{".", "folder with space"} {
		entries, err := source.ListAll(context.Background(), lib, dir)

		if err != nil {
			t.Fatalf("List(%q): %v", dir, err)
		}

		seen := map[string]bool{}

		for _, entry := range entries {
			seen[entry.Name] = true
		}

		for name, content := range want {
			if !seen[name] {
				t.Errorf("List(%q) omitted %q", dir, name)
			}

			path := name

			if dir != "." {
				path = dir + "/" + name
			}

			rc, err := lib.Open(context.Background(), path)

			if err != nil {
				t.Fatalf("Open(%q): %v", path, err)
			}

			buf := make([]byte, len(content))

			if _, err := rc.ReadAt(buf, 0); err != nil {
				t.Fatalf("ReadAt(%q): %v", path, err)
			}

			_ = rc.Close()

			if string(buf) != content {
				t.Errorf("Open(%q) = %q, want %q", path, buf, content)
			}
		}
	}

	for _, name := range []string{"../secret.txt", "sub/../../secret.txt", "..", filepath.ToSlash(outside), "/etc/passwd"} {
		if _, err := source.ListAll(context.Background(), lib, name); err == nil {
			t.Errorf("List(%q) unexpectedly succeeded", name)
		}

		if _, err := lib.Open(context.Background(), name); err == nil {
			t.Errorf("Open(%q) unexpectedly succeeded", name)
		}
	}
}

func TestSourceWindowsNamesRefused(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows path syntax applies only on Windows")
	}

	root := t.TempDir()

	if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "sub", "c.txt"), []byte("c"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(filepath.Dir(root), "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	lib, err := source.NewFS("books", root, source.ProfileLocal)

	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"C:secret.txt", `..\secret.txt`, `sub\c.txt`, "a.epub:stream"} {
		if _, err := lib.Open(context.Background(), name); err == nil {
			t.Errorf("Open(%q) unexpectedly succeeded", name)
		}

		if _, err := source.ListAll(context.Background(), lib, name); err == nil {
			t.Errorf("List(%q) unexpectedly succeeded", name)
		}
	}
}

func TestSourceDriveRootAndClose(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.VolumeName(tmp) + string(os.PathSeparator)
	rel, err := filepath.Rel(root, tmp)

	if err != nil {
		t.Fatal(err)
	}

	parts := strings.Split(rel, string(os.PathSeparator))
	first := parts[0]
	lib, err := source.NewFS("books", root, source.ProfileLocal)

	if err != nil {
		t.Fatal(err)
	}

	entries, err := source.ListAll(context.Background(), lib, ".")

	if err != nil {
		t.Fatal(err)
	}

	found := false

	for _, entry := range entries {
		if entry.Name == first {
			found = true
		}
	}

	if !found {
		t.Fatalf("drive root listing omitted first temp folder %q: %+v", first, entries)
	}

	if err := os.WriteFile(filepath.Join(tmp, "book.txt"), []byte("book"), 0o644); err != nil {
		t.Fatal(err)
	}

	child, err := source.ListAll(context.Background(), lib, filepath.ToSlash(rel))

	if err != nil {
		t.Fatal(err)
	}

	if len(child) != 1 || child[0].Name != "book.txt" {
		t.Fatalf("temp folder listing = %+v", child)
	}

	rc, err := lib.Open(context.Background(), filepath.ToSlash(filepath.Join(rel, "book.txt")))

	if err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 4)

	if _, err := rc.ReadAt(buf, 0); err != nil {
		t.Fatal(err)
	}

	if err := rc.Close(); err != nil {
		t.Fatal(err)
	}

	if string(buf) != "book" {
		t.Fatalf("contents = %q", buf)
	}

	if _, err := lib.Open(context.Background(), filepath.ToSlash(filepath.Join(rel, "missing"))); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing error = %v, want fs.ErrNotExist", err)
	}
}

func TestSourceRootHandleClosed(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "library")

	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(filepath.Join(root, "shelf"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "book.txt"), []byte("book"), 0o644); err != nil {
		t.Fatal(err)
	}

	lib, err := source.NewFS("books", root, source.ProfileLocal)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := source.ListAll(context.Background(), lib, ""); err != nil {
		t.Fatal(err)
	}

	if _, err := source.ListAll(context.Background(), lib, "shelf"); err != nil {
		t.Fatal(err)
	}

	rc, err := lib.Open(context.Background(), "book.txt")

	if err != nil {
		t.Fatal(err)
	}

	if err := rc.Close(); err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(root, filepath.Join(parent, "renamed-library")); err != nil {
		t.Fatalf("rename library after calls: %v", err)
	}
}
