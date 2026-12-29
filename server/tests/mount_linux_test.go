//go:build linux

package tests

import (
	"context"
	"errors"
	"io/fs"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/source"
)

func TestOnMountProcAndWrongKind(t *testing.T) {
	proc, err := source.NewFS("proc", "/proc/self", source.ProfileLocal)

	if err != nil {
		t.Fatalf("NewFS(/proc/self) error = %v, want nil", err)
	}

	procMount, err := proc.OnMount("proc")

	if err != nil {
		t.Fatalf("OnMount(proc) error = %v, want nil", err)
	}

	if result, err := procMount.Probe(t.Context()); err != nil || !result.Reachable {
		t.Errorf("proc Probe = %+v, %v, want reachable and nil", result, err)
	}

	seen := false

	if err := procMount.List(t.Context(), "fdinfo", func(entries []source.Entry) error {
		seen = seen || len(entries) > 0
		return nil
	}); err != nil || !seen {
		t.Errorf("proc List(fdinfo) = %v with entries %v, want at least one entry and nil", err, seen)
	}

	checkWrongKind := func(t *testing.T, root string) {
		t.Helper()
		folder, err := source.NewFS("wrong", root, source.ProfileLocal)

		if err != nil {
			t.Fatalf("NewFS(%q) error = %v, want nil", root, err)
		}

		wrong, err := folder.OnMount("fuse.rclone")

		if err != nil {
			t.Fatalf("OnMount(fuse.rclone) error = %v, want nil", err)
		}

		// OnMount makes a copy. The source it was made from still accepts every kind of storage.
		if result, err := folder.Probe(t.Context()); err != nil || !result.Reachable {
			t.Errorf("Probe of the original source = %+v, %v, want reachable and nil", result, err)
		}

		if _, err := wrong.Probe(t.Context()); !errors.Is(err, source.ErrNotMounted) {
			t.Errorf("wrong-kind Probe error = %v, want ErrNotMounted", err)
		}

		if err := wrong.List(t.Context(), ".", func([]source.Entry) error { return nil }); !errors.Is(err, source.ErrNotMounted) || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("wrong-kind List error = %v, want ErrNotMounted and not fs.ErrNotExist", err)
		}

		if file, err := wrong.Open(t.Context(), "missing"); file != nil || !errors.Is(err, source.ErrNotMounted) || errors.Is(err, fs.ErrNotExist) {
			if file != nil {
				_ = file.Close()
			}

			t.Errorf("wrong-kind Open = %v, %v, want nil file and ErrNotMounted", file, err)
		}
	}

	checkWrongKind(t, "/proc/self")

	empty := t.TempDir()
	checkWrongKind(t, empty)
	plain, err := source.NewFS("plain", empty, source.ProfileLocal)

	if err != nil {
		t.Fatalf("NewFS(empty folder) error = %v, want nil", err)
	}

	result, err := plain.Probe(context.Background())

	if err != nil || !result.Reachable || !result.Empty {
		t.Errorf("plain empty Probe = %+v, %v, want reachable, empty and nil", result, err)
	}
}
