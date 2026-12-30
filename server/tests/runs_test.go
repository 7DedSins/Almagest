package tests

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

func TestRunsStartAndFail(t *testing.T) {
	c := store.NewCatalog(catalogDB(t))
	ctx := t.Context()
	storeTestSource(t, c, "l", "other")
	id, err := c.StartRun(ctx, "s", sourceStamp)
	storeOK(t, err)
	_, err = c.StartRun(ctx, "other", sourceStamp)
	storeOK(t, err)
	runs, err := c.Runs(ctx, "s", 10)
	storeOK(t, err)
	storeWant(t, runs, []store.Run{{ID: id, SourceID: "s", StartedAt: sourceStamp}})
	begin := time.Now().UTC().Truncate(time.Millisecond)
	storeOK(t, c.FailRun(ctx, id, "caf\xe9 is away"))
	runs, err = c.Runs(ctx, "s", 10)
	storeOK(t, err)

	if runs[0].FinishedAt.Before(begin) || time.Since(runs[0].FinishedAt) > time.Minute {
		t.Errorf("finished at %s, want now", runs[0].FinishedAt)
	}

	runs[0].FinishedAt = time.Time{}
	storeWant(t, runs, []store.Run{{ID: id, SourceID: "s", StartedAt: sourceStamp, Outcome: "FAILED", Detail: "caf\uFFFD is away"}})

	if err := c.FailRun(ctx, "nobody", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("FailRun = %v, want ErrNotFound", err)
	}

	if _, err := c.StartRun(ctx, "nobody", sourceStamp); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("StartRun = %v, want ErrNotFound", err)
	}
}

func TestRunsKeepNewest(t *testing.T) {
	c := store.NewCatalog(catalogDB(t))
	ctx := t.Context()
	storeTestSource(t, c, "l", "other")
	_, err := c.StartRun(ctx, "other", sourceStamp)
	storeOK(t, err)

	ids := make([]string, 103)

	for i := range ids {
		// Two runs share each second, and then the later row counts as newer.
		ids[i], err = c.StartRun(ctx, "s", sourceStamp.Add(time.Duration(i/2)*time.Second))
		storeOK(t, err)
	}

	runs, err := c.Runs(ctx, "s", 1000)
	storeOK(t, err)

	if len(runs) != 100 || !runs[0].StartedAt.Equal(sourceStamp.Add(51*time.Second)) || !runs[99].StartedAt.Equal(sourceStamp.Add(time.Second)) {
		t.Errorf("%d runs from %s to %s, want the newest 100", len(runs), runs[len(runs)-1].StartedAt, runs[0].StartedAt)
	}

	storeWant(t, [3]string{runs[0].ID, runs[1].ID, runs[2].ID}, [3]string{ids[102], ids[101], ids[100]})
	few, err := c.Runs(ctx, "s", 3)
	storeOK(t, err)
	storeWant(t, few, runs[:3])
	others, err := c.Runs(ctx, "other", 10)
	storeOK(t, err)
	storeWant(t, len(others), 1)
}

func TestRunsFinishScan(t *testing.T) {
	c := store.NewCatalog(catalogDB(t))
	ctx := t.Context()
	storeTestSource(t, c, "l", "other")
	id, err := c.StartRun(ctx, "s", sourceStamp)
	storeOK(t, err)
	foreign, err := c.StartRun(ctx, "other", sourceStamp)
	storeOK(t, err)

	for _, end := range []store.ScanEnd{
		{State: "OK", Good: true, RunID: foreign, Outcome: "OK"}, {State: "OK", Good: true, RunID: "nobody", Outcome: "OK"}, {State: "OK", Good: true, RunID: id, Outcome: "FINE"},
	} {
		if err := c.FinishScan(ctx, "s", end); err == nil || end.Outcome == "OK" && !errors.Is(err, store.ErrNotFound) {
			t.Errorf("FinishScan(%+v) = %v, want a refusal", end, err)
		}

		got, err := c.Source(ctx, "s")
		storeOK(t, err)
		storeWant(t, got.LastGoodScanAt.IsZero(), true)
	}

	storeOK(t, c.FinishScan(ctx, "s", store.ScanEnd{State: "DEGRADED", Detail: "why", Good: true, At: sourceStamp, RunID: id, Outcome: "PARTIAL", Seen: 7, New: 2, Changed: 1}))
	runs, err := c.Runs(ctx, "s", 1)
	storeOK(t, err)

	if runs[0].FinishedAt.IsZero() {
		t.Error("the run has no end")
	}

	runs[0].FinishedAt = time.Time{}
	storeWant(t, runs, []store.Run{{ID: id, SourceID: "s", StartedAt: sourceStamp, Outcome: "PARTIAL", Seen: 7, New: 2, Changed: 1, Detail: "why"}})
}

