// Package notices writes the licence texts that go with Almagest.
package notices

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Module names a dependency, for example modernc.org/sqlite v1.64.0, and gives its folder.
type Module struct{ Path, Version, Dir string }

// Write writes all notices. goRoot is the folder of Go itself, for example "/usr/local/go".
func Write(out io.Writer, goRoot string, modules []Module) error {
	if len(modules) == 0 {
		return fmt.Errorf("no modules to write notices for")
	}

	var notice bytes.Buffer
	notice.WriteString("Almagest contains these packages. Each one is used under its own licence.\n")
	writeTitle(&notice, "The Go standard library")

	if err := writeFile(&notice, goRoot, "LICENSE"); err != nil {
		return err
	}

	// Go can come without a PATENTS file. Other errors still matter.
	if err := writeFile(&notice, goRoot, "PATENTS"); err != nil && !os.IsNotExist(err) {
		return err
	}

	sorted := slices.Clone(modules)
	// For example, github.com sorts before modernc.org.
	slices.SortFunc(sorted, func(a, b Module) int {
		return strings.Compare(a.Path, b.Path)
	})

	for _, module := range sorted {
		if err := writeModule(&notice, module); err != nil {
			return fmt.Errorf("%s: %w", module.Path, err)
		}
	}

	// The writer only gets data after the last licence has been read.
	_, err := notice.WriteTo(out)
	return err
}

// writeModule adds the title and files for a module such as modernc.org/sqlite.
func writeModule(out *bytes.Buffer, module Module) error {
	// ReadDir lists only this folder and sorts the entries by name.
	entries, err := os.ReadDir(module.Dir)

	if err != nil {
		return err
	}

	writeTitle(out, strings.TrimSpace(module.Path+" "+module.Version))
	hasLicence := false

	for _, entry := range entries {
		name := strings.ToUpper(entry.Name())

		if !entry.Type().IsRegular() || strings.HasSuffix(name, ".GO") {
			continue
		}

		licence := strings.HasPrefix(name, "LICENSE") ||
			strings.HasPrefix(name, "LICENCE") || strings.HasPrefix(name, "COPYING")

		if !licence && !strings.HasPrefix(name, "NOTICE") && !strings.HasPrefix(name, "PATENTS") {
			continue
		}

		if err := writeFile(out, module.Dir, entry.Name()); err != nil {
			return err
		}

		hasLicence = hasLicence || licence
	}

	if !hasLicence {
		return fmt.Errorf("no LICENSE, LICENCE or COPYING file")
	}

	return nil
}

// writeTitle puts a section name between two lines of 80 equals signs.
func writeTitle(out *bytes.Buffer, title string) {
	line := strings.Repeat("=", 80)
	fmt.Fprintf(out, "\n%s\n%s\n%s\n", line, title, line)
}

// writeFile adds a heading such as "--- LICENSE ---" and the file text.
func writeFile(out *bytes.Buffer, dir, name string) error {
	data, err := os.ReadFile(filepath.Join(dir, name))

	if err != nil {
		return err
	}

	// Windows uses "\r\n" and some older files use "\r". Write both as "\n".
	body := strings.ReplaceAll(string(data), "\r\n", "\n")
	body = strings.TrimRight(strings.ReplaceAll(body, "\r", "\n"), "\n")
	fmt.Fprintf(out, "\n--- %s ---\n\n", name)

	if body != "" {
		out.WriteString(body + "\n")
	}

	return nil
}
