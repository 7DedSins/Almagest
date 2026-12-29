//go:build linux

package tests

import (
	"testing"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/scan"
)

func TestScanLinuxNonUTF8NameStable(t *testing.T) {
	c, f := scanSetup(t, format.Ebook)
	name := string([]byte{'c', 'a', 'f', 0xe9}) + ".epub"
	f.write(name, "book", sourceStamp)
	first, err := scanRun(t, c, f, scan.Options{Kind: format.Ebook})

	if err != nil || first.New != 1 {
		t.Fatalf("first report = %+v, %v; want one new file", first, err)
	}

	before := storeFiles(t, c, "memory")

	if len(before) != 1 || before[0].Path != name {
		t.Fatalf("first rows = %+v, want exact non-UTF8 path %q", before, name)
	}

	second, err := scanRun(t, c, f, scan.Options{Kind: format.Ebook})
	after := storeFiles(t, c, "memory")

	if err != nil || second.Same != 1 || len(after) != 1 || after[0].ID != before[0].ID {
		t.Errorf("second report = %+v, %v, rows %+v; want Same 1 and same row id %q", second, err, after, before[0].ID)
	}
}
