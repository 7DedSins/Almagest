package tests

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// loadLibraries reads a settings file. ROOT in the text becomes a full path of this system, for example "/library" or "D:\library".
func loadLibraries(t *testing.T, text string) (config.Config, string, error) {
	t.Helper()
	cleanAlmagestEnv(t)
	root := filepath.Join(testDir(t), "library")
	path := writeConfig(t, strings.ReplaceAll(text, "ROOT", root))
	t.Setenv("ALMAGEST_CONFIG", path)
	cfg, err := config.Load()

	if err != nil {
		// The message begins with the settings file. The rest is the same on every computer.
		rest, found := strings.CutPrefix(err.Error(), path+": ")

		if !found {
			t.Errorf("error %q does not begin with the settings file", err)
		}

		// %q writes a backslash twice.
		return cfg, root, errorText(strings.ReplaceAll(rest, strings.ReplaceAll(root, `\`, `\\`), "ROOT"))
	}

	return cfg, root, nil
}

type errorText string

func (e errorText) Error() string { return string(e) }

const fullSettings = `
libraries:
  - id: novels
    name: My Novels
    kind: ebooks
    text_files: true
    folders:
      - ROOT/Novels/
  - id: listening
    kind: audiobooks
    sort_by: books
    folders:
      - ROOT/Audio
      - id: cloud
        path: ROOT/pikpak/Audio
        storage: pikpak
      - {id: nas, path: ROOT/nas, storage: nas}
storages:
  pikpak:
    speed: slow
    type: fuse.rclone
    scan: off
  nas:
    speed: fast
  plain: {}
scan: daily 02:05
`

func TestLibrariesFullFile(t *testing.T) {
	cfg, root, err := loadLibraries(t, fullSettings)

	if err != nil {
		t.Fatal(err)
	}

	storeWant(t, cfg.Libraries, []config.Library{
		{ID: "novels", Name: "My Novels", SortBy: "folders", Kind: format.Ebook, TextFiles: true, Folders: []config.Folder{{ID: "novels", Path: filepath.Join(root, "Novels")}}},
		{ID: "listening", Name: "listening", SortBy: "books", Kind: format.Audiobook, Folders: []config.Folder{
			// The folder without an id keeps the id of the library, also beside new ones.
			{ID: "listening", Path: filepath.Join(root, "Audio")},
			{ID: "listening/cloud", Path: filepath.Join(root, "pikpak", "Audio"), Storage: "pikpak"},
			{ID: "listening/nas", Path: filepath.Join(root, "nas"), Storage: "nas"},
		}},
	})
	storeWant(t, cfg.Storages, map[string]config.Storage{
		"pikpak": {Profile: source.ProfileSlow, Type: "fuse.rclone", Scan: &config.Schedule{}},
		"nas":    {Profile: source.ProfileLocal},
		"plain":  {Profile: source.ProfileSlow},
	})
	daily := config.Schedule{Daily: true, Hour: 2, Minute: 5}
	storeWant(t, cfg.Scan, daily)

	for i, want := range []config.Schedule{daily, {}, daily} {
		storeWant(t, cfg.ScheduleOf(cfg.Libraries[1].Folders[i]), want)
	}
}

func TestLibrariesNone(t *testing.T) {
	cfg, _, err := loadLibraries(t, "server:\n  listen: :9090\n")

	if err != nil || cfg.Libraries != nil || !cfg.Scan.Off() || cfg.Listen != ":9090" || cfg.DataDir != "/data" {
		t.Errorf("Load = %+v, %v, want no libraries and no scan", cfg, err)
	}
}

// TestLibrariesMayShareFolders: one folder can hold ebooks and audiobooks, each for its own library.
func TestLibrariesMayShareFolders(t *testing.T) {
	_, _, err := loadLibraries(t, "libraries:\n  - {id: a, kind: ebooks, folders: [ROOT/x]}\n  - {id: b, kind: audiobooks, folders: [ROOT/x, {id: c, path: ROOT/xy}]}\n")

	if err != nil {
		t.Error(err)
	}
}

func TestLibrariesMistakes(t *testing.T) {
	long := strings.Repeat("x", 41)
	// lib is a library with one line that a row can change.
	lib := func(lines string) string { return "libraries:\n  - id: novels\n    kind: ebooks\n" + lines }

	for _, row := range []struct{ name, text, want string }{
		{"id with capitals", "libraries: [{id: My Books, kind: ebooks, folders: [ROOT]}]", `library id "My Books" may only have a-z, 0-9 and "-", at most 40 characters`},
		{"id with a capital", "libraries: [{id: Books, kind: ebooks, folders: [ROOT]}]", `library id "Books" may only have a-z, 0-9 and "-", at most 40 characters`},
		{"id with _", "libraries: [{id: my_books, kind: ebooks, folders: [ROOT]}]", `library id "my_books" may only have a-z, 0-9 and "-", at most 40 characters`},
		{"id too long", "libraries: [{id: " + long + ", kind: ebooks, folders: [ROOT]}]", `library id "` + long + `" may only have a-z, 0-9 and "-", at most 40 characters`},
		{"id begins with -", "libraries: [{id: -a, kind: ebooks, folders: [ROOT]}]", `library id "-a" may only have a-z, 0-9 and "-", at most 40 characters`},
		{"no id", "libraries: [{id: a, kind: ebooks, folders: [ROOT]}, {kind: ebooks}]", "library 2 has no id"},
		{"same id", "libraries: [{id: a, kind: ebooks, folders: [ROOT]}, {id: a, kind: ebooks, folders: [ROOT]}]", `two libraries have the id "a"`},
		{"wrong kind", "libraries: [{id: a, kind: comics, folders: [ROOT]}]", `library "a": kind must be ebooks or audiobooks, not "comics"`},
		{"no kind", "libraries: [{id: a, folders: [ROOT]}]", `library "a": kind must be ebooks or audiobooks, not ""`},
		{"wrong order", lib("    sort_by: title\n    folders: [ROOT]"), `library "novels": sort_by must be folders or books`},
		{"no folders", lib(""), `library "novels" has no folders`},
		{"empty path", lib("    folders: [{id: x}]"), `library "novels": a folder has no path`},
		{"short path", lib("    folders: [books]"), `library "novels": folder "books" must be a full path`},
		{"folder id", lib("    folders: [{id: X/Y, path: ROOT}]"), `folder id "X/Y" may only have a-z, 0-9 and "-", at most 40 characters`},
		{"two without id", lib("    folders: [ROOT/a, {path: ROOT/b}]"), `library "novels" has two folders without an id. Leave the old one as it is and give the new one an id, for example "id: disk"`},
		{"same folder id", lib("    folders: [{id: x, path: ROOT/a}, {id: x, path: ROOT/b}]"), `library "novels" has two folders with the id "x"`},
		{"unknown storage", lib("    folders: [{path: ROOT/a, storage: pikpak}]"), `library "novels": there is no storage "pikpak" under storages`},
		{"wrong speed", "storages: {pikpak: {speed: medium}}", `storage "pikpak": speed must be slow or fast, not "medium"`},
		{"wrong type", "storages: {pikpak: {type: a b}}", `storage "pikpak": type "a b" is not a kind of storage. An example is fuse.rclone`},
		{"path as type", "storages: {pikpak: {type: /mnt}}", `storage "pikpak": type "/mnt" is not a kind of storage. An example is fuse.rclone`},
		{"storage name", "storages: {Pik Pak: {}}", `storage name "Pik Pak" may only have a-z, 0-9 and "-", at most 40 characters`},
		{"storage time", "storages: {pikpak: {scan: sometimes}}", `storage "pikpak": "sometimes" is not a time to scan. Use "off", "every 6h" or "daily 02:00"`},
		{"time", "scan: every 5m", `scan: "every 5m" is too often. The shortest is "every 15m"`},
		{"unknown word", "scann: off", `line 1: unknown setting "scann"`},
		{"unknown word in library", lib("    folder: ROOT"), `line 4: unknown setting "folder"`},
		{"unknown word in folder", lib("    folders:\n      - ROOT/a\n      - id: x\n        pth: ROOT/b"), `line 7: unknown setting "pth"`},
		{"unknown word in storage", "storages:\n  pikpak:\n    typ: x", `line 3: unknown setting "typ"`},
		{"folder is nothing", lib("    folders:\n      - ROOT/a\n      -"), "line 6: a folder is a path, or a mapping with path"},
		{"folder is a list", lib("    folders:\n      - [ROOT]"), "line 5: a folder is a path, or a mapping with path"},
	} {
		t.Run(row.name, func(t *testing.T) {
			_, _, err := loadLibraries(t, row.text)

			if err == nil || err.Error() != row.want {
				t.Errorf("error = %v\nwant    %s", err, row.want)
			}
		})
	}
}

func TestLibrariesNestedFolders(t *testing.T) {
	for _, row := range []struct {
		first, second string
		inner, outer  string // Empty when the two are fine.
	}{
		{"a", "a/b", "a/b", "a"}, {"a/b/c", "a", "a/b/c", "a"}, {"a", "a/", "a", "a"}, {"a", "a/../a", "a", "a"}, {"a/b", "a/bc", "", ""}, {"a", "..a", "", ""},
		// "..a" is an ordinary name and does not lead out of the folder.
		{"a", "a/..a", "a/..a", "a"},
	} {
		_, _, err := loadLibraries(t, "libraries: [{id: n, kind: ebooks, folders: [ROOT/"+row.first+", {id: x, path: ROOT/"+row.second+"}]}]")
		got := ""

		if err != nil {
			// On Windows the message has two backslashes for each one.
			got = strings.ReplaceAll(err.Error(), `\\`, "/")
		}

		want := ""

		if row.inner != "" {
			want = `library "n": folder "ROOT/` + row.inner + `" lies inside "ROOT/` + row.outer + `". Every book would be listed twice`
		}

		if got != want {
			t.Errorf("%s and %s: error = %q, want %q", row.first, row.second, got, want)
		}
	}
}

func TestScheduleTexts(t *testing.T) {
	for text, want := range map[string]config.Schedule{
		"off": {}, "every 6h": {Every: 6 * time.Hour}, " every   90m ": {Every: 90 * time.Minute}, "every 15m": {Every: 15 * time.Minute},
		"daily 02:00": {Daily: true, Hour: 2}, "daily 23:59": {Daily: true, Hour: 23, Minute: 59}, "daily 00:00": {Daily: true},
	} {
		got, err := config.ParseSchedule(text)

		if err != nil || got != want || got.Off() != (text == "off") {
			t.Errorf("%q = %+v, %v, want %+v", text, got, err, want)
		}
	}

	for _, text := range []string{"", "never", "6h", "every", "every day", "every 6h now", "every -6h", "every 14m59s", "daily", "daily 2:00", "daily 24:00", "daily 02:60", "daily 0200", "daily +2:00", "daily 02:00 UTC", "Every 6h"} {
		if got, err := config.ParseSchedule(text); err == nil {
			t.Errorf("%q = %+v, want an error", text, got)
		}
	}
}

func TestScheduleNext(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")

	if err != nil {
		t.Skip("this computer has no list of time zones")
	}

	at := func(text string) time.Time {
		moment, err := time.ParseInLocation("2006-01-02 15:04", text, berlin)
		storeOK(t, err)
		return moment
	}

	every, daily := config.Schedule{Every: 6 * time.Hour}, config.Schedule{Daily: true, Hour: 2, Minute: 30}

	for _, row := range []struct {
		name      string
		schedule  config.Schedule
		last, now string
		want      string
	}{
		{"every, on time", every, "2026-12-29 08:00", "2026-12-29 09:00", "2026-12-29 14:00"},
		{"every, missed", every, "2026-12-28 08:00", "2026-12-29 09:00", "2026-12-29 09:00"},
		{"every, never scanned", every, "", "2026-12-29 09:00", "2026-12-29 09:00"},
		{"every, clock jumped back", every, "2027-12-29 08:00", "2026-12-29 09:00", "2026-12-29 15:00"},
		{"daily, today", daily, "", "2026-12-29 01:00", "2026-12-29 02:30"},
		{"daily, exactly now", daily, "", "2026-12-29 02:30", "2026-12-30 02:30"},
		{"daily, missed", daily, "2026-12-20 02:30", "2026-12-29 09:00", "2026-12-30 02:30"},
		{"daily, end of the year", daily, "", "2026-12-31 09:00", "2027-01-01 02:30"},
		// In Berlin, 25 October 2026 has 25 hours and 28 March 2027 has 23. A step of 24 hours would be wrong on both.
		{"daily, long day", daily, "", "2026-10-25 12:00", "2026-10-26 02:30"},
		{"daily, before a long day", daily, "", "2026-10-24 12:00", "2026-10-25 02:30"},
		{"daily, after a short day", daily, "", "2027-03-28 12:00", "2027-03-29 02:30"},
	} {
		var last time.Time

		if row.last != "" {
			last = at(row.last)
		}

		if got := row.schedule.Next(last, at(row.now)); !got.Equal(at(row.want)) {
			t.Errorf("%s: next = %s, want %s", row.name, got, row.want)
		}
	}

	if got := (config.Schedule{}).Next(at("2026-12-29 08:00"), at("2026-12-29 09:00")); !got.IsZero() {
		t.Errorf("off: next = %s, want never", got)
	}
}

func novelsSetting(id, name, path string) store.LibrarySetting {
	return store.LibrarySetting{ID: id, Name: name, Kind: format.Ebook, Sources: []store.SourceSetting{{ID: id, Path: path}}}
}

func TestApplySettings(t *testing.T) {
	db, c := storeTestDB(t, testDir(t))
	defer db.Close()
	ctx := t.Context()
	storeOK(t, c.ApplySettings(ctx, []store.LibrarySetting{novelsSetting("novels", "Novels", `/a "b"\c`), novelsSetting("old", "Old", "/old")}))
	storeSave(t, c, "novels", []store.FoundFile{{Path: "a.epub", Tag: "a", Format: "EPUB"}}, store.SaveResult{New: 1})
	storeOK(t, c.FinishScan(ctx, "novels", store.ScanEnd{State: "OK", Good: true, At: sourceStamp}))
	files := storeFiles(t, c, "novels")
	first, err := c.Sources(ctx, "novels")
	storeOK(t, err)
	storeWant(t, first, []store.Source{{ID: "novels", LibraryID: "novels", Driver: "fs", DisplayName: `/a "b"\c`, Settings: `{"root":"/a \"b\"\\c"}`,
		State: "OK", LastGoodScanAt: sourceStamp, LastFileCount: 1}})

	// Another name, another disk and a second folder. "old" is not in the file any more.
	second := novelsSetting("novels", "My Novels", "/b")
	second.Sources = append(second.Sources, store.SourceSetting{ID: "novels/disk", Path: "/c"})

	for range 2 {
		storeOK(t, c.ApplySettings(ctx, []store.LibrarySetting{second}))
	}

	libraries, err := c.Libraries(ctx)
	storeOK(t, err)

	if len(libraries) != 2 || libraries[0].ID != "novels" || libraries[0].Name != "My Novels" || libraries[1].ID != "old" || libraries[1].Name != "Old" || libraries[0].CreatedAt.IsZero() {
		t.Errorf("libraries = %+v, want the renamed one and the old one", libraries)
	}

	sources, err := c.Sources(ctx, "novels")
	storeOK(t, err)
	want := first[0]
	want.DisplayName, want.Settings = "/b", `{"root":"/b"}`
	storeWant(t, sources, []store.Source{want, {ID: "novels/disk", LibraryID: "novels", Driver: "fs", DisplayName: "/c", Settings: `{"root":"/c"}`, State: "NEVER_SCANNED"}})
	storeWant(t, storeFiles(t, c, "novels"), files)
	old, err := c.Sources(ctx, "old")
	storeOK(t, err)
	storeWant(t, len(old), 1)
}

func TestApplySettingsRefusals(t *testing.T) {
	db, c := storeTestDB(t, testDir(t))
	defer db.Close()
	ctx := t.Context()
	storeOK(t, c.ApplySettings(ctx, []store.LibrarySetting{novelsSetting("novels", "Novels", "/a"), novelsSetting("empty", "Empty", "/b")}))
	storeSave(t, c, "novels", []store.FoundFile{{Path: "a.epub", Tag: "a", Format: "EPUB"}}, store.SaveResult{New: 1})
	audio := novelsSetting("novels", "Changed", "/changed")
	audio.Kind = format.Audiobook
	stolen := novelsSetting("thief", "Thief", "/t")
	stolen.Sources[0].ID = "novels"

	for want, bad := range map[string]store.LibrarySetting{
		`library "novels" already has files, so its kind cannot change`: audio,
		`folder "novels" already belongs to library "novels"`:           stolen,
		"": novelsSetting("nameless", "", "/x"),
	} {
		// The good one comes first. It must not be saved either.
		err := c.ApplySettings(ctx, []store.LibrarySetting{novelsSetting("good", "Good", "/g"), bad})

		if err == nil || want != "" && err.Error() != want {
			t.Errorf("error = %v, want %q", err, want)
		}

		libraries, err := c.Libraries(ctx)
		storeOK(t, err)
		names := []string{}

		for _, l := range libraries {
			names = append(names, l.Name)
		}

		if !reflect.DeepEqual(names, []string{"Empty", "Novels"}) {
			t.Errorf("libraries = %v, want no change", names)
		}
	}

	for _, bad := range []store.LibrarySetting{novelsSetting("", "x", "/x"), novelsSetting("x", "x", ""), {ID: "x", Name: "x", Kind: "COMICS"}} {
		if err := c.ApplySettings(ctx, []store.LibrarySetting{bad}); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}

	// Without files, a mistake in the kind can still be repaired.
	empty := novelsSetting("empty", "Empty", "/b")
	empty.Kind = format.Audiobook
	storeOK(t, c.ApplySettings(ctx, []store.LibrarySetting{empty}))
	libraries, err := c.Libraries(ctx)
	storeOK(t, err)
	storeWant(t, libraries[0].Kind, format.Audiobook)
}
