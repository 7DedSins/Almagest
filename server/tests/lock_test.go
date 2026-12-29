package tests

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// lockFolder makes a data folder with the folder db in it, as store.Open does.
func lockFolder(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	storeOK(t, os.MkdirAll(filepath.Join(dir, "db"), 0o700))
	return dir
}

func TestLockOneProgram(t *testing.T) {
	// "#" and "%" have a meaning in the address of a database.
	dir, other := lockFolder(t, "my #1 100% data"), lockFolder(t, "other")
	unlock, err := store.LockScans(t.Context(), dir)
	storeOK(t, err)

	if info, err := os.Stat(filepath.Join(dir, "db", "scan.lock")); err != nil || info.IsDir() {
		t.Errorf("scan.lock: %v, want a file in db", err)
	}

	started := time.Now()

	if _, err := store.LockScans(t.Context(), dir); !errors.Is(err, store.ErrScanRunning) {
		t.Errorf("second lock = %v, want ErrScanRunning", err)
	}

	if waited := time.Since(started); waited > 2*time.Second {
		t.Errorf("the second lock waited %s, want an answer at once", waited)
	}

	// Another data folder is another Almagest.
	unlockOther, err := store.LockScans(t.Context(), other)
	storeOK(t, err)
	storeOK(t, unlockOther())
	storeOK(t, unlock())
	storeOK(t, unlock())
	unlock, err = store.LockScans(t.Context(), dir)
	storeOK(t, err)
	storeOK(t, unlock())
}

func TestLockWithoutFolder(t *testing.T) {
	_, err := store.LockScans(t.Context(), filepath.Join(t.TempDir(), "nothing"))

	if err == nil || errors.Is(err, store.ErrScanRunning) || !strings.Contains(err.Error(), "scan.lock") {
		t.Errorf("lock = %v, want an error with the name of the file", err)
	}
}

// TestLockHolder is not a test of its own. TestLockTwoPrograms starts this test program a second time, and only that one runs it.
func TestLockHolder(t *testing.T) {
	dir := os.Getenv("LOCK_TEST_FOLDER")

	if dir == "" {
		t.Skip("only for TestLockTwoPrograms")
	}

	if _, err := store.LockScans(context.Background(), dir); err != nil {
		t.Fatal(err)
	}

	os.Stdout.WriteString("locked\n")
	time.Sleep(time.Minute)
}

func TestLockTwoPrograms(t *testing.T) {
	dir := lockFolder(t, "data")
	other := exec.Command(os.Args[0], "-test.run", "^TestLockHolder$")
	other.Env = append(os.Environ(), "LOCK_TEST_FOLDER="+dir)
	output, err := other.StdoutPipe()
	storeOK(t, err)
	storeOK(t, other.Start())
	defer other.Process.Kill()

	if line, err := bufio.NewReader(output).ReadString('\n'); err != nil || strings.TrimSpace(line) != "locked" {
		t.Fatalf("the other program said %q, %v, want locked", line, err)
	}

	if _, err := store.LockScans(t.Context(), dir); !errors.Is(err, store.ErrScanRunning) {
		t.Errorf("lock = %v, want ErrScanRunning", err)
	}

	// Kill gives the program no chance to clean up, like a power cut.
	storeOK(t, other.Process.Kill())
	_ = other.Wait()
	unlock, err := store.LockScans(t.Context(), dir)
	storeOK(t, err)
	storeOK(t, unlock())
}
