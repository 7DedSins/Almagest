package tests

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/7DedSins/Almagest/server/internal/store"
)

func snapshotDB(t *testing.T, dir string) (*sql.DB, string) {
	t.Helper()
	db, path, err := store.Open(dir)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })
	return db, path
}

func snapshotLogger() (*slog.Logger, *bytes.Buffer) {
	log := new(bytes.Buffer)
	return slog.New(slog.NewTextHandler(log, nil)), log
}

func snapshotFiles(t *testing.T, path string) []string {
	t.Helper()
	paths, err := filepath.Glob(path + ".snap*")

	if err != nil {
		t.Fatal(err)
	}

	snapshots, err := filepath.Glob(path + ".*.snap")

	if err != nil {
		t.Fatal(err)
	}

	return append(paths, snapshots...)
}

func expectSnapshot(t *testing.T, path, version string) string {
	t.Helper()
	found := snapshotFiles(t, path)
	pattern := "^" + regexp.QuoteMeta(path) + `\.[0-9]{8}T[0-9]{6}\.[0-9]{3}Z\.before-` + regexp.QuoteMeta(version) + `\.snap$`

	if len(found) != 1 || !regexp.MustCompile(pattern).MatchString(found[0]) {
		t.Fatalf("snapshots = %v, want one before %s", found, version)
	}

	return found[0]
}

func noSnapshots(t *testing.T, path string) {
	t.Helper()

	if found := snapshotFiles(t, path); len(found) != 0 {
		t.Fatalf("snapshots = %v, want none", found)
	}
}

func snapshotExec(t *testing.T, db *sql.DB, query string) {
	t.Helper()

	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
}

func snapshotValue[T comparable](t *testing.T, row *sql.Row, want T) {
	t.Helper()
	var got T

	if err := row.Scan(&got); err != nil || got != want {
		t.Fatalf("value = %v, want %v, error = %v", got, want, err)
	}
}

func upgradeFrom(t *testing.T, db *sql.DB, path string, files fstest.MapFS, want ...string) {
	t.Helper()
	logger, _ := snapshotLogger()
	applied, err := store.MigrateFrom(db, path, files, logger)

	if err != nil || !slices.Equal(applied, want) {
		t.Fatalf("applied = %v, want %v, error = %v", applied, want, err)
	}
}

func upgradeError(t *testing.T, err error, parts ...string) {
	t.Helper()

	for _, part := range parts {
		if err == nil || !strings.Contains(err.Error(), part) {
			t.Errorf("upgrade error = %v, want %q", err, part)
		}
	}
}

// TestUpgradeFailsThenWorks checks that fixing a failed upgrade lets it run on restart.
func TestUpgradeFailsThenWorks(t *testing.T) {
	dir := testDir(t)
	db, path := snapshotDB(t, dir)
	logger, log := snapshotLogger()
	snapshotExec(t, db, `CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL);
		INSERT INTO schema_migrations VALUES ('0000_empty', '2026-11-16T00:00:00Z');
		CREATE TABLE series (id INTEGER);
		CREATE TABLE saved (name TEXT);
		INSERT INTO saved VALUES ('first book');`)
	_, err := store.Migrate(db, path, logger)
	upgradeError(t, err, "migration 0001_init", "database was not changed")
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM schema_migrations"), 1)
	noSnapshots(t, path)

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, path = snapshotDB(t, dir)
	snapshotExec(t, db, "DROP TABLE series")
	applied, err := store.Migrate(db, path, logger)

	if err != nil || !slices.Equal(applied, []string{"0001_init", "0002_catalog", "0003_reading", "0004_accounts", "0005_browse", "0006_library_origin", "0007_account_email", "0008_folders"}) {
		t.Fatalf("applied = %v, error = %v", applied, err)
	}

	snapshotValue(t, db.QueryRow("SELECT name FROM saved"), "first book")
	snap := expectSnapshot(t, path, "0001_init")

	if !strings.Contains(log.String(), "level=INFO msg=snapshot path=") ||
		!strings.Contains(log.String(), fmt.Sprintf("path=%q", snap)) && !strings.Contains(log.String(), "path="+snap) {
		t.Fatalf("snapshot log = %q, want path %q", log.String(), snap)
	}
}

// TestUpgradeAllOrNothing checks that a later failure rolls back earlier files too.
func TestUpgradeAllOrNothing(t *testing.T) {
	db, path := snapshotDB(t, testDir(t))
	files := fstest.MapFS{"0001_start.sql": {}}
	upgradeFrom(t, db, path, files, "0001_start")
	files["0002_saved.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE saved (id INTEGER); INSERT INTO saved VALUES (1)")}
	files["0003_finish.sql"] = &fstest.MapFile{Data: []byte("BROKEN SQL")}
	logger, _ := snapshotLogger()
	_, err := store.MigrateFrom(db, path, files, logger)
	upgradeError(t, err, "migration 0003_finish", "database was not changed")
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name = 'saved'"), 0)
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM schema_migrations"), 1)
	noSnapshots(t, path)
	files["0003_finish.sql"].Data = []byte("INSERT INTO saved VALUES (2)")
	upgradeFrom(t, db, path, files, "0002_saved", "0003_finish")
	expectSnapshot(t, path, "0002_saved")
}

