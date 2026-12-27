package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/config"
)

func cleanAlmagestEnv(t *testing.T) {
	t.Helper()

	for _, item := range os.Environ() {
		name, value, ok := strings.Cut(item, "=")

		if ok && strings.HasPrefix(name, "ALMAGEST_") {
			if err := os.Unsetenv(name); err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = os.Setenv(name, value) })
		}
	}
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "almagest.yml")

	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestLoadDefaults(t *testing.T) {
	cleanAlmagestEnv(t)
	got, err := config.Load()

	if err != nil || got.Listen != ":8080" || got.DataDir != "/data" {
		t.Fatalf("Load() = %#v, %v", got, err)
	}
}

func TestLoadFileAndEnvironmentOverrides(t *testing.T) {
	cleanAlmagestEnv(t)
	path := writeConfig(t, "server:\n  listen: :9090\ndata:\n  dir: /books\n")
	t.Setenv("ALMAGEST_CONFIG", path)
	got, err := config.Load()

	if err != nil || got.Listen != ":9090" || got.DataDir != "/books" {
		t.Fatalf("file Load() = %#v, %v", got, err)
	}

	t.Setenv("ALMAGEST_SERVER_LISTEN", ":7070")
	t.Setenv("ALMAGEST_DATA_DIR", "/override")
	got, err = config.Load()

	if err != nil || got.Listen != ":7070" || got.DataDir != "/override" {
		t.Fatalf("environment Load() = %#v, %v", got, err)
	}
}

func TestLoadEmptyValuesAndEmptyFiles(t *testing.T) {
	for _, body := range []string{"", "# just a comment\n", "server:\n  listen: \"\"\ndata:\n  dir: \"\"\n"} {
		t.Run(strings.ReplaceAll(body, "\n", "_"), func(t *testing.T) {
			cleanAlmagestEnv(t)
			t.Setenv("ALMAGEST_CONFIG", writeConfig(t, body))
			t.Setenv("ALMAGEST_SERVER_LISTEN", "")
			t.Setenv("ALMAGEST_DATA_DIR", "")
			got, err := config.Load()

			if err != nil || got.Listen != ":8080" || got.DataDir != "/data" {
				t.Fatalf("Load() = %#v, %v", got, err)
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	cleanAlmagestEnv(t)
	path := filepath.Join(t.TempDir(), "missing.yml")
	t.Setenv("ALMAGEST_CONFIG", path)
	_, err := config.Load()

	if err == nil || !strings.Contains(err.Error(), "ALMAGEST_CONFIG") || !strings.Contains(err.Error(), path) {
		t.Fatalf("error = %v", err)
	}
}

func TestLoadUnknownKeys(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"top", "lisen: x\n", []string{"line 1", `unknown setting "lisen"`}},
		{"nested", "server:\n  lisen: x\n", []string{"line 2", `unknown setting "lisen"`}},
		{"multiple", "server:\n  lisen: x\n  port: 1\n", []string{`unknown setting "lisen"`, `unknown setting "port"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cleanAlmagestEnv(t)
			path := writeConfig(t, tc.body)
			t.Setenv("ALMAGEST_CONFIG", path)
			_, err := config.Load()

			if err == nil || strings.Contains(err.Error(), "config.") || !strings.Contains(err.Error(), path) {
				t.Fatalf("error = %v", err)
			}

			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}

func TestLoadSecondDocumentAndWrongType(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{"server:\n  listen: :1\n---\nserver:\n  listen: :2\n", "only one YAML document"},
		{"server:\n  listen: :1\n---\nlisen: :2\n", "only one YAML document"},
		{"server:\n  listen: [one, two]\n", "line 2"},
		{"x: &a {lisen: 1}\nserver: *a\n", `unknown setting "lisen"`},
	} {
		t.Run(strings.ReplaceAll(tc.body, "\n", "_"), func(t *testing.T) {
			cleanAlmagestEnv(t)
			path := writeConfig(t, tc.body)
			t.Setenv("ALMAGEST_CONFIG", path)
			_, err := config.Load()

			if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v", err)
			}

			// A Go type would show as "config.fileConfig", "struct {" or "into string".
			if strings.Contains(err.Error(), "config.") || strings.Contains(err.Error(), "struct") || strings.Contains(err.Error(), "into") {
				t.Fatalf("error shows Go type: %v", err)
			}
		})
	}
}

func TestLoadEnvironmentNames(t *testing.T) {
	cleanAlmagestEnv(t)
	t.Setenv("ALMAGEST_BOGUS", "secret-value")
	_, err := config.Load()

	if err == nil || !strings.Contains(err.Error(), "unknown setting ALMAGEST_BOGUS in the environment") || !strings.Contains(err.Error(), "Known settings: ALMAGEST_CONFIG, ALMAGEST_DATA_DIR, ALMAGEST_SERVER_LISTEN") || strings.Contains(err.Error(), "secret-value") {
		t.Fatalf("error = %v", err)
	}

	cleanAlmagestEnv(t)
	t.Setenv("ALMAGEST_ZZZ", "1")
	t.Setenv("ALMAGEST_AAA", "2")
	_, err = config.Load()

	if err == nil || !strings.Contains(err.Error(), "ALMAGEST_AAA") || !strings.Contains(err.Error(), "ALMAGEST_ZZZ") || strings.Index(err.Error(), "ALMAGEST_AAA") > strings.Index(err.Error(), "ALMAGEST_ZZZ") {
		t.Fatalf("error = %v", err)
	}
}

func TestLoadKubernetesEnvironmentNames(t *testing.T) {
	cleanAlmagestEnv(t)

	for _, name := range []string{"ALMAGEST_PORT", "ALMAGEST_PORT_8080_TCP", "ALMAGEST_SERVICE_HOST", "ALMAGEST_SERVICE_PORT", "ALMAGEST_SERVICE_PORT_HTTP"} {
		t.Setenv(name, "anything")
	}

	if _, err := config.Load(); err != nil {
		t.Fatal(err)
	}

	t.Setenv("ALMAGEST_SERVICE_TOKEN", "secret")
	_, err := config.Load()

	if err == nil || !strings.Contains(err.Error(), "ALMAGEST_SERVICE_TOKEN") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error = %v", err)
	}
}