func TestCatalogSource(t *testing.T) {
	c := store.NewCatalog(catalogDB(t))
	all, err := c.Sources(t.Context(), "l")
	storeOK(t, err)
	one, err := c.Source(t.Context(), "s")
	storeOK(t, err)
	storeWant(t, one, all[0])

	if _, err := c.Source(t.Context(), "nobody"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Source = %v, want ErrNotFound", err)
	}
}

// lastRun gives the newest run of the source, without the parts that differ each time.
func (m *missingTest) lastRun(t *testing.T) store.Run {
	t.Helper()
	runs, err := m.c.Runs(t.Context(), m.id, 1)
	storeOK(t, err)

	if len(runs) == 0 || runs[0].StartedAt.IsZero() || runs[0].FinishedAt.Before(runs[0].StartedAt) {
		t.Fatalf("runs = %+v, want one that started and ended", runs)
	}

	runs[0].ID, runs[0].SourceID, runs[0].StartedAt, runs[0].FinishedAt = "", "", time.Time{}, time.Time{}
	return runs[0]
}

// TestRunsOfScans has one row for each way in which a scan can end.
func TestRunsOfScans(t *testing.T) {
	db := catalogDB(t)
	limits := testLimits(1)
	limits.Failures = 1

	for _, row := range []struct {
		name    string
		prepare func(*testing.T, *missingTest) (context.Context, source.Source, scan.Options)
		want    store.Run
		detail  string // Must be in the detail of the run.
	}{
		{"fine", func(t *testing.T, m *missingTest) (context.Context, source.Source, scan.Options) {
			m.fake.write("new.epub", "x", sourceStamp)
			m.fake.write("f000.epub", "changed", sourceStamp)
			return t.Context(), m.source(), scanEbooks
		}, store.Run{Outcome: "OK", Seen: 11, New: 1, Changed: 1}, ""},
		{"a folder fails", func(t *testing.T, m *missingTest) (context.Context, source.Source, scan.Options) {
			m.fake.mkdir("shelf")
			m.fake.setFolder("shelf", fakePlan{err: errStorage, remaining: -1})
			return t.Context(), m.source(), scanEbooks
		}, store.Run{Outcome: "PARTIAL", Seen: 10}, "shelf"},
		{"too many folders", func(t *testing.T, m *missingTest) (context.Context, source.Source, scan.Options) {
			m.fake.mkdir("shelf")
			options := scanEbooks
			options.MaxFolders = 1
			return t.Context(), m.source(), options
		}, store.Run{Outcome: "PARTIAL", Seen: 10}, scan.ErrTooManyFolders.Error()},
		{"much is lost", func(t *testing.T, m *missingTest) (context.Context, source.Source, scan.Options) {
			m.remove(numbered(6)...)
			return t.Context(), m.source(), scanEbooks
		}, store.Run{Outcome: "REJECTED_SHRINK", Seen: 4, Lost: 6}, "6 of 10"},
		{"empty", func(t *testing.T, m *missingTest) (context.Context, source.Source, scan.Options) {
			m.fake.empty = true
			return t.Context(), m.source(), scanEbooks
		}, store.Run{Outcome: "REJECTED_EMPTY", Lost: 10}, "10 of 10"},
		{"no folder", func(t *testing.T, m *missingTest) (context.Context, source.Source, scan.Options) {
			m.fake.unreachable = true
			return t.Context(), m.source(), scanEbooks
		}, store.Run{Outcome: "FAILED"}, scan.ErrNoFolder.Error()},
		{"door closes", func(t *testing.T, m *missingTest) (context.Context, source.Source, scan.Options) {
			m.fake.mkdir("a")
			m.fake.mkdir("b")
			m.fake.setFolder("a", fakePlan{err: errStorage, remaining: -1})
			return t.Context(), mustDoor(t, limits).Source(m.source()), scanEbooks
		}, store.Run{Outcome: "FAILED", Seen: 10}, mountio.ErrUnreachable.Error()},
		{"cancelled", func(t *testing.T, m *missingTest) (context.Context, source.Source, scan.Options) {
			ctx, cancel := context.WithCancel(t.Context())
			return ctx, hookSource{m.source(), func(string) { cancel() }}, scanEbooks
		}, store.Run{Outcome: "FAILED"}, context.Canceled.Error()},
	} {
		t.Run(row.name, func(t *testing.T) {
			m := newMissing(t, db, "run "+row.name, numbered(10)...)
			ctx, src, options := row.prepare(t, m)
			_, _ = scan.Run(ctx, m.c, src, options)
			got := m.lastRun(t)

			if row.detail == "" && got.Detail != "" || !strings.Contains(got.Detail, row.detail) {
				t.Errorf("detail = %q, want %q in it", got.Detail, row.detail)
			}

			got.Detail = ""
			storeWant(t, got, row.want)
			runs, err := m.c.Runs(t.Context(), m.id, 10)
			storeOK(t, err)
			storeWant(t, len(runs), 2)
		})
	}
}

