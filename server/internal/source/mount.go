package source

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
)

// ErrNotMounted says that the library folder is there, but the storage that belongs in it is not. The books are not gone.
var ErrNotMounted = errors.New("storage is not connected")

// OnMount returns a copy of f that works only while its folder is on storage of this kind, for example "fuse.rclone".
// Linux calls the kind "file system type". The question "is something mounted here?" would not help: in a container the
// library folder is always a mount, because Docker made it one.
func (f *FS) OnMount(kind string) (*FS, error) {
	if kind == "" {
		return nil, errors.New("the kind of storage is empty")
	}

	if runtime.GOOS != "linux" {
		return nil, errors.New("the kind of storage can only be checked on Linux")
	}

	mounted := *f
	mounted.kind = kind

	return &mounted, nil
}

// MountKind finds the kind of storage of one open folder, for example "ext4" or "fuse.rclone". Linux gives every mount a number.
// fdinfo, the text of /proc/self/fdinfo/9, has the number of the open folder. mountinfo, the text of
// /proc/self/mountinfo, has one line for each mount with its number and its kind.
func MountKind(fdinfo, mountinfo string) (string, error) {
	// mountID stays 0 until the line is found. Linux gives no mount the number 0.
	var mountID uint64

	for _, line := range strings.Split(fdinfo, "\n") {
		// "mnt_id:\t42" becomes "42" after trimming spaces.
		value, ok := strings.CutPrefix(strings.TrimSpace(line), "mnt_id:")

		if !ok {
			continue
		}

		mountID, _ = strconv.ParseUint(strings.TrimSpace(value), 10, 64)
		break
	}

	if mountID == 0 {
		return "", errors.New("Linux did not say on which mount the library folder is")
	}

	for _, line := range strings.Split(mountinfo, "\n") {
		fields := strings.Fields(line)

		// The last line is empty, because the text ends with a line break.
		if len(fields) == 0 {
			continue
		}

		// In "42 7 0:35 / /library rw - fuse.rclone remote rw", the first field is 42.
		id, err := strconv.ParseUint(fields[0], 10, 64)

		if err != nil || id != mountID {
			continue
		}

		// Optional fields end at "-", just before the file system type "fuse.rclone".
		for i := 6; i+1 < len(fields); i++ {
			if fields[i] == "-" {
				return fields[i+1], nil
			}
		}

		return "", fmt.Errorf("mount %d has no file system type", mountID)
	}

	// The folder is open, but its mount is not in the list any more. The cloud program was stopped a moment ago.
	return "", fmt.Errorf("%w: mount %d is missing", ErrNotMounted, mountID)
}

// IsMountKind compares the kind that was found with the wanted one. "fuse" accepts "fuse.rclone" and every other cloud
// program of that family. "fuseblk", a Windows disk on Linux, is another kind.
func IsMountKind(found, wanted string) bool {
	return found == wanted || strings.HasPrefix(found, wanted+".")
}

// checkMount asks Linux on which storage the open library folder really is. When a cloud program is off, its folder is still
// there and empty. Without this check, that would look like a library without books.
func (f *FS) checkMount(root *os.Root) error {
	if f.kind == "" {
		return nil
	}

	kind, err := openMountKind(root)

	if err != nil {
		return err
	}

	if !IsMountKind(kind, f.kind) {
		return fmt.Errorf("%w: expected %q, found %q", ErrNotMounted, f.kind, kind)
	}

	return nil
}

// FolderMountKind gives the kind of storage under a folder, for example "ext4" or "fuse.rclone". It is "" on other systems than Linux.
func FolderMountKind(path string) (string, error) {
	if runtime.GOOS != "linux" {
		return "", nil
	}

	root, err := os.OpenRoot(path)

	if err != nil {
		return "", err
	}

	defer root.Close()

	return openMountKind(root)
}

// openMountKind gives the kind of storage under an open folder. The folder is open already, so the answer cannot belong to another one.
func openMountKind(root *os.Root) (string, error) {
	fdinfo, mountinfo, err := mountTexts(root)

	if err != nil {
		// %v and not %w: a missing file under /proc must never look like a missing library folder.
		return "", fmt.Errorf("cannot find out on which storage the library folder is: %v", err)
	}

	return MountKind(fdinfo, mountinfo)
}

// mountTexts reads the two texts that MountKind needs.
func mountTexts(root *os.Root) (fdinfo, mountinfo string, err error) {
	// This opens the same folder as root, also when the cloud program was restarted a moment ago and "/library" is a new one now.
	folder, err := root.Open(".")

	if err != nil {
		return "", "", err
	}

	defer folder.Close()

	// Linux numbers the open files of a program. With Fd() 9 the text is in /proc/self/fdinfo/9.
	number, err := os.ReadFile(fmt.Sprintf("/proc/self/fdinfo/%d", folder.Fd()))

	if err != nil {
		return "", "", err
	}

	mounts, err := os.ReadFile("/proc/self/mountinfo")
	return string(number), string(mounts), err
}
