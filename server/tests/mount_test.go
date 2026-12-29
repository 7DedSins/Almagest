package tests

import (
	"errors"
	"runtime"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/source"
)

func TestMountKind(t *testing.T) {
	fdinfo := "pos:\t0\nflags:\t0100002\nmnt_id:\t42\n"
	mountinfo := "40 1 0:1 / / rw - ext4 /dev/root rw\n42 40 0:2 / /proc rw - proc proc rw\n"

	if got, err := source.MountKind(fdinfo, mountinfo); err != nil || got != "proc" {
		t.Errorf("MountKind = %q, %v, want proc and nil", got, err)
	}

	if _, err := source.MountKind("pos:\t0\nflags:\t0100002\n", mountinfo); err == nil || errors.Is(err, source.ErrNotMounted) {
		t.Errorf("MountKind without mnt_id error = %v, want a non-ErrNotMounted error", err)
	}

	if _, err := source.MountKind(fdinfo, "40 1 0:1 / / rw - ext4 /dev/root rw\n"); !errors.Is(err, source.ErrNotMounted) {
		t.Errorf("MountKind without matching mount id = %v, want ErrNotMounted", err)
	}
}

func TestSourcePathErrorText(t *testing.T) {
	err := &source.PathError{Path: "sub", Problem: "is a directory"}

	if got, want := err.Error(), `path "sub" is a directory`; got != want {
		t.Errorf("PathError.Error() = %q, want %q", got, want)
	}
}

func TestOnMountErrorsAndCopy(t *testing.T) {
	f, err := source.NewFS("books", ".", source.ProfileLocal)

	if err == nil {
		t.Fatal("NewFS with relative root error = nil, want an error")
	}

	f, err = source.NewFS("books", t.TempDir(), source.ProfileLocal)

	if err != nil {
		t.Fatalf("NewFS error = %v, want nil", err)
	}

	if _, err := f.OnMount(""); err == nil {
		t.Error("OnMount empty kind error = nil, want an error")
	}

	if runtime.GOOS != "linux" {
		if _, err := f.OnMount("proc"); err == nil {
			t.Error("OnMount on non-Linux error = nil, want an error")
		}
	}

	if f.ID() != "books" || f.Profile() != source.ProfileLocal {
		t.Errorf("original source = %q/%q, want books/local after failed OnMount", f.ID(), f.Profile())
	}
}

// TestMountKindRealLines uses lines as a Linux computer with Docker and rclone writes them.
func TestMountKindRealLines(t *testing.T) {
	// The first line has 42 as its parent, not as its own number. The mounts have none, one or two extra fields before the "-".
	const mountinfo = `57 42 0:51 / /library/pikpak/sub rw - tmpfs tmpfs rw
42 40 0:50 / /library/My\040Books ro,nosuid,nodev shared:7 master:1 - fuse.rclone pikpak:Books rw,user_id=0
43 40 8:1 /srv/empty /library ro,relatime master:1 - ext4 /dev/sda1 rw
`

	for id, want := range map[string]string{"57": "tmpfs", "42": "fuse.rclone", "43": "ext4"} {
		if got, err := source.MountKind("pos:\t0\nmnt_id:\t"+id+"\nino:\t9\n", mountinfo); err != nil || got != want {
			t.Errorf("mount %s = %q, %v, want %q", id, got, err, want)
		}
	}
}

func TestIsMountKind(t *testing.T) {
	for _, test := range []struct {
		found, wanted string
		want          bool
	}{
		{"fuse.rclone", "fuse.rclone", true},
		{"fuse.rclone", "fuse", true},
		{"fuseblk", "fuse", false},
		{"ext4", "fuse.rclone", false},
		{"fuse", "fuse.rclone", false},
	} {
		if got := source.IsMountKind(test.found, test.wanted); got != test.want {
			t.Errorf("IsMountKind(%q, %q) = %v, want %v", test.found, test.wanted, got, test.want)
		}
	}
}
