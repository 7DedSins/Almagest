package tests

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRestart(t *testing.T) {
	exe := filepath.Join(testDir(t), "almagest")

	if runtime.GOOS == "windows" {
		exe += ".exe"
	}

	buildCtx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	build := exec.CommandContext(buildCtx, "go", "build", "-o", exe, "./cmd/almagest")
	build.Dir = ".."

	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	dataDir, workDir := testDir(t), testDir(t)
	ln := loopbackListener(t)
	addr := ln.Addr().String()

	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}

	for _, applied := range []string{`["0000_empty","0001_init","0002_catalog","0003_reading","0004_accounts","0005_browse","0006_library_origin","0007_account_email","0008_folders"]`, "null"} {
		env := almagestEnv(addr, dataDir)
		cmd := exec.Command(exe, "serve")
		cmd.Dir, cmd.Env = workDir, env
		stderr, err := cmd.StderrPipe()

		if err != nil {
			t.Fatal(err)
		}

		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { cmd.Process.Kill() })
		serving := make(chan struct{}, 1)
		done := make(chan restartResult, 1)
		go readRestartLog(cmd, stderr, serving, done)
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()

		select {
		case <-serving:
		case result := <-done:
			t.Fatalf("serve exited before listening: %v\n%s", result.err, result.log)
		case <-timer.C:
			t.Fatal("timed out waiting for the serving log")
		}

		client := &http.Client{Timeout: 2 * time.Second}
		resp, err := client.Get("http://" + addr + "/readyz")
		defer client.CloseIdleConnections()

		if err != nil {
			t.Fatal(err)
		}

		resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("readyz = %s, want 200", resp.Status)
		}

		if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("readyz X-Content-Type-Options = %q, want nosniff", got)
		}

		page, err := client.Get("http://" + addr + "/library/1")

		if err != nil {
			t.Fatal(err)
		}

		pageBody, err := io.ReadAll(page.Body)
		page.Body.Close()

		if err != nil {
			t.Fatal(err)
		}

		if media, csp := page.Header.Get("Content-Type"), page.Header.Get(cspHeader); page.StatusCode != http.StatusOK ||
			media != htmlType || !strings.Contains(csp, "'sha256-") {
			t.Fatalf("library page = %s, Content-Type = %q, CSP = %q, want 200 HTML with a script hash", page.Status, media, csp)
		}

		assetDir, err := client.Get("http://" + addr + "/_app/immutable/")

		if err != nil {
			t.Fatal(err)
		}

		assetDir.Body.Close()

		if csp := assetDir.Header.Get(cspHeader); assetDir.StatusCode != http.StatusNotFound || csp != strictCSP {
			t.Fatalf("immutable directory = %s, CSP = %q, want 404 and %q", assetDir.Status, csp, strictCSP)
		}

		debug, err := client.Get("http://" + addr + "/debug/pprof/")

		if err != nil {
			t.Fatal(err)
		}

		debugBody, err := io.ReadAll(debug.Body)
		debug.Body.Close()

		if err != nil {
			t.Fatal(err)
		}

		if debug.StatusCode != http.StatusOK || !bytes.Equal(debugBody, pageBody) {
			t.Fatalf("debug path = %s, want the same app fallback as /library/1", debug.Status)
		}

		if output, err := runAlmagest(t, exe, workDir, env, "healthcheck"); err != nil {
			t.Fatalf("healthcheck: %v\n%s", err, output)
		}

		log := stopAlmagest(t, cmd, done)
		checkDatabaseLog(t, log, filepath.Join(dataDir, "db", "almagest.db"), applied)
	}

	entries, err := os.ReadDir(workDir)

	if err != nil || len(entries) != 0 {
		t.Fatalf("working folder after restart: %v, %v", entries, err)
	}

	t.Run("missing data folder", func(t *testing.T) {
		missing := filepath.Join(testDir(t), "missing")
		output, err := runAlmagest(t, exe, workDir, almagestEnv(addr, missing), "serve")
		checkServeExit(t, output, err)

		if !bytes.Contains(output, []byte(missing)) {
			t.Fatalf("stderr = %s, want missing folder %s", output, missing)
		}

		if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("stat after serve = %v, want missing folder", err)
		}
	})

	t.Run("port in use", func(t *testing.T) {
		busy := loopbackListener(t)
		output, err := runAlmagest(t, exe, workDir, almagestEnv(busy.Addr().String(), dataDir), "serve")
		checkServeExit(t, output, err)
	})
}

func almagestEnv(addr, dataDir string) []string {
	var env []string

	for _, entry := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(entry), "ALMAGEST_") {
			env = append(env, entry)
		}
	}

	return append(env, "ALMAGEST_SERVER_LISTEN="+addr, "ALMAGEST_DATA_DIR="+dataDir)
}

func runAlmagest(t *testing.T, exe, dir string, env []string, arg string) ([]byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, arg)
	cmd.Dir, cmd.Env = dir, env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stderr.Bytes(), err
}

func checkServeExit(t *testing.T, output []byte, err error) {
	t.Helper()
	var exit *exec.ExitError

	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("serve exit = %v, want exit code 1\n%s", err, output)
	}
}

type restartResult struct {
	log []byte
	err error
}

type restartLog struct {
	Message string          `json:"msg"`
	Path    string          `json:"path"`
	Journal string          `json:"journal"`
	Applied json.RawMessage `json:"applied"`
}

func readRestartLog(cmd *exec.Cmd, stderr io.Reader, serving chan<- struct{}, done chan<- restartResult) {
	var log bytes.Buffer
	scanner := bufio.NewScanner(io.TeeReader(stderr, &log))

	for scanner.Scan() {
		var record restartLog

		if serving != nil && json.Unmarshal(scanner.Bytes(), &record) == nil && record.Message == "serving" {
			close(serving)
			serving = nil
		}
	}

	// Wait closes the stderr pipe, so read through its last line first.
	done <- restartResult{log: log.Bytes(), err: errors.Join(scanner.Err(), cmd.Wait())}
}

func stopAlmagest(t *testing.T, cmd *exec.Cmd, done <-chan restartResult) []byte {
	t.Helper()
	var err error

	if runtime.GOOS == "windows" {
		err = cmd.Process.Kill()
	} else {
		err = cmd.Process.Signal(syscall.SIGTERM)
	}

	if err != nil {
		t.Fatal(err)
	}

	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()

	select {
	case result := <-done:
		if runtime.GOOS != "windows" {
			var last restartLog
			lines := bytes.Split(bytes.TrimSpace(result.log), []byte("\n"))

			if result.err != nil || json.Unmarshal(lines[len(lines)-1], &last) != nil || last.Message != "stopped" {
				t.Fatalf("serve stop: %v, want exit 0 with stopped as the last log line\n%s", result.err, result.log)
			}
		}

		return result.log
	case <-timer.C:
		t.Fatal("timed out waiting for serve to stop")
		return nil
	}
}

func checkDatabaseLog(t *testing.T, log []byte, path, applied string) {
	t.Helper()

	for _, line := range bytes.Split(bytes.TrimSpace(log), []byte("\n")) {
		var record restartLog

		if json.Unmarshal(line, &record) != nil || record.Message != "database" {
			continue
		}

		if record.Path != path || record.Journal != "wal" || string(record.Applied) != applied {
			t.Fatalf("database record = %s, want path %q, journal wal, and applied %s", line, path, applied)
		}

		return
	}

	t.Fatalf("no database record in stderr\n%s", log)
}
