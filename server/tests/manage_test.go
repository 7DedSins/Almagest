package tests

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// manageTest is a server whose owner may add libraries below the folder root. The library "file" comes from the settings file.
type manageTest struct {
	*apiTest
	root, anna, bob string
	cfg             config.Config
	service         *library.Service
}

func newManageTest(t *testing.T) *manageTest {
	t.Helper()
	root := filepath.Join(testDir(t), "library")

	for _, folder := range []string{"Novels/Herbert", "Audio", "filed", ".hidden", "#recycle", "b", "A"} {
		storeOK(t, os.MkdirAll(filepath.Join(root, filepath.FromSlash(folder)), 0o755))
	}

	storeOK(t, os.WriteFile(filepath.Join(root, "Novels", "dune.epub"), []byte(goodBook), 0o644))
	storeOK(t, os.WriteFile(filepath.Join(root, "file.txt"), nil, 0o644))
	// A folder beside the root with a name that begins the same.
	storeOK(t, os.MkdirAll(root+"2/secret", 0o755))
	m := &manageTest{apiTest: newSignInTest(t), root: root}
	m.cfg = config.Config{LibraryRoots: []string{root}, Libraries: []config.Library{
		{ID: "file", Name: "From the file", Kind: "EBOOK", Folders: []config.Folder{{ID: "file", Path: filepath.Join(root, "filed")}}},
	}}
	m.addUser(t, "u2", "Bob", "reader")
	m.anna, _ = m.token(t, "Anna", "phone")
	m.bob, _ = m.token(t, "Bob", "phone")
	m.start(t)
	return m
}

// start begins the program again, on the same data.
func (m *manageTest) start(t *testing.T) {
	t.Helper()
	service, err := library.New(t.Context(), m.cfg, m.catalog, m.dataDir, library.Options{Logger: slog.New(slog.NewJSONHandler(m.log, nil)), Events: m.options.Events})
	storeOK(t, err)
	t.Cleanup(service.Wait)
	m.service = service
	m.useLibraries(service)
}

func (m *manageTest) ask(method, path, body string) *httptest.ResponseRecorder {
	return m.send(method, path, body, "Authorization", m.anna)
}

func (m *manageTest) in(parts ...string) string {
	return filepath.Join(append([]string{m.root}, parts...)...)
}

func text(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}

// add adds a library and gives its id.
func (m *manageTest) add(t *testing.T, name, kind, path string) string {
	t.Helper()
	w := m.ask("POST", "/api/v1/libraries", text(map[string]any{"name": name, "kind": kind, "path": path}))
	var got struct{ ID string }

	if w.Code != 201 {
		t.Fatalf("adding %s = %d %s", path, w.Code, w.Body)
	}

	storeOK(t, json.Unmarshal(w.Body.Bytes(), &got))
	return got.ID
}

// names gives the libraries as "Name(id of its folder)*", with * for one that can be changed here.
func (m *manageTest) names(t *testing.T) string {
	t.Helper()
	var got struct {
		Items []struct {
			Name     string
			Editable bool
		}
	}
	storeOK(t, json.Unmarshal(m.ask("GET", "/api/v1/libraries", "").Body.Bytes(), &got))
	var names []string

	for _, l := range got.Items {
		if l.Editable {
			l.Name += "*"
		}

		names = append(names, l.Name)
	}

	return strings.Join(names, ", ")
}

// scan scans everything and gives the names of the libraries, one for each folder.
func (m *manageTest) scan(t *testing.T) string {
	t.Helper()
	var names []string
	storeOK(t, m.service.Scan(t.Context(), library.Request{}, library.Watch{Scanned: func(r library.Result) {
		storeOK(t, r.Err)
		names = append(names, r.Library.Name)
	}}))
	return strings.Join(names, ", ")
}

