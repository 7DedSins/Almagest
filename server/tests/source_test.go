package tests

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/source"
)

func TestNewFSRejectsBadInputs(t *testing.T) {
	root := t.TempDir()

	if _, err := source.NewFS("", root, source.ProfileLocal); err == nil {
		t.Fatal("empty id")
	}

	if _, err := source.NewFS("books", root, "fast"); err == nil {
		t.Fatal("profile")
	}

	if _, err := source.NewFS("books", "library", source.ProfileLocal); err == nil {
		t.Fatal("relative root")
	}
}

func TestFSProbeListAndOpen(t *testing.T) {
	for _, profile := range []string{source.ProfileLocal, source.ProfileSlow} {
		t.Run(profile, func(t *testing.T) {
			root := t.TempDir()

			if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("bb"), 0o644); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(filepath.Join(root, "a.epub"), []byte("hello"), 0o644); err != nil {
				t.Fatal(err)
			}

			if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(filepath.Join(root, "sub", "c.txt"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}

			// id is "books". profile is "local" on the first pass and "slow" on the second.
			fs, err := source.NewFS("books", root+string(os.PathSeparator), profile)

			if err != nil {
				t.Fatal(err)
			}

			if fs.ID() != "books" || fs.Profile() != profile {
				t.Fatalf("id=%s profile=%s", fs.ID(), fs.Profile())
			}

			probed, err := fs.Probe(context.Background())

			if err != nil {
				t.Fatal(err)
			}

			// Three children, so Empty is false. Reachable is true.
			if !probed.Reachable || probed.Empty {
				t.Fatalf("probe = %+v", probed)
			}

			listed, err := source.ListAll(context.Background(), fs, "")

			if err != nil {
				t.Fatal(err)
			}

			// Sorted names are "a.epub", "b.txt", "sub". "sub/c.txt" is not here.
			if len(listed) != 3 || listed[0].Name != "a.epub" || listed[1].Name != "b.txt" || listed[2].Name != "sub" {
				t.Fatalf("list = %+v", listed)
			}

			if listed[0].Dir || listed[0].Size != 5 || listed[0].ModTime.Location() != time.UTC {
				t.Fatalf("a.epub = %+v", listed[0])
			}

			if !listed[2].Dir {
				t.Fatalf("sub.Dir = %v", listed[2].Dir)
			}

			child, err := source.ListAll(context.Background(), fs, "sub")

			if err != nil {
				t.Fatal(err)
			}

			if len(child) != 1 || child[0].Name != "c.txt" {
				t.Fatalf("sub = %+v", child)
			}

			// "shelf/../a.epub" cleans to "a.epub" and opens the same file.
			rc, err := fs.Open(context.Background(), "shelf/../a.epub")

			if err != nil {
				t.Fatal(err)
			}

			defer rc.Close()

			buf := make([]byte, 4)
			n, err := rc.ReadAt(buf, 1)

			if n != 4 || string(buf) != "ello" || (err != nil && !errors.Is(err, io.EOF)) {
				t.Fatalf("ReadAt n=%d err=%v buf=%q", n, err, buf)
			}

			if _, err := fs.Open(context.Background(), "sub"); err == nil {
				t.Fatal("opened a directory")
			}

			if _, err := source.ListAll(context.Background(), fs, "../secret"); err == nil {
				t.Fatal("list escaped")
			}

			if _, err := fs.Open(context.Background(), `..\secret`); err == nil {
				t.Fatal("backslash path")
			}

			if _, err := fs.Open(context.Background(), "C:secret"); err == nil {
				t.Fatal("drive path")
			}
		})
	}
}

func TestFSProbeMissingEmptyAndFile(t *testing.T) {
	parent := t.TempDir()
	missing, err := source.NewFS("books", filepath.Join(parent, "missing"), source.ProfileLocal)

	if err != nil {
		t.Fatal(err)
	}

	probed, err := missing.Probe(context.Background())

	if err != nil {
		t.Fatal(err)
	}

	// ProbeResult{} is Reachable false and Empty false.
	if probed.Reachable || probed.Empty {
		t.Fatalf("missing = %+v", probed)
	}

	emptyRoot := t.TempDir()
	empty, err := source.NewFS("books", emptyRoot, source.ProfileSlow)

	if err != nil {
		t.Fatal(err)
	}

	probed, err = empty.Probe(context.Background())

	if err != nil {
		t.Fatal(err)
	}

	if !probed.Reachable || !probed.Empty {
		t.Fatalf("empty = %+v", probed)
	}

	filePath := filepath.Join(parent, "a.epub")

	if err := os.WriteFile(filePath, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	fileRoot, err := source.NewFS("books", filePath, source.ProfileLocal)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := fileRoot.Probe(context.Background()); err == nil {
		t.Fatal("file root")
	}
}

func TestFSCancelledContext(t *testing.T) {
	root := t.TempDir()
	fs, err := source.NewFS("books", root, source.ProfileLocal)

	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// ctx.Err() is context.Canceled before any disk call.
	if _, err := fs.Probe(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("probe err = %v", err)
	}

	if _, err := source.ListAll(ctx, fs, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("list err = %v", err)
	}

	if _, err := fs.Open(ctx, "a.epub"); !errors.Is(err, context.Canceled) {
		t.Fatalf("open err = %v", err)
	}
}
