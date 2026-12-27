package tests

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/httpx"
)

func TestShutdownDrainsRequest(t *testing.T) {
	ln := &shutdownListener{Listener: loopbackListener(t), closed: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{}, 1)
	defer close(release)
	finished := make(chan struct{})
	run := make(chan error, 1)
	go func() {
		err := httpx.Run(ctx, ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer close(finished)
			close(started)
			<-release
			fmt.Fprint(w, "full answer")
		}), 5*time.Second)

		select {
		case <-finished:
		default:
			err = fmt.Errorf("Run returned before the handler finished: %v", err)
		}

		run <- err
	}()

	response := requestDuringShutdown(t, ln.Addr().String())
	waitForShutdown(t, started)
	cancel()
	waitForShutdown(t, ln.closed)

	select {
	case err := <-run:
		t.Fatalf("Run returned with a request still running: %v", err)
	default:
	}

	// Release the handler now. The deferred close releases it if a check above fails.
	release <- struct{}{}

	if got := waitForShutdown(t, response); got.err != nil || got.status != http.StatusOK || got.body != "full answer" {
		t.Fatalf("response = %d with body %q and error %v", got.status, got.body, got.err)
	}

	if err := waitForShutdown(t, run); err != nil {
		t.Fatal(err)
	}

	conn, err := net.DialTimeout("tcp", ln.Addr().String(), time.Second)

	if err == nil {
		conn.Close()
		t.Fatal("a new connection succeeded after shutdown")
	}
}

func TestShutdownCutsOffRequest(t *testing.T) {
	ln := loopbackListener(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	run := make(chan error, 1)
	const grace = 100 * time.Millisecond
	go func() {
		run <- httpx.Run(ctx, ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			<-release
		}), grace)
	}()

	response := requestDuringShutdown(t, ln.Addr().String())
	waitForShutdown(t, started)
	start := time.Now()
	cancel()
	err := waitForShutdown(t, run)
	elapsed := time.Since(start)

	if !errors.Is(err, httpx.ErrCutOff) {
		t.Fatalf("Run returned %v, want ErrCutOff", err)
	}

	if elapsed < grace || elapsed > grace+time.Second {
		t.Fatalf("Run returned after %s, want about %s", elapsed, grace)
	}

	if got := waitForShutdown(t, response); got.err == nil || errors.Is(got.err, context.DeadlineExceeded) {
		t.Fatalf("cut-off request error = %v, want the connection to close", got.err)
	}
}

func TestShutdownReturnsListenerError(t *testing.T) {
	ln := loopbackListener(t)

	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}

	run := make(chan error, 1)
	go func() {
		run <- httpx.Run(context.Background(), ln, http.NotFoundHandler(), time.Second)
	}()

	if err := waitForShutdown(t, run); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Run returned %v, want the closed listener error", err)
	}
}

type shutdownListener struct {
	net.Listener
	closed chan struct{}
}

func (ln *shutdownListener) Close() error {
	err := ln.Listener.Close()

	if err == nil {
		close(ln.closed)
	}

	return err
}

func loopbackListener(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { ln.Close() })
	return ln
}

type shutdownResponse struct {
	status int
	body   string
	err    error
}

func requestDuringShutdown(t *testing.T, addr string) <-chan shutdownResponse {
	t.Helper()
	result := make(chan shutdownResponse, 1)
	client := &http.Client{Timeout: 5 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	go func() {
		resp, err := client.Get("http://" + addr)

		if err != nil {
			result <- shutdownResponse{err: err}
			return
		}

		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)

		result <- shutdownResponse{status: resp.StatusCode, body: string(body), err: err}
	}()

	return result
}

func waitForShutdown[T any](t *testing.T, result <-chan T) T {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()

	select {
	case value := <-result:
		return value
	case <-timer.C:
		t.Fatal("timed out waiting for shutdown test")
		var zero T
		return zero
	}
}