func TestAddLibrary(t *testing.T) {
	m := newManageTest(t)
	storeWant(t, m.names(t), "From the file")
	id := m.add(t, "Novels", "EBOOK", m.in("Novels"))
	w := m.ask("GET", "/api/v1/libraries/"+id, "")
	var got struct {
		ID, Name, Kind string
		Books          int
		Editable       bool
		Sources        []struct{ ID, State, Path string }
	}
	storeOK(t, json.Unmarshal(w.Body.Bytes(), &got))

	if got.Name != "Novels" || got.Kind != "EBOOK" || got.Books != 0 || !got.Editable || len(got.Sources) != 1 || got.Sources[0].State != "NEVER_SCANNED" || got.Sources[0].Path != m.in("Novels") {
		t.Errorf("the new library = %s", w.Body)
	}

	// It is scanned like the others, also after a restart.
	m.scan(t)
	counts, err := m.catalog.CountBooks(t.Context())
	storeOK(t, err)
	storeWant(t, counts[id], 1)
	m.start(t)
	storeWant(t, m.names(t), "From the file, Novels*")
	storeOK(t, os.WriteFile(m.in("Novels", "emma.epub"), []byte(goodBook+"x"), 0o644))
	m.scan(t)
	counts, err = m.catalog.CountBooks(t.Context())
	storeOK(t, err)
	storeWant(t, counts[id], 2)

	if log := m.log.String(); !strings.Contains(log, "library added") || strings.Contains(log, "Novels") {
		t.Errorf("log = %s, want the event without a name or path", log)
	}
}

func TestAddLibraryRefused(t *testing.T) {
	m := newManageTest(t)
	m.add(t, "Novels", "EBOOK", m.in("Novels"))
	try := func(name, kind, path string) *httptest.ResponseRecorder {
		return m.ask("POST", "/api/v1/libraries", text(map[string]any{"name": name, "kind": kind, "path": path}))
	}

	for path, want := range map[string]struct {
		code    int
		problem string
	}{
		"": {422, "folder-place"}, "Novels": {422, "folder-place"}, filepath.Dir(m.root): {422, "folder-place"}, m.root + "2": {422, "folder-place"}, m.root + "2/secret": {422, "folder-place"},
		m.in() + "/../library2/secret": {422, "folder-place"}, m.in() + "/A/../b": {422, "folder-place"}, m.dataDir: {422, "folder-place"}, m.in("gone"): {422, "folder-missing"}, m.in("file.txt"): {422, "folder-missing"},
		m.in("Novels"): {409, "folder-used"}, m.in("Novels", "Herbert"): {409, "folder-used"}, m.root: {409, "folder-used"}, m.in("filed"): {409, "folder-used"},
	} {
		w := try("X", "EBOOK", path)

		if strings.Contains(w.Body.String(), "library2") || strings.Contains(w.Body.String(), "Novels") {
			t.Errorf("the answer for %q repeats a path: %s", path, w.Body)
		}

		wantProblem(t, w, want.code, want.problem)
	}

	for _, name := range []string{"", "  ", "a\nb", strings.Repeat("a", 101)} {
		wantProblem(t, try(name, "EBOOK", m.in("A")), 422, "bad-name")
	}

	for _, kind := range []string{"", "ebook", "COMIC"} {
		wantProblem(t, try("X", kind, m.in("A")), 422, "bad-kind")
	}

	// These were mistakes of a person. The door of the storage must not close because of them, and it does after three failures.
	for range 5 {
		wantProblem(t, try("X", "EBOOK", m.in("gone")), 422, "folder-missing")
	}

	// Audiobooks may lie in the same folder as ebooks. That is another kind of library.
	m.add(t, "Listening", "AUDIOBOOK", m.in("Novels"))
	storeWant(t, m.names(t), "From the file, Listening*, Novels*")
	wantProblem(t, m.send("POST", "/api/v1/libraries", "{}", "Authorization", m.bob), 403, "not-allowed")
	wantProblem(t, m.send("POST", "/api/v1/folders", "{}", "Authorization", m.bob), 403, "not-allowed")
}

