package tests

import (
	"errors"
	"fmt"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/scan"
)

func TestScanFolderLimit(t *testing.T) {
	for _, count := range []int{3, 4} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			c, f := scanSetup(t, format.Ebook)
			// The library folder itself is one of the 3 or 4.
			for i := range count - 1 {
				f.mkdir(fmt.Sprintf("d%d", i))
			}

			r, err := scanRun(t, c, f, scan.Options{Kind: format.Ebook, MaxFolders: 3})
			wantErr := count == 4

			if wantErr != errors.Is(err, scan.ErrTooManyFolders) || r.Folders != 3 {
				t.Errorf("report = %+v, error = %v; want folders 3 and limit error %v", r, err, wantErr)
			}

			if got := len(f.listedDirs()); got != 3 {
				t.Errorf("listed %d folders, want 3", got)
			}
		})
	}
}
