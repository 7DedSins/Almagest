package tests

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/source"
)

var errStorage = errors.New("input/output error")

// goProbe starts a Probe in its own goroutine and returns when nothing moves any more. The answer comes through the channel.
func goProbe(ctx context.Context, gate *mountio.Gate) <-chan error {
	answer := make(chan error, 1)

	go func() {
		_, err := gate.Probe(ctx)
		answer <- err
	}()

	synctest.Wait()
	return answer
}

// answered gives the error of a call that must have ended by now. No pretend time passes here.
func answered(t *testing.T, what string, answer <-chan error) error {
	t.Helper()

	select {
	case err := <-answer:
		return err
	default:
		t.Errorf("%s is still waiting, want an answer by now", what)
		return nil
	}
}

// closeDoor makes the storage fail three times in a row.
func closeDoor(t *testing.T, gate *mountio.Gate, fake *fakeSource) {
	t.Helper()
	fake.setPlan("Open", 0, fakePlan{err: errStorage, remaining: 3})

	for range 3 {
		if _, err := gate.Open(t.Context(), "book"); !errors.Is(err, errStorage) {
			t.Errorf("Open = %v, want the storage error", err)
		}
	}

	wantStatus(t, gate, mountio.Status{State: mountio.Unreachable, Detail: "input/output error"})
}

func wantStatus(t *testing.T, gate *mountio.Gate, want mountio.Status) {
	t.Helper()

	if got := gate.Status(); got != want {
		t.Errorf("status = %+v, want %+v", got, want)
	}
}

// wantRefused checks that a call ended with ErrUnreachable and nothing else.
func wantRefused(t *testing.T, what string, err error) {
	t.Helper()

	if !errors.Is(err, mountio.ErrUnreachable) || errors.Is(err, mountio.ErrStalled) {
		t.Errorf("%s = %v, want ErrUnreachable and not ErrStalled", what, err)
	}
}

func newGate(t *testing.T, limits mountio.Limits) (*mountio.Gate, *fakeSource) {
	t.Helper()
	fake := newFakeSource()
	fake.write("book", "abcdefgh", sourceStamp)
	return mustDoor(t, limits).Source(fake), fake
}

func TestGateWaitingCallEndsWhenDoorCloses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := testLimits(1)
		limits.Failures = 1
		gate, fake := newGate(t, limits)
		release := make(chan struct{})
		fake.setPlan("Probe", 0, fakePlan{hang: release})
		first := goProbe(t.Context(), gate)
		second := goProbe(t.Context(), gate)
		time.Sleep(60 * time.Second)
		synctest.Wait()

		if err := answered(t, "the hanging call", first); !errors.Is(err, mountio.ErrStalled) {
			t.Errorf("hanging call = %v, want ErrStalled", err)
		}

		wantRefused(t, "waiting call", answered(t, "the waiting call", second))

		if got := fake.callCount("Probe", 0); got != 1 {
			t.Errorf("the driver was asked %d times, want 1", got)
		}

		close(release)
	})
}

func TestGateHangingTest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate, fake := newGate(t, testLimits(4))
		closeDoor(t, gate, fake)
		release := make(chan struct{})
		fake.setPlan("Probe", 0, fakePlan{hang: release})
		time.Sleep(30 * time.Second)
		test := goProbe(t.Context(), gate)
		wantRefused(t, "call during the test", answered(t, "the call during the test", goProbe(t.Context(), gate)))
		time.Sleep(60 * time.Second)
		synctest.Wait()
		wantRefused(t, "call that tested", answered(t, "the call that tested", test))
		wantStatus(t, gate, mountio.Status{State: mountio.Unreachable, Detail: mountio.ErrStalled.Error(), Stuck: 1})
		close(release)
		fake.setPlan("Probe", 0, fakePlan{})
		time.Sleep(29 * time.Second)
		wantRefused(t, "call after 29 seconds", answered(t, "the call after 29 seconds", goProbe(t.Context(), gate)))

		if got := fake.callCount("Probe", 0); got != 1 {
			t.Errorf("the driver was asked %d times before the pause was over, want 1", got)
		}

		time.Sleep(time.Second)

		if err := answered(t, "the call after 30 seconds", goProbe(t.Context(), gate)); err != nil {
			t.Errorf("call after 30 seconds = %v, want nil", err)
		}

		// A good Probe alone does not make the storage healthy. A good List does.
		wantStatus(t, gate, mountio.Status{State: mountio.Degraded, Detail: mountio.ErrStalled.Error()})

		if _, err := source.ListAll(t.Context(), gate, "."); err != nil {
			t.Errorf("List = %v, want nil", err)
		}

		wantStatus(t, gate, mountio.Status{State: mountio.OK})
	})
}

