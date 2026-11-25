package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/7DedSins/Almagest/server/internal/store"
	"github.com/7DedSins/Almagest/server/internal/webdist"
	"gopkg.in/yaml.v3"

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

	case "healthcheck":
		if err := healthcheck(); err != nil {
			fmt.Fprintf(os.Stderr, "healthcheck: %v\n", err)
			os.Exit(1)
		}

	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func serve() error {
	addr, err := listenAddr()

	if err != nil {
		return err
	}

	// JSON, one object per line, on stderr. nil keeps level Info, so Debug is dropped.
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	// Open does not create the file. The name is a pool handle until the first SQL call.
	db, err := sql.Open("sqlite", "almagest.db")

	if err != nil {
		return err
	}

	defer db.Close()

	// WAL is stored in the database file. Later opens keep it.
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		return err
	}

	// applied is nil when every version was already recorded. slog prints that as null.
	applied, err := store.Migrate(db, "almagest.db")

	if err != nil {
		return err
	}

	logger.Info("database", "path", "almagest.db", "journal", "wal", "applied", applied)

	// Register only. The handlers run later, on a request, not now.
	// readyz(db) runs now and returns the function that will see this database.
	http.HandleFunc("/healthz", healthz)
	http.HandleFunc("/readyz", readyz(db))

	// pages serves the embedded site. "/" matches only paths without their own registration.
	pages, err := webdist.Handler()

	if err != nil {
		return err
	}

	http.Handle("/", pages)

	srv := &http.Server{Addr: addr}

	// Cancelling ctx is the Ctrl+C signal. stop unsubscribes when serve returns.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go shutdownOnCancel(ctx, srv)

	// Written now, before ListenAndServe blocks. "addr" is its own JSON field.
	logger.Info("serving", "addr", addr)
	err = srv.ListenAndServe()

	if errors.Is(err, http.ErrServerClosed) {
		// Shutdown finished. A log record, not a plain "stopped" line.
		logger.Info("stopped")
		return nil
	}

	return err
}

func listenAddr() (string, error) {
	addr := ":8080"

	path := os.Getenv("ALMAGEST_CONFIG")

	if path != "" {
		b, err := os.ReadFile(path)

		if err != nil {
			return "", err
		}

		var cfg fileConfig

		if err := yaml.Unmarshal(b, &cfg); err != nil {
			return "", err
		}

		if cfg.Server.Listen != "" {
			addr = cfg.Server.Listen
		}
	}

	if v := os.Getenv("ALMAGEST_SERVER_LISTEN"); v != "" {
		addr = v
	}

	return addr, nil
}

// fileConfig is the part of the YAML file this program reads.
// Keys with no field here are ignored.
type fileConfig struct {
	Server struct {
		Listen string `yaml:"listen"`
	} `yaml:"server"`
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

// shutdownOnCancel waits until ctx is cancelled, then stops srv.
// It does not handle HTTP. ListenAndServe calls healthz on another goroutine.
func shutdownOnCancel(ctx context.Context, srv *http.Server) {
	<-ctx.Done()

	// WithTimeout returns immediately. The deadline cancels shut five seconds later.
	shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(shut)
}

func usage() {
	fmt.Fprintf(os.Stderr, "usage: almagest serve\n")
	fmt.Fprintf(os.Stderr, "usage: almagest healthcheck\n")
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
	addr, err := listenAddr()

	if err != nil {
		return err
	}

	// Two seconds. Past that, Get returns an error instead of waiting.
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(readyURL(addr))

	if err != nil {
		return err
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("readyz returned %s", resp.Status)
	}

	return nil
}