// TestUpgradeFailureKeepsOlderSnapshots checks snapshot retention across failed starts and a successful retry.
func TestUpgradeFailureKeepsOlderSnapshots(t *testing.T) {
	db, path := snapshotDB(t, testDir(t))
	snapshotExec(t, db, "CREATE TABLE saved (id INTEGER)")
	var older []string
	var contents [][]byte

	for day := 1; day <= 5; day++ {
		snapshotExec(t, db, fmt.Sprintf("INSERT INTO saved VALUES (%d)", day))
		file := fmt.Sprintf("%s.200001%02dT000000.000Z.before-0001_test.snap", path, day)

		if _, err := db.Exec("VACUUM INTO ?", file); err != nil {
			t.Fatal(err)
		}

		data, err := os.ReadFile(file)

		if err != nil {
			t.Fatal(err)
		}

		older = append(older, file)
		contents = append(contents, data)
	}

	files := fstest.MapFS{"0002_upgrade.sql": {Data: []byte("CREATE TABLE saved (id INTEGER)")}}
	logger, _ := snapshotLogger()

	for i := 0; i < 3; i++ {
		_, err := store.MigrateFrom(db, path, files, logger)
		upgradeError(t, err, "migration 0002_upgrade", "database was not changed")

		if found := snapshotFiles(t, path); !slices.Equal(found, older[2:]) {
			t.Fatalf("failed start %d left snapshots %v, want %v", i+1, found, older[2:])
		}

		for j, file := range older[2:] {
			data, err := os.ReadFile(file)

			if err != nil || !bytes.Equal(data, contents[j+2]) {
				t.Fatalf("failed start %d changed %s, read error = %v", i+1, file, err)
			}
		}
	}

	snapshotExec(t, db, "ALTER TABLE saved RENAME TO old_saved")
	upgradeFrom(t, db, path, files, "0002_upgrade")
	found := snapshotFiles(t, path)
	pattern := "^" + regexp.QuoteMeta(path) + `\.[0-9]{8}T[0-9]{6}\.[0-9]{3}Z\.before-0002_upgrade\.snap$`

	if len(found) != 3 || !slices.Equal(found[:2], older[3:]) || !regexp.MustCompile(pattern).MatchString(found[2]) {
		t.Fatalf("successful start left snapshots %v, want %v and the new snapshot", found, older[3:])
	}

	for i, file := range older[3:] {
		data, err := os.ReadFile(file)

		if err != nil || !bytes.Equal(data, contents[i+3]) {
			t.Fatalf("successful start changed %s, read error = %v", file, err)
		}
	}
}

// TestUpgradeTwoAtOnce checks that two starts succeed and only one applies the migrations.
func TestUpgradeTwoAtOnce(t *testing.T) {
	type result struct {
		applied []string
		err     error
	}

	for i := 1; i <= 5; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			dir := testDir(t)
			first, path := snapshotDB(t, dir)
			second, _ := snapshotDB(t, dir)
			logger, _ := snapshotLogger()
			start := make(chan struct{})
			results := make(chan result, 2)

			for _, db := range []*sql.DB{first, second} {
				go func(db *sql.DB) {
					<-start
					applied, err := store.Migrate(db, path, logger)
					results <- result{applied, err}
				}(db)
			}

			close(start)
			a, b := <-results, <-results

			if a.err != nil || b.err != nil {
				t.Fatalf("migration errors = %v, %v", a.err, b.err)
			}

			if a.applied == nil {
				a, b = b, a
			}

			if !slices.Equal(a.applied, []string{"0000_empty", "0001_init", "0002_catalog", "0003_reading", "0004_accounts", "0005_browse", "0006_library_origin", "0007_account_email", "0008_folders"}) || b.applied != nil {
				t.Fatalf("applied = %#v, %#v, want all three versions and nil", a.applied, b.applied)
			}
		})
	}
}

