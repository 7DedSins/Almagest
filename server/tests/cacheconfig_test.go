package tests

import (
	"strings"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/config"
)

func TestCacheSettings(t *testing.T) {
	const gib = 1 << 30

	for _, test := range []struct {
		body     string
		max, min int64
	}{
		{"", 4 * gib, 2 * gib},
		{"cache:\n  max_size: 10GiB\n", 10 * gib, 2 * gib},
		{"cache:\n  min_free: 0\n", 4 * gib, 0},
		{"cache:\n  max_size: 500 MB\n  min_free: 1KiB\n", 500_000_000, 1024},
		{"cache:\n  max_size: 1048576\n  min_free: 3TB\n", 1 << 20, 3_000_000_000_000},
		{"cache:\n  max_size: 2MiB\n  min_free: 7KB\n", 2 << 20, 7000},
		{"cache:\n  max_size: 1GB\n  min_free: 1TiB\n", 1_000_000_000, 1 << 40},
	} {
		cleanAlmagestEnv(t)

		if test.body != "" {
			t.Setenv("ALMAGEST_CONFIG", writeConfig(t, test.body))
		}

		got, err := config.Load()

		if err != nil || got.Cache.MaxSize != test.max || got.Cache.MinFree != test.min {
			t.Errorf("%q: cache = %+v, error = %v; want %d and %d", test.body, got.Cache, err, test.max, test.min)
		}
	}
}

func TestCacheSettingsMistakes(t *testing.T) {
	for _, value := range []string{"0", "-1", "1.5GiB", "4 gib", "GiB", "4G", "4  GiB", "lots", "9000000TiB"} {
		cleanAlmagestEnv(t)
		t.Setenv("ALMAGEST_CONFIG", writeConfig(t, "cache:\n  max_size: \""+value+"\"\n"))

		if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), "max_size") {
			t.Errorf("max_size %q: error = %v", value, err)
		}
	}

	cleanAlmagestEnv(t)
	t.Setenv("ALMAGEST_CONFIG", writeConfig(t, "cache:\n  min_free: -5\n"))

	if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), "min_free") {
		t.Errorf("min_free: error = %v", err)
	}

	cleanAlmagestEnv(t)
	t.Setenv("ALMAGEST_CONFIG", writeConfig(t, "cache:\n  blobs_max: 1GiB\n"))

	if _, err := config.Load(); err == nil {
		t.Error("an unknown key under cache was accepted")
	}
}
