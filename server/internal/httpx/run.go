package httpx

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// ErrCutOff means that some requests were still running when the grace time ended.
var ErrCutOff = errors.New("some requests were still running when the time to stop ran out")

const (
	// 10 seconds keeps an unfinished request header from holding a connection forever.
	readHeaderTimeout = 10 * time.Second
	// 30 seconds covers reading the request, including its body. Downloads can take longer.
	// A handler can ask for more time to read a large body with http.ResponseController.
	readTimeout = 30 * time.Second
	// 2 minutes is how long an open connection can wait for another request.
	idleTimeout = 2 * time.Minute
)

// 10 seconds to read headers, 30 seconds to read the whole request, and 2 minutes between
// requests are the limits NewServer sets. With all three at 0, it could wait forever.
func NewServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		IdleTimeout:       idleTimeout,
		// A zero WriteTimeout keeps a slow line from cutting a large book or audiobook short.
		WriteTimeout: 0,
	}
}

// Run answers requests on ln until ctx is cancelled, then waits up to grace for running requests.
// It returns nil only when every request has finished, so the caller can close the database safely.
func Run(ctx context.Context, ln net.Listener, handler http.Handler, grace time.Duration) error {
	srv := NewServer(handler)

	// Serve blocks, so it runs on its own goroutine and sends its result here.
	// Room for one value lets that goroutine end even before anybody reads it.
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	// Wait for whichever comes first.
	select {
	case err := <-served:
		// Serving failed by itself. Nobody asked it to stop.
		srv.Close()
		return err
	case <-ctx.Done():
	}

	// ctx is already cancelled, so the deadline needs a fresh parent.
	shut, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()

	// Shutdown refuses new connections at once and returns when the running requests are done.
	// Serve returns at the START of that, which is why its result does not mean "finished".
	err := srv.Shutdown(shut)

	if errors.Is(err, context.DeadlineExceeded) {
		// Close drops the connections that are left. It does not wait for their handlers.
		srv.Close()
		err = ErrCutOff
	}

	<-served

	return err
}