// TestUpgradeRefusesBrokenLinks checks that a missing parent rolls back the upgrade.
func TestUpgradeRefusesBrokenLinks(t *testing.T) {
	db, path := snapshotDB(t, testDir(t))
	snapshotExec(t, db, `CREATE TABLE parents (id INTEGER PRIMARY KEY);
		CREATE TABLE children (parent_id INTEGER REFERENCES parents(id));`)
	ctx := context.Background()
	conn, err := db.Conn(ctx)

	if err != nil {
		t.Fatal(err)
	}

	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF; INSERT INTO children VALUES (9); PRAGMA foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}

	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	files := fstest.MapFS{"0001_upgrade.sql": {Data: []byte("CREATE TABLE saved (id INTEGER)")}}
	logger, _ := snapshotLogger()
	_, err = store.MigrateFrom(db, path, files, logger)
	upgradeError(t, err, "children", "parents", "database was not changed")
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name IN ('saved', 'schema_migrations')"), 0)
	snapshotValue(t, db.QueryRow("SELECT parent_id FROM children"), 9)
	noSnapshots(t, path)
	snapshotExec(t, db, "INSERT INTO parents VALUES (9)")
	upgradeFrom(t, db, path, files, "0001_upgrade")
	expectSnapshot(t, path, "0001_upgrade")
}

// TestUpgradeKeepsChildRows checks that rebuilding a parent table preserves its child rows.
func TestUpgradeKeepsChildRows(t *testing.T) {
	db, path := snapshotDB(t, testDir(t))
	snapshotExec(t, db, `CREATE TABLE parents (id INTEGER PRIMARY KEY);
		CREATE TABLE children (parent_id INTEGER REFERENCES parents(id) ON DELETE CASCADE);
		INSERT INTO parents VALUES (1);
		INSERT INTO children VALUES (1);`)
	files := fstest.MapFS{"0001_rebuild.sql": {Data: []byte(`CREATE TABLE new_parents (id INTEGER PRIMARY KEY);
		INSERT INTO new_parents SELECT * FROM parents;
		DROP TABLE parents;
		ALTER TABLE new_parents RENAME TO parents;`)}}
	upgradeFrom(t, db, path, files, "0001_rebuild")
	snapshotValue(t, db.QueryRow("SELECT parent_id FROM children"), 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	for i := 0; i < 3; i++ {
		conn, err := db.Conn(ctx)

		if err != nil {
			t.Fatal(err)
		}

		defer conn.Close()
		snapshotValue(t, conn.QueryRowContext(ctx, "PRAGMA foreign_keys"), 1)
	}
}

func writeSnapshotFixture(t *testing.T, path string) {
	t.Helper()

	if err := os.WriteFile(path, []byte("keep this"), 0600); err != nil {
		t.Fatal(err)
	}
}

// TestSnapshotKeepsThree checks that cleanup keeps three snapshots and leaves unrelated entries alone.
func TestSnapshotKeepsThree(t *testing.T) {
	db, path := snapshotDB(t, testDir(t))
	snapshotExec(t, db, "CREATE TABLE saved (id INTEGER)")
	dir := filepath.Dir(path)
	fixtures := []string{
		path + ".0001_init.snap",
		filepath.Join(dir, "my-copy.snap"),
		path + ".20000101T000000.000Z.before-0001_test.snap.bak",
		filepath.Join(dir, "other.db.20000101T000000.000Z.before-0001_test.snap"),
	}

	for _, file := range fixtures {
		writeSnapshotFixture(t, file)
	}

	folder := path + ".20000101T000000.000Z.before-0002_test.snap"

	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}

	inside := filepath.Join(folder, "saved")
	writeSnapshotFixture(t, inside)
	link := path + ".20000101T000000.000Z.before-0003_test.snap"
	linkErr := os.Symlink(fixtures[1], link)
	files := fstest.MapFS{}

	for i := 1; i <= 6; i++ {
		version := fmt.Sprintf("%04d_test", i)
		files[version+".sql"] = &fstest.MapFile{}
		upgradeFrom(t, db, path, files, version)
	}

	found, err := filepath.Glob(path + ".*.before-*.snap")

	if err != nil {
		t.Fatal(err)
	}

	var kept []string

	for _, file := range found {
		if file != folder && file != link {
			_, version, _ := strings.Cut(file, ".before-")
			kept = append(kept, strings.TrimSuffix(version, ".snap"))
		}
	}

	if !slices.Equal(kept, []string{"0004_test", "0005_test", "0006_test"}) {
		t.Errorf("kept versions = %v", kept)
	}

	for _, file := range append(fixtures, inside) {
		data, err := os.ReadFile(file)

		if err != nil || string(data) != "keep this" {
			t.Errorf("%s = %q, error = %v", file, data, err)
		}
	}

	t.Run("symlink", func(t *testing.T) {
		if linkErr != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("cannot create symlink: %v", linkErr)
			}

			t.Fatal(linkErr)
		}

		target, err := os.Readlink(link)

		if err != nil || target != fixtures[1] {
			t.Fatalf("link target = %q, error = %v", target, err)
		}
	})
}