// TestAddLibraryLinks: a link must not lead out of the allowed folders.
func TestAddLibraryLinks(t *testing.T) {
	m := newManageTest(t)

	if err := os.Symlink(m.root+"2", m.in("out")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("this Windows user may not make links")
		}

		t.Fatal(err)
	}

	storeOK(t, os.Symlink(m.in("b"), m.in("inside")))
	storeOK(t, os.Symlink(m.dataDir, m.in("data")))

	for _, path := range []string{m.in("out"), m.in("out", "secret"), m.in("data")} {
		wantProblem(t, m.ask("POST", "/api/v1/libraries", text(map[string]any{"name": "X", "kind": "EBOOK", "path": path})), 422, "folder-place")
		wantProblem(t, m.ask("POST", "/api/v1/folders", text(map[string]any{"path": path})), 422, "folder-place")
	}

	for range 5 {
		wantProblem(t, m.ask("POST", "/api/v1/folders", text(map[string]any{"path": m.in("out")})), 422, "folder-place")
	}

	if list := m.ask("POST", "/api/v1/folders", text(map[string]any{"path": m.root})).Body.String(); strings.Contains(list, `"out"`) || strings.Contains(list, `"data"`) || !strings.Contains(list, `"inside"`) {
		t.Errorf("want only the link that stays inside: %s", list)
	}

	m.add(t, "Inside", "EBOOK", m.in("inside"))
}

