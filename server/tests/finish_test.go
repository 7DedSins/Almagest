package tests

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/store"
)

func TestFinishScanStatesAndGoodCounts(t *testing.T) {
	db, c := storeTestDB(t, t.TempDir())
	defer db.Close()
	library, err := c.AddLibrary(t.Context(), "Library", format.Ebook)
	storeOK(t, err)
	storeTestSource(t, c, library.ID, "s")
	storeSave(t, c, "s", []store.FoundFile{{Path: "a.epub", Tag: "a", Format: "EPUB"}, {Path: "b.epub", Tag: "b", Format: "EPUB"}}, store.SaveResult{New: 2})
	files := storeFiles(t, c, "s")
	stamp := time.Date(2026, 12, 29, 3, 4, 5, 0, time.UTC)
	// The first scan is good. The other three are not, so they keep its time and its count.
	for i, state := range []string{"OK", "DEGRADED", "STALE", "UNREACHABLE"} {
		err := c.FinishScan(t.Context(), "s", store.ScanEnd{State: state, Detail: "detail", Good: i == 0, At: stamp.AddDate(0, 0, i)})
		storeOK(t, err)
		sources, err := c.Sources(t.Context(), library.ID)
		storeOK(t, err)
		want := store.Source{ID: "s", LibraryID: library.ID, Driver: "fs", DisplayName: "s", Settings: "{}", State: state, StateDetail: "detail"}
		want.LastGoodScanAt, want.LastFileCount = stamp, 2
		storeWant(t, sources, []store.Source{want})
	}

	storeWant(t, storeFiles(t, c, "s"), files)
}

// finishFiles makes the source "s" with the files a, b, c and d: two present, one absent once and one missing.
func finishFiles(t *testing.T) (*store.Catalog, string, []store.File) {
	t.Helper()
	db, c := storeTestDB(t, t.TempDir())
	t.Cleanup(func() { db.Close() })
	library, err := c.AddLibrary(t.Context(), "Library", format.Ebook)
	storeOK(t, err)
	storeTestSource(t, c, library.ID, "s")
	storeTestSource(t, c, library.ID, "other")
	var page []store.FoundFile

	for _, name := range []string{"a", "b", "c", "d"} {
		page = append(page, store.FoundFile{Path: name + ".epub", Size: 5, ModTime: sourceStamp, Tag: name, Format: "EPUB"})
	}

	storeSave(t, c, "s", page, store.SaveResult{New: 4})
	storeSave(t, c, "other", page, store.SaveResult{New: 4})
	files := storeFiles(t, c, "s")
	storeOK(t, c.FinishScan(t.Context(), "s", store.ScanEnd{State: "OK", Good: true, At: sourceStamp, Absent: []string{files[2].ID}, Missing: []string{files[3].ID}}))
	files[2].Presence, files[3].Presence = "ABSENT_ONCE", "MISSING"
	// Every other column is as before.
	storeWant(t, storeFiles(t, c, "s"), files)
	return c, library.ID, files
}

func TestFinishScanMarks(t *testing.T) {
	c, libraryID, files := finishFiles(t)
	others := storeFiles(t, c, "other")
	// A file can become missing from both other states. "\xe9" is not valid UTF-8 and may stand in the name of a folder.
	storeOK(t, c.FinishScan(t.Context(), "s", store.ScanEnd{State: "DEGRADED", Detail: "caf\xe9", Good: true, At: sourceStamp, Missing: []string{files[1].ID, files[2].ID}}))
	files[1].Presence, files[2].Presence = "MISSING", "MISSING"
	storeWant(t, storeFiles(t, c, "s"), files)
	storeWant(t, storeFiles(t, c, "other"), others)
	sources, err := c.Sources(t.Context(), libraryID)
	storeOK(t, err)

	// "other" comes before "s".
	if got := sources[1]; got.LastFileCount != 1 || got.StateDetail != "caf\uFFFD" {
		t.Errorf("source = %+v, want 1 present file and a readable detail", got)
	}

	storeOK(t, c.FinishScan(t.Context(), "s", store.ScanEnd{State: "OK", Good: true, At: sourceStamp}))
	sources, err = c.Sources(t.Context(), libraryID)
	storeOK(t, err)
	storeWant(t, sources[1].StateDetail, "")
}

func TestFinishScanRefusals(t *testing.T) {
	c, libraryID, files := finishFiles(t)
	foreign := storeFiles(t, c, "other")[0].ID
	before, err := c.Sources(t.Context(), libraryID)
	storeOK(t, err)
	present, absent, missing := files[0].ID, files[2].ID, files[3].ID

	for name, end := range map[string]store.ScanEnd{
		"wrong state":              {State: "NEVER_SCANNED", Good: true},
		"absent but not good":      {State: "STALE", Absent: []string{present}},
		"missing but not good":     {State: "STALE", Missing: []string{present}},
		"absent, other source":     {State: "DEGRADED", Good: true, Absent: []string{present, foreign}},
		"missing, other source":    {State: "DEGRADED", Good: true, Missing: []string{present, foreign}},
		"absent for a second time": {State: "DEGRADED", Good: true, Absent: []string{present, absent}},
		"absent, already missing":  {State: "DEGRADED", Good: true, Absent: []string{present, missing}},
		"missing, already missing": {State: "DEGRADED", Good: true, Missing: []string{present, missing}},
		"unknown file":             {State: "DEGRADED", Good: true, Absent: []string{present}, Missing: []string{"nobody"}},
	} {
		err := c.FinishScan(t.Context(), "s", end)

		if err == nil || end.Good && end.State == "DEGRADED" && !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: error = %v, want a refusal", name, err)
		}

		// The first id in each list was good. It must not be marked either.
		storeWant(t, storeFiles(t, c, "s"), files)
		after, err := c.Sources(t.Context(), libraryID)
		storeOK(t, err)
		storeWant(t, after, before)
	}

	if err := c.FinishScan(t.Context(), "nobody", store.ScanEnd{State: "OK", Good: true}); !errors.Is(err, store.ErrNotFound) || !strings.Contains(err.Error(), "nobody") {
		t.Errorf("unknown source = %v, want ErrNotFound with its name", err)
	}
}
