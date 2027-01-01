//go:build linux || darwin

package blobs

import (
	"math"
	"syscall"
)

func diskFree(dir string) (int64, error) {
	var stat syscall.Statfs_t

	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, err
	}

	if stat.Bavail <= 0 || stat.Bsize <= 0 {
		return 0, nil
	}

	blocks, size := uint64(stat.Bavail), uint64(stat.Bsize)

	if blocks > math.MaxInt64/size {
		return math.MaxInt64, nil
	}

	return int64(blocks * size), nil
}
