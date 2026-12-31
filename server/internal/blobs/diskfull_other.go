//go:build !windows

package blobs

import (
	"errors"
	"syscall"
)

// diskFull is true for the error "no space left on device".
func diskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC)
}
