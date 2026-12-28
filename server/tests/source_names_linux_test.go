package tests

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/source"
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
		entries, err := lib.List(context.Background(), dir)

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
	go func() { _, err := lib.List(context.Background(), "waiting.pipe"); done <- err }()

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
