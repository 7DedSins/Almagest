// The notices command collects the licence texts for the server build.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/notices"
)

// listedModule is the module information that go list prints for a package.
type listedModule struct {
	notices.Module
	Main    bool
	Replace *notices.Module
}

// dependencies finds the modules used to build ./cmd/almagest for the chosen system.
func dependencies() ([]notices.Module, error) {
	list := exec.Command("go", "list", "-deps", "-json=Module,Standard", "./cmd/almagest")
	list.Env = os.Environ()

	// For example, set GOARCH=arm64 for go list while this tool runs on amd64.
	for _, name := range []string{"GOOS", "GOARCH"} {
		if value, set := os.LookupEnv("NOTICES_" + name); set {
			list.Env = append(list.Env, name+"="+value)
		}
	}

	list.Stderr = os.Stderr
	data, err := list.Output()

	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}

	return readModules(bytes.NewReader(data))
}

// readModules reads one JSON object per package and keeps each dependency once.
func readModules(in io.Reader) ([]notices.Module, error) {
	decoder := json.NewDecoder(in)
	seen := make(map[string]bool)
	var modules []notices.Module

	for {
		var pkg struct {
			Module   *listedModule
			Standard bool
		}

		err := decoder.Decode(&pkg)

		if err == io.EOF {
			return modules, nil
		}

		if err != nil {
			return nil, fmt.Errorf("read go list output: %w", err)
		}

		module := pkg.Module

		if pkg.Standard || module == nil || module.Main || seen[module.Path] {
			continue
		}

		item := module.Module

		// A replacement supplies the files and version. The original path still names the dependency.
		if module.Replace != nil {
			item.Dir = module.Replace.Dir
			item.Version = module.Replace.Version
		}

		seen[item.Path] = true
		modules = append(modules, item)
	}
}

// run writes server.txt once it has read all of the licences.
func run(args []string) error {
	flags := flag.NewFlagSet("notices", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	out := flags.String("out", "", "path to write the licence notices")

	if err := flags.Parse(args); err != nil {
		return err
	}

	if *out == "" {
		return errors.New("-out is required")
	}

	modules, err := dependencies()

	if err != nil {
		return err
	}

	env := exec.Command("go", "env", "GOROOT")
	env.Stderr = os.Stderr
	root, err := env.Output()

	if err != nil {
		return fmt.Errorf("go env GOROOT: %w", err)
	}

	var notice bytes.Buffer

	if err := notices.Write(&notice, strings.TrimSpace(string(root)), modules); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}

	return os.WriteFile(*out, notice.Bytes(), 0o644)
}

// main prints "notices: ..." and exits 1 if the file could not be made.
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "notices: %v\n", err)
		os.Exit(1)
	}
}
