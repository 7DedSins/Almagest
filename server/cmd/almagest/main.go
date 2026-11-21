package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"time"

	"gopkg.in/yaml.v3"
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

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	// Register only. healthz runs later, on a request, not now.
	http.HandleFunc("/healthz", healthz)
	srv := &http.Server{Addr: addr}

	// Cancelling ctx is the Ctrl+C signal. stop unsubscribes when serve returns.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go shutdownOnCancel(ctx, srv)

	logger.Info("serving", "addr", addr)
	err = srv.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		fmt.Println("stopped")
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
}