func TestFolders(t *testing.T) {
	m := newManageTest(t)
	list := func(path string) string {
		t.Helper()
		w := m.ask("POST", "/api/v1/folders", text(map[string]any{"path": path}))
		var got struct {
			Path, Parent string
			Folders      []struct{ Name, Path string }
			More         bool
		}

		if w.Code != 200 {
			t.Fatalf("folders of %q = %d %s", path, w.Code, w.Body)
		}

		storeOK(t, json.Unmarshal(w.Body.Bytes(), &got))
		names := []string{got.Path, got.Parent}

		for _, f := range got.Folders {
			names = append(names, f.Name+"="+f.Path)
		}

		if got.More {
			names = append(names, "more")
		}

		return strings.ReplaceAll(strings.ReplaceAll(strings.Join(names, " "), m.root, "ROOT"), `\`, "/")
	}
	storeWant(t, list(""), "  library=ROOT")
	storeWant(t, list(m.root), "ROOT  A=ROOT/A Audio=ROOT/Audio b=ROOT/b filed=ROOT/filed Novels=ROOT/Novels")
	storeWant(t, list(m.in("Novels")), "ROOT/Novels ROOT Herbert=ROOT/Novels/Herbert")
	storeWant(t, list(m.in("Novels", "Herbert")), "ROOT/Novels/Herbert ROOT/Novels")

	for path, problem := range map[string]string{m.root + "2": "folder-place", filepath.Dir(m.root): "folder-place", "x": "folder-place", m.in("gone"): "folder-missing", m.in("file.txt"): "folder-missing"} {
		wantProblem(t, m.ask("POST", "/api/v1/folders", text(map[string]any{"path": path})), 422, problem)
	}
}

func TestRenameAndRemoveLibrary(t *testing.T) {
	m := newManageTest(t)
	id := m.add(t, "Novels", "EBOOK", m.in("Novels"))
	m.scan(t)
	var bookID string
	storeOK(t, m.db.QueryRow("SELECT id FROM books WHERE library_id = ?", id).Scan(&bookID))
	w := m.ask("PATCH", "/api/v1/libraries/"+id, `{"name":"Better"}`)

	if w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"Better"`) {
		t.Errorf("rename = %d %s", w.Code, w.Body)
	}

	storeWant(t, m.scan(t), "From the file, Better")
	wantProblem(t, m.ask("PATCH", "/api/v1/libraries/"+id, `{"name":""}`), 422, "bad-name")

	for _, method := range []string{"PATCH", "DELETE"} {
		wantProblem(t, m.ask(method, "/api/v1/libraries/file", `{"name":"x"}`), 409, "from-file")
		wantProblem(t, m.ask(method, "/api/v1/libraries/unknown", `{"name":"x"}`), 404, "not-found")
		wantProblem(t, m.send(method, "/api/v1/libraries/"+id, `{"name":"x"}`, "Authorization", m.bob), 403, "not-allowed")
	}

	storeWant(t, m.ask("DELETE", "/api/v1/libraries/"+id, "").Code, http.StatusNoContent)
	// It is gone everywhere, and nothing is deleted.
	storeWant(t, m.names(t), "From the file")

	for _, path := range []string{"/api/v1/libraries/" + id, "/api/v1/books?library=" + id, "/api/v1/authors?library=" + id, "/api/v1/books/" + bookID} {
		wantProblem(t, m.ask("GET", path, ""), 404, "not-found")
	}

	wantProblem(t, m.ask("DELETE", "/api/v1/libraries/"+id, ""), 404, "not-found")
	wantProblem(t, m.ask("PATCH", "/api/v1/libraries/"+id, `{"name":"x"}`), 404, "not-found")
	counts, err := m.catalog.CountBooks(t.Context())
	storeOK(t, err)
	storeWant(t, counts, map[string]int{"file": 0})
	wantProblem(t, m.ask("POST", "/api/v1/search", `{"text":"x","library":"`+id+`"}`), 404, "not-found")

	for _, path := range []string{"/api/v1/books", "/api/v1/home"} {
		if text := m.ask("GET", path, "").Body.String(); strings.Contains(text, id) || strings.Contains(text, bookID) {
			t.Errorf("%s still has the removed library: %s", path, text)
		}
	}

	snapshotValue(t, m.db.QueryRow("SELECT COUNT(*) FROM books WHERE id = ?", bookID), 1)
	// It is not scanned any more, also after a restart.
	storeOK(t, os.WriteFile(m.in("Novels", "emma.epub"), []byte(goodBook+"x"), 0o644))
	m.scan(t)
	m.start(t)
	m.scan(t)
	snapshotValue(t, m.db.QueryRow("SELECT COUNT(*) FROM books WHERE library_id = ?", id), 1)

	// The same folder again brings back the same library with the same book. An audiobook library of the same folder is another one.
	other := m.add(t, "Listening", "AUDIOBOOK", m.in("Novels"))
	storeWant(t, m.add(t, "Back", "EBOOK", m.in("Novels")), id)

	if other == id {
		t.Error("the audiobook library took the ids of the ebook library")
	}

	storeWant(t, m.names(t), "Back*, From the file, Listening*")
	storeWant(t, m.ask("GET", "/api/v1/books/"+bookID, "").Code, 200)
	m.start(t)
	storeWant(t, m.scan(t), "From the file, Back, Listening")
	snapshotValue(t, m.db.QueryRow("SELECT COUNT(*) FROM books WHERE library_id = ?", id), 2)
}

func TestAddLibraryTextFiles(t *testing.T) {
	m := newManageTest(t)
	storeOK(t, os.WriteFile(m.in("A", "poem.txt"), []byte("a poem"), 0o644))
	storeOK(t, os.WriteFile(m.in("b", "poem.txt"), []byte("a poem"), 0o644))
	storeWant(t, m.ask("POST", "/api/v1/libraries", text(map[string]any{"name": "With", "kind": "EBOOK", "path": m.in("A"), "textFiles": true})).Code, 201)
	m.add(t, "Without", "EBOOK", m.in("b"))
	m.start(t)
	m.scan(t)
	snapshotValue(t, m.db.QueryRow("SELECT group_concat(l.name) FROM files f JOIN sources s ON s.id = f.source_id JOIN libraries l ON l.id = s.library_id"), "With")
}

// TestLibraryLeavesTheFile: what was in the file once can be removed here, and the file brings it back.
func TestLibraryLeavesTheFile(t *testing.T) {
	m := newManageTest(t)
	file := m.cfg.Libraries
	m.cfg.Libraries = nil
	m.start(t)
	storeWant(t, m.names(t), "From the file*")
	storeWant(t, m.ask("DELETE", "/api/v1/libraries/file", "").Code, 204)
	storeWant(t, m.names(t), "")
	// The browser can bring it back too. Then the file has it again. It must not be scanned twice.
	storeWant(t, m.add(t, "Now mine", "EBOOK", m.in("filed")), "file")
	m.start(t)
	storeWant(t, m.names(t), "Now mine*")
	storeWant(t, m.scan(t), "Now mine")
	m.cfg.Libraries = file
	m.start(t)
	storeWant(t, m.names(t), "From the file")
	storeWant(t, m.scan(t), "From the file")
	storeWant(t, m.service.Editable("file"), false)
}

// TestBrowserLibraryOfAnotherSystem: a database that moved to another computer must not stop the start.
func TestBrowserLibraryOfAnotherSystem(t *testing.T) {
	m := newManageTest(t)
	id := m.add(t, "Novels", "EBOOK", m.in("Novels"))
	catalogExec(t, m.db, `UPDATE sources SET settings = '{"root":"not a full path"}' WHERE library_id = ?`, id)
	m.start(t)
	storeWant(t, m.names(t), "From the file, Novels*")
	storeWant(t, m.scan(t), "From the file")

	if log := m.log.String(); !strings.Contains(log, `"level":"WARN"`) {
		t.Errorf("log = %s, want a warning", log)
	}
}

func TestLibraryRoots(t *testing.T) {
	cleanAlmagestEnv(t)
	dir := testDir(t)
	load := func(roots ...string) ([]string, error) {
		body, err := json.Marshal(map[string]any{"library_roots": roots, "data": map[string]string{"dir": filepath.Join(dir, "data")}})
		storeOK(t, err)
		t.Setenv("ALMAGEST_CONFIG", writeConfig(t, string(body)))
		cfg, err := config.Load()
		return cfg.LibraryRoots, err
	}
	got, err := config.Load()
	storeOK(t, err)
	storeWant(t, got.LibraryRoots, []string{"/library"})
	roots, err := load(filepath.Join(dir, "a"), filepath.Join(dir, "b"))
	storeOK(t, err)
	storeWant(t, roots, []string{filepath.Join(dir, "a"), filepath.Join(dir, "b")})

	for _, wrong := range []string{"", "relative/path", filepath.Join(dir, "data"), filepath.Join(dir, "data", "db"), dir} {
		if _, err := load(filepath.Join(dir, "a"), wrong); err == nil || !strings.Contains(err.Error(), "library_roots") {
			t.Errorf("root %q = %v, want an error that names the setting", wrong, err)
		}
	}
}

// dropOrigin takes migration 0006 back.
func dropOrigin(t *testing.T, db *sql.DB) {
	t.Helper()
	catalogExec(t, db, "ALTER TABLE libraries DROP COLUMN managed_by; ALTER TABLE libraries DROP COLUMN removed_at; ALTER TABLE scan_runs DROP COLUMN files_lost")
}

// TestManageUpgrade: libraries from before this step belong to the file.
func TestManageUpgrade(t *testing.T) {
	s := newShelf(t)
	dropOrigin(t, s.db)
	catalogExec(t, s.db, "DELETE FROM schema_migrations WHERE version = '0006_library_origin'")
	var path string
	storeOK(t, s.db.QueryRow("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&path))
	logger, _ := snapshotLogger()
	applied, err := store.Migrate(s.db, path, logger)
	storeOK(t, err)
	storeWant(t, applied, []string{"0006_library_origin"})
	libraries, err := s.c.Libraries(context.Background())
	storeOK(t, err)
	storeWant(t, len(libraries), 1)
	storeWant(t, libraries[0].ManagedBy, "FILE")
}