// TestSnapshotWrongClock checks that future timestamps do not evict the new snapshot.
func TestSnapshotWrongClock(t *testing.T) {
	db, path := snapshotDB(t, testDir(t))
	snapshotExec(t, db, "CREATE TABLE saved (id INTEGER)")

	for day := 1; day <= 3; day++ {
		writeSnapshotFixture(t, fmt.Sprintf("%s.209901%02dT000000.000Z.before-0001_test.snap", path, day))
	}

	upgradeFrom(t, db, path, fstest.MapFS{"0001_upgrade.sql": {}}, "0001_upgrade")
	found := snapshotFiles(t, path)

	if len(found) != 3 {
		t.Fatalf("snapshots = %v, want three", found)
	}

	if !slices.ContainsFunc(found, func(file string) bool {
		return strings.HasSuffix(file, ".before-0001_upgrade.snap")
	}) {
		t.Fatalf("new snapshot missing from %v", found)
	}
}

// TestSnapshotLeftoverPart checks that a stale part file does not block a new snapshot.
func TestSnapshotLeftoverPart(t *testing.T) {
	db, path := snapshotDB(t, testDir(t))
	snapshotExec(t, db, "CREATE TABLE saved (id INTEGER)")
	writeSnapshotFixture(t, path+".snap.part")
	upgradeFrom(t, db, path, fstest.MapFS{"0001_upgrade.sql": {}}, "0001_upgrade")
	expectSnapshot(t, path, "0001_upgrade")
}

// TestSnapshotNewDatabase checks that a fresh install and a repeat start leave no snapshots.
func TestSnapshotNewDatabase(t *testing.T) {
	dir := testDir(t)
	db, path := snapshotDB(t, dir)
	logger, _ := snapshotLogger()
	applied, err := store.Migrate(db, path, logger)

	if err != nil || !slices.Equal(applied, []string{"0000_empty", "0001_init", "0002_catalog", "0003_reading", "0004_accounts", "0005_browse", "0006_library_origin", "0007_account_email", "0008_folders"}) {
		t.Fatalf("applied = %v, error = %v", applied, err)
	}

	noSnapshots(t, path)

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, path = snapshotDB(t, dir)
	applied, err = store.Migrate(db, path, logger)

	if err != nil || applied != nil {
		t.Fatalf("applied = %v, want nil, error = %v", applied, err)
	}

	noSnapshots(t, path)
}

// TestSnapshotHoldsOldData checks that the snapshot contains the data and history from before the upgrade.
func TestSnapshotHoldsOldData(t *testing.T) {
	db, path := snapshotDB(t, testDir(t))
	snapshotExec(t, db, "CREATE TABLE saved (name TEXT); INSERT INTO saved VALUES ('old')")
	files := fstest.MapFS{"0001_start.sql": {}}
	upgradeFrom(t, db, path, files, "0001_start")
	first := expectSnapshot(t, path, "0001_start")

	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}

	files["0002_update.sql"] = &fstest.MapFile{Data: []byte("UPDATE saved SET name = 'new'")}
	upgradeFrom(t, db, path, files, "0002_update")
	snapshotValue(t, db.QueryRow("SELECT name FROM saved"), "new")
	snap, err := sql.Open("sqlite", expectSnapshot(t, path, "0002_update"))

	if err != nil {
		t.Fatal(err)
	}

	defer snap.Close()
	snapshotValue(t, snap.QueryRow("SELECT name FROM saved"), "old")
	snapshotValue(t, snap.QueryRow("PRAGMA integrity_check"), "ok")
	snapshotValue(t, snap.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE version = '0002_update'"), 0)
}

// TestSnapshotDatabaseFolderQuote checks that a folder name with an apostrophe works.
func TestSnapshotDatabaseFolderQuote(t *testing.T) {
	dir := filepath.Join(testDir(t), "reader's books")

	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}

	db, path := snapshotDB(t, dir)
	snapshotExec(t, db, "CREATE TABLE saved (id INTEGER)")
	upgradeFrom(t, db, path, fstest.MapFS{"0001_upgrade.sql": {}}, "0001_upgrade")
	expectSnapshot(t, path, "0001_upgrade")
}

// Snapshot names hold the migration name. tidySnapshots only recognises this shape, so "0002_add-files.sql" would leave snapshots that are never cleaned up.
func TestMigrationNames(t *testing.T) {
	files, err := filepath.Glob("../internal/store/migrations/*.sql")

	if err != nil {
		t.Fatal(err)
	}

	if len(files) == 0 {
		t.Fatal("no migration files found")
	}

	pattern := regexp.MustCompile(`^[0-9]{4}_[A-Za-z0-9_]+\.sql$`)

	for _, file := range files {
		name := filepath.Base(file)

		if !pattern.MatchString(name) {
			t.Errorf("migration name %q does not match required shape", name)
		}
	}
}
