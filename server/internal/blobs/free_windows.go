package blobs

import (
	"errors"
	"math"
	"syscall"

	"golang.org/x/sys/windows"
)

func diskFree(dir string) (int64, error) {
	path, err := windows.UTF16PtrFromString(dir)

	if err != nil {
		return 0, err
	}

	var free uint64

	if err := windows.GetDiskFreeSpaceEx(path, &free, nil, nil); err != nil {
		return 0, err
	}

	return int64(min(free, math.MaxInt64)), nil
}

func diskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL)
}
