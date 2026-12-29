package tests

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"testing"
	"testing/synctest"
	"time"

	"github.com/7DedSins/Almagest/server/internal/mountio"
)

func TestGateReadPiecesAndLatePiece(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := testLimits(1)
		fake := newFakeSource()
		fake.write("book", "abcdefgh", sourceStamp)
		fake.setPlan("ReadAt", 0, fakePlan{wait: 59 * time.Second})
		gate := mustDoor(t, limits).Source(fake)
		file, err := gate.Open(t.Context(), "book")

		if err != nil {
			t.Fatalf("Open(book) error = %v, want nil", err)
		}

		buf := make([]byte, 8)
		readResult := make(chan struct {
			n   int
			err error
		}, 1)
		go func() {
			n, readErr := file.ReadAt(buf, 0)
			readResult <- struct {
				n   int
				err error
			}{n, readErr}
		}()

		waitBubble(t)

		for range 2 {
			time.Sleep(59 * time.Second)
			waitBubble(t)
		}

		result := <-readResult

		if result.n != 8 || result.err != nil || string(buf) != "abcdefgh" {
			t.Errorf("two 59 second pieces = %q, %d, %v, want abcdefgh, 8 and nil", buf, result.n, result.err)
		}

		if err := file.Close(); err != nil {
			t.Errorf("Close = %v, want nil", err)
		}

		stalledSource := newFakeSource()
		stalledSource.write("book", "abcdefgh", sourceStamp)
		release := make(chan struct{})
		stalledSource.setPlan("ReadAt", 0, fakePlan{hang: release})
		stalledFile, err := mustDoor(t, limits).Source(stalledSource).Open(t.Context(), "book")

		if err != nil {
			t.Fatalf("second Open error = %v, want nil", err)
		}

		readBuf := []byte("xxxxxxxx")
		resultChan := make(chan struct {
			n   int
			err error
		}, 1)
		go func() {
			n, readErr := stalledFile.ReadAt(readBuf, 0)
			resultChan <- struct {
				n   int
				err error
			}{n, readErr}
		}()

		waitBubble(t)
		time.Sleep(60 * time.Second)
		waitBubble(t)
		result = <-resultChan

		if result.n != 0 || !errors.Is(result.err, mountio.ErrStalled) || string(readBuf) != "xxxxxxxx" {
			t.Errorf("hung piece read = %q, %d, %v, want unchanged buffer, 0 and ErrStalled", readBuf, result.n, result.err)
		}

		close(release)
		waitBubble(t)

		if string(readBuf) != "xxxxxxxx" {
			t.Errorf("late piece changed caller buffer to %q, want xxxxxxxx", readBuf)
		}

		_ = stalledFile.Close()

		partial := newFakeSource()
		partial.write("book", "abcdefgh", sourceStamp)
		late := make(chan struct{})
		partial.setSequence("ReadAt", fakePlan{}, fakePlan{hang: late})
		partialFile, err := mustDoor(t, limits).Source(partial).Open(t.Context(), "book")

		if err != nil {
			t.Fatalf("partial Open error = %v, want nil", err)
		}

		partialBuf := []byte("xxxxxxxx")
		partialResult := make(chan struct {
			n   int
			err error
		}, 1)
		go func() {
			n, readErr := partialFile.ReadAt(partialBuf, 0)
			partialResult <- struct {
				n   int
				err error
			}{n, readErr}
		}()

		waitBubble(t)
		time.Sleep(60 * time.Second)
		waitBubble(t)
		partialRead := <-partialResult

		if partialRead.n != 4 || !errors.Is(partialRead.err, mountio.ErrStalled) || string(partialBuf) != "abcdxxxx" {
			t.Errorf("partial hung read = %q, %d, %v, want abcdxxxx, 4 and ErrStalled", partialBuf, partialRead.n, partialRead.err)
		}

		close(late)
		waitBubble(t)

		if string(partialBuf) != "abcdxxxx" {
			t.Errorf("late second piece changed buffer to %q, want abcdxxxx", partialBuf)
		}

		_ = partialFile.Close()
	})
}

func TestGateOpenLateFileIsClosed(t *testing.T) {
	for _, afterCancel := range []bool{false, true} {
		t.Run(map[bool]string{false: "stall", true: "cancel"}[afterCancel], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				limits := testLimits(1)
				fake := newFakeSource()
				fake.write("book", "text", sourceStamp)
				release := make(chan struct{})
				fake.setPlan("Open", 0, fakePlan{hang: release})
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				gate := mustDoor(t, limits).Source(fake)
				result := make(chan error, 1)
				go func() {
					file, err := gate.Open(ctx, "book")

					if file != nil {
						_ = file.Close()
					}

					result <- err
				}()

				waitBubble(t)
				var stallErr error

				if afterCancel {
					cancel()
				} else {
					time.Sleep(60 * time.Second)
					waitBubble(t)
					stallErr = <-result
				}

				close(release)
				waitBubble(t)

				if !afterCancel && !errors.Is(stallErr, mountio.ErrStalled) {
					t.Errorf("Open after stall = %v, want ErrStalled", stallErr)
				}

				if afterCancel {
					if err := <-result; !errors.Is(err, context.Canceled) {
						t.Errorf("cancelled Open = %v, want context.Canceled", err)
					}
				}

				if got := fake.callCount("Close", 0); got != 1 {
					t.Errorf("late file Close calls = %d, want 1", got)
				}
			})
		})
	}
}