// TestRunsDatabaseFails: the marks cannot be saved, but the record still says that this scan failed and why.
func TestRunsDatabaseFails(t *testing.T) {
	db := catalogDB(t)
	m := newMissing(t, db, "trigger", numbered(20)...)
	m.remove("f001.epub")
	catalogExec(t, db, `CREATE TRIGGER refuse BEFORE UPDATE OF presence ON files WHEN NEW.presence = 'ABSENT_ONCE' BEGIN SELECT RAISE(ABORT, 'disk full'); END`)

	if _, err := scan.Run(t.Context(), m.c, m.source(), scanEbooks); err == nil {
		t.Error("Run gave no error")
	}

	if got := m.lastRun(t); got.Outcome != "FAILED" || !strings.Contains(got.Detail, "disk full") {
		t.Errorf("run = %+v, want FAILED with the reason", got)
	}
}

// TestRunsRefusedStart: when the record cannot be started, the storage is not asked at all.
func TestRunsRefusedStart(t *testing.T) {
	db := catalogDB(t)
	m := newMissing(t, db, "start", "a.epub")
	asked := m.fake.callCount("Probe", 0)
	catalogExec(t, db, `CREATE TRIGGER refuse BEFORE INSERT ON scan_runs BEGIN SELECT RAISE(ABORT, 'disk full'); END`)

	if _, err := scan.Run(t.Context(), m.c, m.source(), scanEbooks); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("Run = %v, want the database error", err)
	}

	storeWant(t, m.fake.callCount("Probe", 0), asked)
}

// setLastScan moves the time of the last good scan. A test cannot wait ten minutes.
func (m *missingTest) setLastScan(t *testing.T, ago time.Duration) {
	t.Helper()
	catalogExec(t, m.db, "UPDATE sources SET last_good_scan_at = ? WHERE id = ?", time.Now().UTC().Add(-ago).Format("2006-01-02T15:04:05.000Z"), m.id)
}

// TestMissingNotTwiceAtOnce: somebody starts two scans one after the other. That must not make a book missing.
func TestMissingNotTwiceAtOnce(t *testing.T) {
	storeWant(t, scan.RestTime, 10*time.Minute)
	db := catalogDB(t)

	for i, row := range []struct {
		ago     time.Duration
		missing bool
	}{
		{0, false}, {9 * time.Minute, false}, {10*time.Minute + time.Second, true}, {24 * time.Hour, true},
		// The clock was wrong during the last scan, or it jumped back since then. A file must not wait for years.
		{-time.Hour, true},
	} {
		t.Run(row.ago.String(), func(t *testing.T) {
			m := newMissing(t, db, fmt.Sprintf("twice %d", i), "a.epub", "b.epub")
			m.remove("a.epub")
			first, err := scan.Run(t.Context(), m.c, m.source(), scanEbooks)
			storeOK(t, err)
			storeWant(t, [3]int{first.Absent, first.Missing, first.TooSoon}, [3]int{1, 0, 0})
			m.setLastScan(t, row.ago)
			second, err := scan.Run(t.Context(), m.c, m.source(), scanEbooks)
			storeOK(t, err)
			want, presence := [3]int{0, 0, 1}, "ABSENT_ONCE"

			if row.missing {
				want, presence = [3]int{0, 1, 0}, "MISSING"
			}

			storeWant(t, [3]int{second.Absent, second.Missing, second.TooSoon}, want)
			storeWant(t, second.Lost, 1)
			m.wantPresence(t, map[string]string{"a.epub": presence})
		})
	}
}

// TestMissingAcceptAtOnce: the yes of the owner needs no waiting time.
func TestMissingAcceptAtOnce(t *testing.T) {
	m := newMissing(t, catalogDB(t), "yes", "a.epub", "b.epub")
	m.remove("a.epub")
	options := scanEbooks

	// The first scan marks the file, and the second one, with the yes, follows at once.
	for accept, want := range []int{0, 1} {
		options.Accept = accept
		report, err := scan.Run(t.Context(), m.c, m.source(), options)
		storeOK(t, err)
		storeWant(t, report.Missing, want)
	}
}