func TestGateCancelledTest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate, fake := newGate(t, testLimits(4))
		closeDoor(t, gate, fake)
		release := make(chan struct{})
		fake.setPlan("Probe", 0, fakePlan{hang: release})
		time.Sleep(30 * time.Second)
		ctx, cancel := context.WithCancel(t.Context())
		test := goProbe(ctx, gate)
		cancel()
		synctest.Wait()

		if err := answered(t, "the cancelled test", test); !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled test = %v, want context.Canceled", err)
		}

		// The next call tests at once, although the cancelled one still hangs.
		fake.setPlan("Probe", 0, fakePlan{})

		if err := answered(t, "the next call", goProbe(t.Context(), gate)); err != nil {
			t.Errorf("next call = %v, want nil", err)
		}

		close(release)
	})
}

func TestGateTestFindsNoFolder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		door := mustDoor(t, testLimits(1))
		fake := newFakeSource()
		books, audiobooks := door.Source(fake), door.Source(newFakeSource())
		closeDoor(t, books, fake)
		fake.unreachable = true
		time.Sleep(30 * time.Second)
		wantRefused(t, "call that tested", answered(t, "the call that tested", goProbe(t.Context(), books)))
		wantStatus(t, books, mountio.Status{State: mountio.Unreachable, Detail: "the library folder is not there"})

		// Another folder of the same storage may be fine, so there is no new pause for it.
		if err := answered(t, "the other source", goProbe(t.Context(), audiobooks)); err != nil {
			t.Errorf("other source = %v, want nil", err)
		}

		wantStatus(t, audiobooks, mountio.Status{State: mountio.Degraded, Detail: "input/output error"})
		wantStatus(t, books, mountio.Status{State: mountio.Unreachable, Detail: "the library folder is not there"})
	})
}

func TestGateNotMountedIsNoFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		door := mustDoor(t, testLimits(1))
		fake := newFakeSource()
		fake.setPlan("List", 0, fakePlan{err: source.ErrNotMounted, remaining: -1})
		books, audiobooks := door.Source(fake), door.Source(newFakeSource())

		for range 4 {
			if _, err := source.ListAll(t.Context(), books, "."); !errors.Is(err, source.ErrNotMounted) {
				t.Errorf("List = %v, want ErrNotMounted every time", err)
			}
		}

		wantStatus(t, books, mountio.Status{State: mountio.Unreachable, Detail: source.ErrNotMounted.Error()})
		wantStatus(t, audiobooks, mountio.Status{State: mountio.OK})
	})
}

func TestGateEndOfFileIsGood(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate, fake := newGate(t, testLimits(1))
		file, err := gate.Open(t.Context(), "book")

		if err != nil {
			t.Fatal(err)
		}

		fake.setPlan("ReadAt", 0, fakePlan{err: errStorage, remaining: 2})

		// The first two reads fail. The other three are past the end of the file.
		for range 5 {
			_, _ = file.ReadAt(make([]byte, 1), 100)
		}

		wantStatus(t, gate, mountio.Status{State: mountio.OK})

		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
}

func TestGateCancelTakesNoTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate, fake := newGate(t, testLimits(1))
		release := make(chan struct{})
		fake.setPlan("Probe", 0, fakePlan{hang: release})
		ctx, cancel := context.WithCancel(t.Context())
		hanging := goProbe(ctx, gate)
		waiting := goProbe(ctx, gate)
		cancel()
		synctest.Wait()

		for name, answer := range map[string]<-chan error{"hanging": hanging, "waiting": waiting} {
			if err := answered(t, "the cancelled "+name+" call", answer); !errors.Is(err, context.Canceled) {
				t.Errorf("%s call = %v, want context.Canceled", name, err)
			}
		}

		// The driver is still inside, so its place is still taken.
		wantStatus(t, gate, mountio.Status{State: mountio.OK, Active: 1})
		time.Sleep(60 * time.Second)
		synctest.Wait()
		wantStatus(t, gate, mountio.Status{State: mountio.Degraded, Detail: mountio.ErrStalled.Error(), Stuck: 1})
		close(release)
	})
}

// TestGateLatePage checks that no page arrives after List has returned, after a stall and after a cancel.
func TestGateLatePage(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			gate, fake := newGate(t, testLimits(1))
			fake.write("second", "x", sourceStamp)
			fake.write("third", "x", sourceStamp)
			release := make(chan struct{})
			fake.setPlan("List", 2, fakePlan{hang: release})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			// pages has no lock on purpose. The receiver runs in this goroutine, and the race detector would notice another one.
			pages := 0
			want := mountio.ErrStalled

			if cancelled {
				want = context.Canceled
				time.AfterFunc(time.Second, cancel)
			}

			err := gate.List(ctx, ".", func([]source.Entry) error {
				pages++
				return nil
			})

			if !errors.Is(err, want) {
				t.Errorf("List = %v, want %v", err, want)
			}

			close(release)
			synctest.Wait()

			if pages != 1 {
				t.Errorf("the receiver got %d pages, want 1", pages)
			}

			if got := gate.Status(); got.Active != 0 || got.Stuck != 0 {
				t.Errorf("status after the late page = %+v, want nobody inside", got)
			}
		})
	}
}

// deafSource hands over ten pages and ignores every error and every cancel.
type deafSource struct{ *fakeSource }

func (d *deafSource) List(_ context.Context, _ string, page func([]source.Entry) error) error {
	for range 10 {
		_ = page([]source.Entry{{Name: "book"}})
	}

	return nil
}

// TestGateCancelInReceiver cancels while the receiver works, and the driver goes on as if nothing happened.
// Go picks by chance between a page and a cancel that are both ready, so this runs 50 times.
func TestGateCancelInReceiver(t *testing.T) {
	for range 50 {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			gate := mustDoor(t, testLimits(1)).Source(&deafSource{newFakeSource()})
			pages := 0
			err := gate.List(ctx, ".", func([]source.Entry) error {
				pages++
				cancel()
				return nil
			})

			synctest.Wait()

			if !errors.Is(err, context.Canceled) || pages != 1 {
				t.Errorf("List = %d pages and %v, want 1 page and context.Canceled", pages, err)
			}
		})
	}
}

// obedientSource listens to its ctx, as a driver for S3 can.
type obedientSource struct{ *fakeSource }

func (o *obedientSource) Probe(ctx context.Context) (source.ProbeResult, error) {
	<-ctx.Done()
	return source.ProbeResult{}, ctx.Err()
}

// TestGateTellsDriverToStop checks that such a driver gives its place back right after a stall.
func TestGateTellsDriverToStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := mustDoor(t, testLimits(1)).Source(&obedientSource{newFakeSource()})

		if _, err := gate.Probe(t.Context()); !errors.Is(err, mountio.ErrStalled) {
			t.Errorf("Probe = %v, want ErrStalled", err)
		}

		synctest.Wait()

		if got := gate.Status().Stuck; got != 0 {
			t.Errorf("%d calls still hang, want 0", got)
		}
	})
}

func TestGateCloseWhenFullOfHangingCalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := testLimits(1)
		limits.Stuck = 1
		gate, fake := newGate(t, limits)
		first, err := gate.Open(t.Context(), "book")

		if err != nil {
			t.Fatal(err)
		}

		second, err := gate.Open(t.Context(), "book")

		if err != nil {
			t.Fatal(err)
		}

		release := make(chan struct{})
		fake.setPlan("Probe", 0, fakePlan{hang: release})

		if _, err := gate.Probe(t.Context()); !errors.Is(err, mountio.ErrStalled) {
			t.Errorf("Probe = %v, want ErrStalled", err)
		}

		if _, err := first.ReadAt(make([]byte, 1), 0); !errors.Is(err, mountio.ErrUnreachable) {
			t.Errorf("ReadAt = %v, want ErrUnreachable", err)
		}

		if err := first.Close(); err != nil {
			t.Errorf("Close = %v, want nil", err)
		}

		// A Close that hangs is counted like every other hanging call.
		fake.setPlan("Close", 0, fakePlan{hang: release})

		if err := second.Close(); !errors.Is(err, mountio.ErrStalled) {
			t.Errorf("hanging Close = %v, want ErrStalled", err)
		}

		wantStatus(t, gate, mountio.Status{State: mountio.Unreachable, Detail: mountio.ErrStalled.Error(), Stuck: 2})
		close(release)
		synctest.Wait()
		wantStatus(t, gate, mountio.Status{State: mountio.Degraded, Detail: mountio.ErrStalled.Error()})
	})
}

// TestGateHangingCallsTakePlaces checks that two calls that count as hanging leave only two of the four places.
// Without that, seven threads could hang in the end and not four.
func TestGateHangingCallsTakePlaces(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate, fake := newGate(t, testLimits(4))
		release := make(chan struct{})
		fake.setPlan("Probe", 0, fakePlan{hang: release})
		goProbe(t.Context(), gate)
		goProbe(t.Context(), gate)
		time.Sleep(60 * time.Second)
		synctest.Wait()
		wantStatus(t, gate, mountio.Status{State: mountio.Degraded, Detail: mountio.ErrStalled.Error(), Stuck: 2})

		// A good List sets the failures back to 0. The two hanging calls still say that something is wrong.
		if _, err := source.ListAll(t.Context(), gate, "."); err != nil {
			t.Errorf("List = %v, want nil", err)
		}

		wantStatus(t, gate, mountio.Status{State: mountio.Degraded, Detail: mountio.ErrStalled.Error(), Stuck: 2})

		for range 4 {
			goProbe(t.Context(), gate)
		}

		wantStatus(t, gate, mountio.Status{State: mountio.Degraded, Detail: mountio.ErrStalled.Error(), Active: 2, Stuck: 2})

		if got := fake.callCount("Probe", 0); got != 4 {
			t.Errorf("%d calls reached the driver, want 4", got)
		}

		close(release)
	})
}

// TestGatePageAtTheLastMoment lets the page and the end of the 60 seconds come at the same moment. Either one may win,
// but a List that says "no answer" must not have handed over a page. The winner is chance, so this runs many times.
func TestGatePageAtTheLastMoment(t *testing.T) {
	for range 300 {
		synctest.Test(t, func(t *testing.T) {
			gate, fake := newGate(t, testLimits(1))
			fake.setPlan("List", 1, fakePlan{wait: 60 * time.Second})
			pages := 0
			err := gate.List(t.Context(), ".", func([]source.Entry) error {
				pages++
				return nil
			})

			if err == nil && pages != 1 || err != nil && (pages != 0 || !errors.Is(err, mountio.ErrStalled)) {
				t.Errorf("List = %d pages and %v, want 1 page and nil, or 0 pages and ErrStalled", pages, err)
			}

			synctest.Wait()
		})
	}
}

// TestGateNoPageAfterCancel cancels right before the driver hands over a page.
func TestGateNoPageAfterCancel(t *testing.T) {
	for range 50 {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			gate := mustDoor(t, testLimits(1)).Source(&cancellingSource{newFakeSource(), cancel})
			pages := 0
			err := gate.List(ctx, ".", func([]source.Entry) error {
				pages++
				return nil
			})

			synctest.Wait()

			if !errors.Is(err, context.Canceled) || pages != 0 {
				t.Errorf("List = %d pages and %v, want 0 pages and context.Canceled", pages, err)
			}
		})
	}
}

type cancellingSource struct {
	*fakeSource
	cancel context.CancelFunc
}

func (c *cancellingSource) List(_ context.Context, _ string, page func([]source.Entry) error) error {
	c.cancel()
	return page([]source.Entry{{Name: "book"}})
}
