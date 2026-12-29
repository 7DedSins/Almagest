package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/httpx"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/store"
	"github.com/7DedSins/Almagest/server/internal/version"
	"github.com/7DedSins/Almagest/server/internal/webdist"

	// Blank import: the driver's init registers the name "sqlite".
	_ "modernc.org/sqlite"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "serve":
		if err := serve(); err != nil {
			fmt.Fprintf(os.Stderr, "serve: %v\n", err)
			os.Exit(1)
		}

	case "scan":
		os.Exit(scanCommand(os.Args[2:], os.Stdout, os.Stderr))

	case "healthcheck":
		if err := healthcheck(); err != nil {
			fmt.Fprintf(os.Stderr, "healthcheck: %v\n", err)
			os.Exit(1)
		}

	case "version":
		// Prints "almagest dev" and two more lines. It reads no settings, so it also works when they are wrong.
		fmt.Print(version.Text())

	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func serve() (err error) {
	cfg, err := config.Load()

	if err != nil {
		return err
	}

	// Ctrl+C or Docker's SIGTERM cancels ctx, even while the database is being upgraded.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// After the first signal, stop restores the default action so a second Ctrl+C exits immediately.
	stopAfterSignal := context.AfterFunc(ctx, stop)
	defer stopAfterSignal()

	// JSON, one object per line, on stderr. nil keeps level Info, so Debug is dropped.
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	// The default Linux data folder gives path "/data/db/almagest.db". Open also enables WAL.
	db, path, err := store.Open(cfg.DataDir)

	if err != nil {
		return err
	}

	// This runs last, whichever return below is taken. "return err" first stores its value in the
	// named result err, so this function can still read it and change it.
	// "stopped" is therefore written only when nothing failed and the database is closed.
	defer func() {
		closeErr := db.Close()

		if err == nil {
			err = closeErr
		}

		if err == nil {
			logger.Info("stopped")
		}
	}()

	// applied is nil when every version was already recorded. slog prints that as null.
	applied, err := store.Migrate(db, path, logger)

	if err != nil {
		return err
	}

	logger.Info("database", "path", path, "journal", "wal", "applied", applied)

	// Err is nil until a signal arrives. One that came during the upgrade ends the program here.
	if ctx.Err() != nil {
		return nil
	}

	if len(cfg.Libraries) != 0 {
		// A mistake in the settings stops the start. A folder that is not there does not.
		scans, err := library.New(ctx, cfg, store.NewCatalog(db), cfg.DataDir, nil)

		if err != nil {
			return err
		}

		scanCtx, cancelScans := context.WithCancel(ctx)
		scansDone := make(chan struct{})
		// Deferred functions run in reverse order, so this one runs before db.Close above. A scan still writes to the database until then.
		defer func() {
			cancelScans()
			<-scansDone
		}()

		go func() {
			defer close(scansDone)
			scans.RunTimetable(scanCtx, logger)
		}()
	}

	// /healthz goes on our own mux so it serves only our routes.
	// Importing net/http/pprof adds /debug/pprof/ to the shared mux.
	mux := http.NewServeMux()

	// Register only. The handlers run later, on a request, not now.
	// readyz(db) runs now and returns the function that will see this database.
	mux.HandleFunc("/healthz", healthz)
	mux.HandleFunc("/readyz", readyz(db))

	// pages serves the embedded site. "/" matches only paths without their own registration.
	pages, err := webdist.Handler()

	if err != nil {
		return err
	}

	mux.Handle("/", pages)

	ln, err := net.Listen("tcp", cfg.Listen)

	if err != nil {
		return err
	}

	// The listener is open. "addr" is its own JSON field.
	logger.Info("serving", "addr", cfg.Listen)

	// Give requests 5 seconds to finish. Docker waits 10 seconds before it kills the process.
	err = httpx.Run(ctx, ln, httpx.SecureHeaders(mux), 5*time.Second)

	if errors.Is(err, httpx.ErrCutOff) {
		logger.Warn("some requests were cut off")
		return nil
	}

	return err
}

// healthz reports that the process is running. It does not touch the database.
func healthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	fmt.Fprintln(w, "ok")
}

func usage() {
	fmt.Fprintf(os.Stderr, "usage: almagest serve\n")
	fmt.Fprintln(os.Stderr, scanUsage)
	fmt.Fprintf(os.Stderr, "usage: almagest healthcheck\n")
	fmt.Fprintf(os.Stderr, "usage: almagest version\n")
}

// readyz reports whether this process can take traffic.
// The returned function closes over db. The body stays "ok" or "not ready"; the error text does not.
func readyz(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		if err := store.Ready(db); err != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}

		fmt.Fprintln(w, "ok")
	}
}

// readyURL is the URL the health-check process dials.
// Listen address ":8080" has no host, so the result is "http://127.0.0.1:8080/readyz".
// "127.0.0.1:9090" already names a host, so that host is kept.
func readyURL(addr string) string {
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}

	return "http://" + addr + "/readyz"
}

// healthcheck is a second process. It does not open the database and it does not stop serve.
// A 200 from /readyz returns nil, so main exits 0 and prints nothing. Any other result exits 1.
func healthcheck() error {
	cfg, err := config.Load()

	if err != nil {
		return err
	}

	// Two seconds. Past that, Get returns an error instead of waiting.
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(readyURL(cfg.Listen))

	if err != nil {
		return err
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("readyz returned %s", resp.Status)
	}

	return nil
}
