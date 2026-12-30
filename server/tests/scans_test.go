package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

const scansPath = "/api/v1/scans"

type scansAnswer struct {
	Running *struct {
		StartedAt, LibraryID, FolderID, Phase string
		Done, Total                           int
		Stopping                              bool
	}
	Items []struct {
		ID, FolderID, Detail     string
		StartedAt                time.Time
		FinishedAt, Outcome      *string
		Seen, New, Changed, Lost int
	}
}

func (m *manageTest) scans(t *testing.T) scansAnswer {
	t.Helper()
	w := m.ask("GET", scansPath, "")
	var got scansAnswer

	if w.Code != 200 {
		t.Fatalf("scans = %d %s", w.Code, w.Body)
	}

	storeOK(t, json.Unmarshal(w.Body.Bytes(), &got))
	return got
}

// until waits for something that another part of the program does. It gives up after ten seconds.
func until(t *testing.T, what string, done func() bool) {
	t.Helper()

	for range 1000 {
		if done() {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("waited too long: %s", what)
}

func TestScanOverAPI(t *testing.T) {
	m := newManageTest(t)
	id := m.add(t, "Novels", "EBOOK", m.in("Novels"))

	if got := m.scans(t); got.Running != nil || got.Items == nil || len(got.Items) != 0 {
		t.Errorf("before the first scan = %+v", got)
	}

	w := m.ask("POST", scansPath, `{"id":"`+id+`"}`)

	if w.Code != 202 {
		t.Fatalf("scan = %d %s", w.Code, w.Body)
	}

	m.service.Wait()
	got := m.scans(t)

	if got.Running != nil || len(got.Items) != 1 {
		t.Fatalf("after the scan = %+v", got)
	}

	run := got.Items[0]

	if run.Outcome == nil || *run.Outcome != "OK" || run.New != 1 || run.Seen != 1 || run.Lost != 0 || run.FinishedAt == nil || run.ID == "" {
		t.Errorf("run = %+v", run)
	}

	// Without an id it is everything. The newest record comes first.
	storeWant(t, m.ask("POST", scansPath, "{}").Code, 202)
	m.service.Wait()
	storeWant(t, len(m.scans(t).Items), 3)

	for range 6 {
		nextMillisecond()
		storeWant(t, m.ask("POST", scansPath, `{"id":"file"}`).Code, 202)
		m.service.Wait()
	}

	got = m.scans(t)
	count := map[string]int{}

	for i, item := range got.Items {
		count[item.FolderID]++

		if i > 0 && item.StartedAt.After(got.Items[i-1].StartedAt) {
			t.Errorf("run %d is newer than the one before it", i)
		}
	}

	// Five of the folder from the file, and two of the other one.
	storeWant(t, count["file"], 5)
	storeWant(t, len(got.Items), 7)
	wantProblem(t, m.ask("POST", scansPath, `{"id":"unknown"}`), 404, "not-found")
	wantProblem(t, m.ask("DELETE", scansPath+"/running", ""), 409, "scan-not-running")

	if log := m.log.String(); !strings.Contains(log, "scan finished") || strings.Contains(log, "Novels") {
		t.Errorf("log = %s, want the end of the scan without a name", log)
	}
}

func TestScanAccess(t *testing.T) {
	m := newManageTest(t)
	var got signedIn
	storeOK(t, json.Unmarshal(m.ask("POST", credentialsPath, `{"kind":"scan_token","label":"watcher"}`).Body.Bytes(), &got))
	scan := "Bearer " + got.Token
	storeWant(t, m.send("POST", scansPath, `{"id":"file"}`, "Authorization", scan).Code, 202)
	m.service.Wait()

	// Only a person may say that files are really gone.
	for _, accept := range []string{"1", "-1"} {
		wantProblem(t, m.send("POST", scansPath, `{"id":"file","accept":`+accept+`}`, "Authorization", scan), 403, "not-allowed")
	}

	for _, bearer := range []string{scan, m.bob} {
		wantProblem(t, m.send("GET", scansPath, "", "Authorization", bearer), 403, "not-allowed")
		wantProblem(t, m.send("DELETE", scansPath+"/running", "", "Authorization", bearer), 403, "not-allowed")
	}

	wantProblem(t, m.send("POST", scansPath, "{}", "Authorization", m.bob), 403, "not-allowed")

	for _, body := range []string{`{"accept":1}`, `{"id":"file","accept":-1}`} {
		m.add(t, fmt.Sprint("Extra", len(body)), "EBOOK", m.in([]string{"A", "b"}[len(body)%2]))
		wantProblem(t, m.ask("POST", scansPath, body), 400, "bad-accept")
	}
}

// TestAcceptOverAPI: the storage lost many files. The owner sees the number, and accepts exactly that.
func TestAcceptOverAPI(t *testing.T) {
	m := newManageTest(t)
	id := m.add(t, "Many", "EBOOK", m.in("A"))

	for i := range 20 {
		storeOK(t, os.WriteFile(m.in("A", fmt.Sprint(i, ".epub")), []byte(goodBook+fmt.Sprint(i)), 0o644))
	}

	m.scan(t)
	storeOK(t, os.WriteFile(m.in("A", "keep.epub"), []byte(goodBook+"keep"), 0o644))

	for i := range 15 {
		storeOK(t, os.Remove(m.in("A", fmt.Sprint(i, ".epub"))))
	}

	run := func(body string) (outcome string, lost int) {
		t.Helper()
		nextMillisecond()
		storeWant(t, m.ask("POST", scansPath, body).Code, 202)
		m.service.Wait()
		item := m.scans(t).Items[0]
		return *item.Outcome, item.Lost
	}
	missing := func() int {
		var n int
		storeOK(t, m.db.QueryRow("SELECT COUNT(*) FROM files WHERE presence = 'MISSING'").Scan(&n))
		return n
	}
	outcome, lost := run(`{"id":"` + id + `"}`)
	storeWant(t, outcome, "REJECTED_SHRINK")
	storeWant(t, lost, 15)
	storeWant(t, missing(), 0)
	// 14 was not what the owner saw.
	outcome, _ = run(`{"id":"` + id + `","accept":14}`)
	storeWant(t, outcome, "REJECTED_SHRINK")
	storeWant(t, missing(), 0)
	outcome, _ = run(`{"id":"` + id + `","accept":15}`)
	storeWant(t, outcome, "OK")
	storeWant(t, missing(), 15)
}

// hangingScan has a storage that does not answer until release is closed.
func hangingScan(t *testing.T) (m *manageTest, fake *fakeSource, release chan struct{}) {
	t.Helper()
	m = newManageTest(t)
	release = make(chan struct{})
	fake = newFakeSource()
	fake.setPlan("Probe", 0, fakePlan{hang: release})
	service, err := library.New(t.Context(), m.cfg, m.catalog, m.dataDir, library.Options{Open: func(folder config.Folder, _ config.Storage) (source.Source, error) {
		return namedSource{fake, folder.ID}, nil
	}, Logger: slog.New(slog.NewJSONHandler(m.log, nil))})
	storeOK(t, err)
	t.Cleanup(service.Wait)
	m.service = service
	m.useLibraries(service)
	return m, fake, release
}

func TestScanRunningAndStop(t *testing.T) {
	m, fake, release := hangingScan(t)
	defer close(release)
	begin := time.Now()
	w := m.ask("POST", scansPath, `{"id":"file"}`)
	storeWant(t, w.Code, 202)

	// The answer comes at once, although the storage hangs.
	if took := time.Since(begin); took > 5*time.Second {
		t.Errorf("the start took %s", took)
	}

	got := m.scans(t)

	if got.Running == nil || got.Running.LibraryID != "file" || got.Running.FolderID != "file" || got.Running.Phase != "LISTING" || got.Running.Stopping {
		t.Fatalf("running = %+v", got.Running)
	}

	wantProblem(t, m.ask("POST", scansPath, "{}"), 409, "scan-running")

	// The command line is another program. It uses the same lock.
	if _, err := store.LockScans(t.Context(), m.dataDir); !errors.Is(err, store.ErrScanRunning) {
		t.Errorf("LockScans = %v, want ErrScanRunning", err)
	}

	// Before that, the scan has no record yet.
	until(t, "the scan asks the storage", func() bool { return fake.callCount("Probe", 0) > 0 })
	storeWant(t, m.ask("DELETE", scansPath+"/running", "").Code, 202)
	until(t, "the scan stops", func() bool { return m.scans(t).Running == nil })
	run := m.scans(t).Items[0]

	m.service.Wait()

	if log := m.log.String(); strings.Count(log, `"scan stopped"`) != 1 || strings.Contains(log, "scan failed") {
		t.Errorf("log = %s, want one line that it was stopped", log)
	}

	if *run.Outcome != "FAILED" || run.Detail != "somebody stopped the scan" {
		t.Errorf("the stopped scan = %+v", run)
	}

	m.service.Wait()
	unlock, err := store.LockScans(t.Context(), m.dataDir)
	storeOK(t, err)
	// Now the other program scans. This one says so, and has nothing to stop.
	wantProblem(t, m.ask("POST", scansPath, "{}"), 409, "scan-running")
	wantProblem(t, m.ask("DELETE", scansPath+"/running", ""), 409, "scan-not-running")
	storeOK(t, unlock())
}

// TestScanEndsWithTheProgram: a scan belongs to the program and not to the request that started it.
func TestScanEndsWithTheProgram(t *testing.T) {
	m, _, release := hangingScan(t)
	defer close(release)
	storeWant(t, m.ask("POST", scansPath, "{}").Code, 202)
	time.Sleep(50 * time.Millisecond)

	if _, running := m.service.Active(); !running {
		t.Error("the scan ended with its request")
	}

	storeOK(t, m.service.Stop())
	m.service.Wait()

	if _, running := m.service.Active(); running {
		t.Error("the scan still runs after Wait")
	}
}

// TestScanEndsOnStop: when the program ends, a scan on a dead storage must not keep it alive.
func TestScanEndsOnStop(t *testing.T) {
	m := newManageTest(t)
	fake, release := newFakeSource(), make(chan struct{})
	defer close(release)
	fake.setPlan("Probe", 0, fakePlan{hang: release})
	ctx, cancel := context.WithCancel(t.Context())
	service, err := library.New(ctx, m.cfg, m.catalog, m.dataDir, library.Options{Open: func(folder config.Folder, _ config.Storage) (source.Source, error) {
		return namedSource{fake, folder.ID}, nil
	}})
	storeOK(t, err)
	storeOK(t, service.Start(library.Request{}))
	until(t, "the scan asks the storage", func() bool { return fake.callCount("Probe", 0) > 0 })
	begin := time.Now()
	cancel()
	service.Wait()

	if took := time.Since(begin); took > 3*time.Second {
		t.Errorf("the scan ended %s after the program", took)
	}

	if err := service.Start(library.Request{}); err == nil {
		t.Error("a scan began after the end of the program")
	}
}

// TestScanProgress looks at the running scan from inside its own steps.
func TestScanProgress(t *testing.T) {
	m := newManageTest(t)
	id := m.add(t, "Novels", "EBOOK", m.in("Novels"))
	storeOK(t, os.WriteFile(m.in("Novels", "Herbert", "emma.epub"), []byte(goodBook+"x"), 0o644))
	var phases []string
	look := func() {
		active, running := m.service.Active()

		if !running || active.LibraryID != id || active.FolderID == "" || active.StartedAt.IsZero() || active.Stopping {
			t.Errorf("active = %+v", active)
		}

		phases = append(phases, fmt.Sprint(active.Phase, " ", active.Done, "/", active.Total))
	}
	err := m.service.Scan(t.Context(), library.Request{ID: id}, library.Watch{
		Scanned: func(library.Result) { look() },
		Opening: func(p library.OpenProgress) {
			look()

			// Both new files are open now. Somebody stops the scan at this moment.
			if p.Done == 2 {
				storeOK(t, m.service.Stop())
				active, _ := m.service.Active()
				storeWant(t, active.Stopping, true)
			}
		},
	})
	storeWant(t, errors.Is(err, context.Canceled), true)
	storeWant(t, phases, []string{"LISTING 2/0", "OPENING 0/2", "OPENING 1/2", "OPENING 2/2"})

	// A lost file and a new one: the scan compares them.
	storeOK(t, os.Rename(m.in("Novels", "dune.epub"), m.in("Novels", "dune2.epub")))
	phases = nil
	storeOK(t, m.service.Scan(t.Context(), library.Request{ID: id}, library.Watch{Comparing: func(library.OpenProgress) { look() }}))
	storeWant(t, phases, []string{"COMPARING 0/1", "COMPARING 1/1"})
}

// TestScanCommandSeesBrowserLibraries runs the real command on a library that was made in the browser.
func TestScanCommandSeesBrowserLibraries(t *testing.T) {
	c := newCommandTest(t, "")
	catalog := c.migrate(t)
	c.book(t, "dune.epub")
	_, err := catalog.AddBrowserLibrary(t.Context(), "Mine", "EBOOK", store.FolderSettings{Root: c.root})
	storeOK(t, err)
	out, errOut := c.run(t, 0, "scan")

	if !strings.Contains(out, "Mine") || !strings.Contains(out, "1 files: 1 new") && !strings.Contains(out, "1 file: 1 new") {
		t.Errorf("scan printed %q and %q", out, errOut)
	}
}