func TestGateCloseRules(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := testLimits(1)
		fake := newFakeSource()
		fake.write("book", "data", sourceStamp)
		gate := mustDoor(t, limits).Source(fake)
		file, err := gate.Open(t.Context(), "book")

		if err != nil {
			t.Fatalf("Open(book) error = %v, want nil", err)
		}

		buf := []byte("zz")

		if n, err := file.ReadAt(buf, -1); n != 0 || err == nil {
			t.Errorf("negative ReadAt = %d, %v, want 0 and an error", n, err)
		}

		if got := fake.callCount("ReadAt", 0); got != 0 {
			t.Errorf("driver ReadAt calls for negative offset = %d, want 0", got)
		}

		if err := file.Close(); err != nil {
			t.Errorf("Close = %v, want nil", err)
		}

		if err := file.Close(); !errors.Is(err, fs.ErrClosed) {
			t.Errorf("second Close = %v, want fs.ErrClosed", err)
		}

		if n, err := file.ReadAt(buf, 0); n != 0 || !errors.Is(err, fs.ErrClosed) {
			t.Errorf("ReadAt after Close = %d, %v, want 0 and fs.ErrClosed", n, err)
		}

		if got := fake.callCount("ReadAt", 0); got != 0 {
			t.Errorf("driver ReadAt calls after Close = %d, want 0", got)
		}

		if n, err := file.ReadAt(buf, -1); n != 0 || !errors.Is(err, fs.ErrClosed) {
			t.Errorf("negative ReadAt after Close = %d, %v, want 0 and fs.ErrClosed", n, err)
		}

		if got := bytes.Equal(buf, []byte("zz")); !got {
			t.Errorf("buffer after refused ReadAt = %q, want zz", buf)
		}

		closedSource := newFakeSource()
		closedSource.write("book", "data", sourceStamp)
		closedGate := mustDoor(t, limits).Source(closedSource)
		closedFile, err := closedGate.Open(t.Context(), "book")

		if err != nil {
			t.Fatalf("Open before closing Door = %v, want nil", err)
		}

		failure := errors.New("storage error")
		closedSource.setPlan("Probe", 0, fakePlan{err: failure, remaining: -1})

		for range 3 {
			_, _ = closedGate.Probe(t.Context())
		}

		if got := closedGate.Status().State; got != mountio.Unreachable {
			t.Fatalf("state before Close = %q, want UNREACHABLE", got)
		}

		if err := closedFile.Close(); err != nil {
			t.Errorf("Close with closed Door = %v, want nil", err)
		}
	})
}

func TestGateCancelWaitingAndHangingCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := testLimits(1)
		fake := newFakeSource()
		release := make(chan struct{})
		fake.setPlan("Probe", 0, fakePlan{hang: release})
		gate := mustDoor(t, limits).Source(fake)
		driverCtx, cancelDriver := context.WithCancel(t.Context())
		first := make(chan error, 1)
		go func() {
			_, err := gate.Probe(driverCtx)
			first <- err
		}()

		waitBubble(t)
		waitingCtx, cancelWaiting := context.WithCancel(t.Context())
		waiting := make(chan error, 1)
		go func() {
			_, err := gate.Probe(waitingCtx)
			waiting <- err
		}()

		waitBubble(t)
		cancelWaiting()
		waitBubble(t)

		if err := <-waiting; !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled waiter = %v, want context.Canceled", err)
		}

		if got := fake.callCount("Probe", 0); got != 1 {
			t.Errorf("driver calls after cancelled waiter = %d, want 1", got)
		}

		cancelDriver()
		waitBubble(t)

		if err := <-first; !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled hanging caller = %v, want context.Canceled", err)
		}

		time.Sleep(60 * time.Second)
		waitBubble(t)

		if got := gate.Status().Stuck; got != 1 {
			t.Errorf("Stuck after cancelled hanging call stall = %d, want 1", got)
		}

		close(release)
		waitBubble(t)
	})
}

func TestGateCloseWhenFullAndCloseStall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := testLimits(1)
		fake := newFakeSource()
		fake.write("book", "text", sourceStamp)
		release := make(chan struct{})
		fake.setPlan("Probe", 0, fakePlan{hang: release})
		gate := mustDoor(t, limits).Source(fake)
		file, err := gate.Open(t.Context(), "book")

		if err != nil {
			t.Fatalf("initial Open = %v, want nil", err)
		}

		probe := make(chan error, 1)
		go func() {
			_, err := gate.Probe(t.Context())
			probe <- err
		}()

		waitBubble(t)
		closeRelease := make(chan struct{})
		fake.setPlan("Close", 0, fakePlan{hang: closeRelease})
		closeErr := make(chan error, 1)
		go func() { closeErr <- file.Close() }()
		waitBubble(t)
		time.Sleep(60 * time.Second)
		waitBubble(t)

		if err := <-closeErr; !errors.Is(err, mountio.ErrStalled) {
			t.Errorf("hung Close = %v, want ErrStalled", err)
		}

		close(closeRelease)
		close(release)
		waitBubble(t)

		if err := <-probe; !errors.Is(err, mountio.ErrStalled) {
			t.Errorf("hung Probe = %v, want ErrStalled", err)
		}
	})
}
