//go:build !linux && !darwin && !windows

package blobs

import "math"

// Nobody runs Almagest on such a system. It builds there, without the floor.
func diskFree(string) (int64, error) {
	return math.MaxInt64, nil
}
