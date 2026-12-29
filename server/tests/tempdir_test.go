package tests

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// testDir makes an empty folder for one test and deletes it at the end. Use it instead of t.TempDir().
//
// On Windows a deleted file can stay visible for a moment, because another program still looks at it. Its folder is then "not empty" and cannot
// be deleted. t.TempDir() gives up at once and makes a good test red. testDir tries again for up to 5 seconds.
func testDir(t *testing.T) string {
	t.Helper()
	// GOTMPDIR is "" on most computers, and "" means the temporary folder of the system. parent is for example "/tmp/almagest-test-2871".
	parent, err := os.MkdirTemp(os.Getenv("GOTMPDIR"), "almagest-test-")

	if err != nil {
		t.Fatal(err)
	}

	// Clean-up functions run last in, first out. A database that the test opens later is therefore closed before this runs.
	t.Cleanup(func() {
		if err := removeTestDir(parent, 5*time.Second); err != nil {
			t.Errorf("a file in the test folder is probably still open: %v", err)
		}
	})

	// MkdirTemp makes a folder that is private to one user. The folder inside has the ordinary rights, as with t.TempDir().
	dir := filepath.Join(parent, "001")

	if err := os.Mkdir(dir, 0o777); err != nil {
		t.Fatal(err)
	}

	return dir
}

// removeTestDir deletes a folder. On Windows it keeps trying until patience is over. Linux has no such trouble, so there the first answer counts.
func removeTestDir(dir string, patience time.Duration) error {
	end := time.Now().Add(patience)

	for {
		err := os.RemoveAll(dir)

		if err == nil || runtime.GOOS != "windows" || time.Now().After(end) {
			return err
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// TestTestDir checks that the folder is gone after the test, and that a file that stays open on Windows is still reported.
func TestTestDir(t *testing.T) {
	var dir string
	t.Run("inside", func(t *testing.T) {
		dir = testDir(t)

		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o600); err != nil {
			t.Fatal(err)
		}

		if other := testDir(t); other == dir {
			t.Errorf("two calls gave the same folder %s", dir)
		}
	})

	// The folder above dir is the one that MkdirTemp made.
	if _, err := os.Stat(filepath.Dir(dir)); !os.IsNotExist(err) {
		t.Errorf("the folder is still there after the test: %v", err)
	}

	if runtime.GOOS != "windows" {
		return
	}

	parent := testDir(t)
	file, err := os.Create(filepath.Join(parent, "open.txt"))

	if err != nil {
		t.Fatal(err)
	}

	if err := removeTestDir(parent, 50*time.Millisecond); err == nil {
		t.Error("a folder with an open file was deleted, so a forgotten file would not be noticed")
	}

	// Closed a moment later, the file is no trouble any more.
	time.AfterFunc(100*time.Millisecond, func() { file.Close() })

	if err := removeTestDir(parent, 5*time.Second); err != nil {
		t.Errorf("the folder was not deleted after the file was closed: %v", err)
	}
}

// TestNoPlainTempDir keeps t.TempDir() out of the tests, because it makes them red by chance on Windows.
func TestNoPlainTempDir(t *testing.T) {
	names, err := filepath.Glob("*.go")

	if err != nil || len(names) < 30 {
		t.Fatalf("found %d test files, error %v", len(names), err)
	}

	for _, name := range names {
		text, err := os.ReadFile(name)

		if err != nil {
			t.Fatal(err)
		}

		for i, line := range strings.Split(string(text), "\n") {
			code, _, _ := strings.Cut(line, "//")

			// The dot and the name are apart here, so this line does not find itself.
			if strings.Contains(code, "."+"TempDir(") {
				t.Errorf("%s:%d uses TempDir. Use testDir(t)", name, i+1)
			}
		}
	}
}
