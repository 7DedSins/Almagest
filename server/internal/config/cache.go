package config

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Cache holds the disk limits for copies of books, in bytes.
type Cache struct {
	MaxSize int64 // Most space for all copies together.
	MinFree int64 // This much must stay free on the data disk.
}

// fileCache is the shape in the YAML file. nil means that the line is not there.
type fileCache struct {
	MaxSize *string `yaml:"max_size"`
	MinFree *string `yaml:"min_free"`
}

func defaultCache() Cache {
	// 4 << 30 is 4 GiB.
	return Cache{MaxSize: 4 << 30, MinFree: 2 << 30}
}

func (c *Cache) load(file fileCache) error {
	for _, setting := range []struct {
		name string
		text *string
		dest *int64
	}{
		{"cache.max_size", file.MaxSize, &c.MaxSize},
		{"cache.min_free", file.MinFree, &c.MinFree},
	} {
		if setting.text == nil {
			continue
		}

		size, ok := bytesValue(*setting.text)

		if !ok {
			return fmt.Errorf("%s must be a whole number of bytes or a size such as 4GiB", setting.name)
		}

		*setting.dest = size
	}

	if c.MaxSize == 0 {
		return fmt.Errorf("cache.max_size must be more than zero")
	}

	return nil
}

var sizeUnits = map[string]int64{
	"": 1, "KB": 1000, "MB": 1000_000, "GB": 1000_000_000, "TB": 1000_000_000_000,
	"KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30, "TiB": 1 << 40,
}

// bytesValue reads "500 MB" as 500,000,000 and "1048576" as 1,048,576. "1.5GiB" and "-1" are mistakes.
func bytesValue(text string) (int64, bool) {
	// TrimLeft cuts the digits at the front, so "500 MB" leaves " MB".
	unit := strings.TrimLeft(text, "0123456789")
	count, err := strconv.ParseInt(strings.TrimSuffix(text, unit), 10, 64)

	if err != nil {
		return 0, false
	}

	if unit != "" {
		// One space may stand before a unit.
		unit = strings.TrimPrefix(unit, " ")

		if unit == "" {
			return 0, false
		}
	}

	multiplier := sizeUnits[unit]

	if multiplier == 0 || count > math.MaxInt64/multiplier {
		return 0, false
	}

	return count * multiplier, true
}
