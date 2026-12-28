package tests

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/version"
)

func TestVersionText(t *testing.T) {
	want := "almagest dev\ncommit unknown\n" + runtime.Version() + " " + runtime.GOOS + "/" + runtime.GOARCH + "\n"

	if got := version.Text(); got != want {
		t.Fatalf("version.Text() = %q, want %q", got, want)
	}
}

func TestVersionCommand(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "almagest")

	if runtime.GOOS == "windows" {
		exe += ".exe"
	}

	buildCtx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	// -X sets a variable by its full name: the package path, a dot, then Version or Commit.
	ldflags := "-X github.com/7DedSins/Almagest/server/internal/version.Version=1.2.3 -X github.com/7DedSins/Almagest/server/internal/version.Commit=abc123"
	build := exec.CommandContext(buildCtx, "go", "build", "-ldflags", ldflags, "-o", exe, "./cmd/almagest")
	build.Dir = ".."

	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	// ALMAGEST_DATA_DIRR has one R too many. It stops "serve", but not "version".
	env := append(os.Environ(), "ALMAGEST_DATA_DIRR=/nowhere")
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, exe, "version")
	cmd.Dir, cmd.Env = t.TempDir(), env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	want := "almagest 1.2.3\ncommit abc123\n" + runtime.Version() + " " + runtime.GOOS + "/" + runtime.GOARCH + "\n"

	if err != nil || stdout.String() != want || stderr.Len() != 0 {
		t.Fatalf("version: exit %v, stdout %q, stderr %q; want stdout %q and empty stderr", err, stdout.String(), stderr.String(), want)
	}

	output, err := runAlmagest(t, exe, t.TempDir(), env, "serve")
	checkServeExit(t, output, err)

	if !bytes.Contains(output, []byte("ALMAGEST_DATA_DIRR")) {
		t.Fatalf("serve error = %s, want the misspelled setting", output)
	}
}
