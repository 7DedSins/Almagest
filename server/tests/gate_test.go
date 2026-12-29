package tests

import (
	"errors"
	"fmt"
	"io/fs"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/source"
)

func testLimits(parallel int) mountio.Limits {
	return mountio.Limits{Parallel: parallel, Stuck: 4, Stall: 60 * time.Second, Failures: 3, Pause: 30 * time.Second, Piece: 4}
}

func mustDoor(t *testing.T, limits mountio.Limits) *mountio.Door {
	t.Helper()
	door, err := mountio.NewDoor(limits)

	if err != nil {
		t.Fatalf("NewDoor(%+v) error = %v, want nil", limits, err)
	}

	return door
}

func waitBubble(t *testing.T) {
	t.Helper()
	synctest.Wait()
}

func TestLimitsForAndNewDoor(t *testing.T) {
	for _, test := range []struct {
		profile string
		want    mountio.Limits
	}{
		{source.ProfileSlow, mountio.Limits{Parallel: 1, Stuck: 4, Stall: 60 * time.Second, Failures: 3, Pause: 30 * time.Second, Piece: 128 << 10}},
		{source.ProfileLocal, mountio.Limits{Parallel: 4, Stuck: 4, Stall: 60 * time.Second, Failures: 3, Pause: 30 * time.Second, Piece: 128 << 10}},
		{"other", mountio.Limits{Parallel: 4, Stuck: 4, Stall: 60 * time.Second, Failures: 3, Pause: 30 * time.Second, Piece: 128 << 10}},
	} {
		if got := mountio.LimitsFor(test.profile); got != test.want {
			t.Errorf("LimitsFor(%q) = %+v, want %+v", test.profile, got, test.want)
		}
	}

	limits := testLimits(1)

	for _, field := range []string{"Parallel", "Stuck", "Stall", "Failures", "Pause", "Piece"} {
		bad := limits

		switch field {
		case "Parallel":
			bad.Parallel = 0
		case "Stuck":
			bad.Stuck = 0
		case "Stall":
			bad.Stall = 0
		case "Failures":
			bad.Failures = 0
		case "Pause":
			bad.Pause = 0
		case "Piece":
			bad.Piece = 0
		}

		if _, err := mountio.NewDoor(bad); err == nil {
			t.Errorf("NewDoor with %s zero error = nil, want an error", field)
		}

		bad = limits

		switch field {
		case "Parallel":
			bad.Parallel = -1
		case "Stuck":
			bad.Stuck = -1
		case "Stall":
			bad.Stall = -time.Second
		case "Failures":
			bad.Failures = -1
		case "Pause":
			bad.Pause = -time.Second
		case "Piece":
			bad.Piece = -1
		}

		if _, err := mountio.NewDoor(bad); err == nil {
			t.Errorf("NewDoor with %s negative error = nil, want an error", field)
		}
	}
}

func TestDoorSerializesSlowSourcesAndSeparatesDoors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := testLimits(1)
		limits.Stall = 5 * time.Second
		door := mustDoor(t, limits)
		first, second := newFakeSource(), newFakeSource()
		g1, g2 := door.Source(first), door.Source(second)
		release := make(chan struct{})
		first.setPlan("Probe", 0, fakePlan{hang: release})
		started := make(chan struct{})
		result := make(chan error, 1)
		go func() {
			close(started)
			_, err := g1.Probe(t.Context())
			result <- err
		}()

		<-started
		waitBubble(t)

		if got := first.maximumInside() + second.maximumInside(); got != 1 {
			t.Errorf("inside calls = %d, want one hanging call", got)
		}

		secondResult := make(chan error, 1)
		go func() {
			_, err := g2.Probe(t.Context())
			secondResult <- err
		}()

		waitBubble(t)

		select {
		case err := <-secondResult:
			close(release)
			waitBubble(t)
			t.Fatalf("second source Probe = %v, want it to wait behind the shared Door", err)
		default:
		}

		otherDoor := mustDoor(t, limits)
		other := otherDoor.Source(newFakeSource())

		if got, err := other.Probe(t.Context()); err != nil || !got.Reachable {
			t.Errorf("independent Door Probe = %+v, %v, want reachable and no error", got, err)
		}

		close(release)

		if err := <-result; err != nil {
			t.Errorf("released Probe = %v, want nil", err)
		}

		if err := <-secondResult; err != nil {
			t.Errorf("waiting second source Probe = %v, want nil", err)
		}
	})
}

func TestGateConcurrentCallLimits(t *testing.T) {
	for _, test := range []struct {
		name     string
		profile  string
		parallel int
		want     int
	}{
		{"slow", source.ProfileSlow, 1, 1},
		{"local", source.ProfileLocal, 4, 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				limits := testLimits(test.parallel)
				limits.Stall = time.Minute
				door := mustDoor(t, limits)
				fake := newFakeSource()
				fake.memorySource = &memorySource{nodes: map[string]memoryNode{".": {entry: source.Entry{Name: ".", Dir: true}}}}
				fake.setPlan("Probe", 0, fakePlan{wait: time.Second})
				gate := door.Source(fake)
				var group sync.WaitGroup
				errs := make(chan error, 20)

				for range 20 {
					group.Add(1)
					go func() {
						defer group.Done()
						result, err := gate.Probe(t.Context())

						if err == nil && !result.Reachable {
							err = fmt.Errorf("Probe was not reachable")
						}

						errs <- err
					}()
				}

				waitBubble(t)

				for range 20 {
					time.Sleep(time.Second)
					waitBubble(t)
				}

				group.Wait()
				close(errs)

				for err := range errs {
					if err != nil {
						t.Errorf("Probe error = %v, want nil", err)
					}
				}

				if got := fake.maximumInside(); got != test.want {
					t.Errorf("highest driver calls inside = %d, want %d", got, test.want)
				}
			})
		})
	}
}

func TestGateTwoHangsLeaveTwoParallelPlaces(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := newFakeSource()
		release := make(chan struct{})
		fake.setPlan("Probe", 0, fakePlan{hang: release})
		gate := mustDoor(t, testLimits(4)).Source(fake)
		results := make(chan error, 6)

		for range 2 {
			go func() {
				_, err := gate.Probe(t.Context())
				results <- err
			}()
		}

		waitBubble(t)

		if got := fake.maximumInside(); got != 2 {
			t.Errorf("driver calls inside with two hangs = %d, want 2", got)
		}

		for range 4 {
			go func() {
				_, err := gate.Probe(t.Context())
				results <- err
			}()
		}

		waitBubble(t)

		if got := fake.maximumInside(); got != 4 {
			t.Errorf("driver calls inside after four more callers = %d, want 4", got)
		}

		if got := fake.callCount("Probe", 0); got != 4 {
			t.Errorf("driver Probe calls while two places remain = %d, want 4", got)
		}

		close(release)
		waitBubble(t)

		for range 6 {
			if err := <-results; err != nil {
				t.Errorf("released Probe = %v, want nil", err)
			}
		}
	})
}

func TestGateStallAndRecovery(t *testing.T) {
	for _, page := range []int{0, 2} {
		t.Run(fmt.Sprintf("page-%d", page), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				limits := testLimits(1)
				fake := newFakeSource()
				fake.write("a", "A", sourceStamp)
				fake.write("b", "B", sourceStamp)
				fake.write("c", "C", sourceStamp)
				release := make(chan struct{})
				fake.setPlan("List", page, fakePlan{hang: release})
				gate := mustDoor(t, limits).Source(fake)
				result := make(chan error, 1)
				go func() { result <- gate.List(t.Context(), ".", func([]source.Entry) error { return nil }) }()
				waitBubble(t)
				time.Sleep(59 * time.Second)
				waitBubble(t)

				select {
				case err := <-result:
					close(release)
					waitBubble(t)
					t.Fatalf("List at 59 seconds = %v, want still waiting", err)
				default:
				}

				time.Sleep(time.Second)
				waitBubble(t)
				listErr := <-result

				if !errors.Is(listErr, mountio.ErrStalled) {
					t.Errorf("List after 60 seconds = %v, want ErrStalled", listErr)
				}

				status := gate.Status()

				if status.State != mountio.Degraded || status.Stuck != 1 || status.Active != 0 {
					t.Errorf("status after stall = %+v, want DEGRADED, Stuck 1 and Active 0", status)
				}

				close(release)
				waitBubble(t)

				if status = gate.Status(); status.Stuck != 0 {
					t.Errorf("status after late return = %+v, want Stuck 0", status)
				}

				if err := gate.List(t.Context(), ".", func([]source.Entry) error { return nil }); err != nil {
					t.Errorf("next List = %v, want nil", err)
				}

				if status = gate.Status(); status.State != mountio.OK || status.Stuck != 0 {
					t.Errorf("status after successful List = %+v, want OK and Stuck 0", status)
				}
			})
		})
	}
}

func TestGateFolderStateAndNeutralErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		door := mustDoor(t, testLimits(1))
		missing := newFakeSource()
		missing.unreachable = true
		gate := door.Source(missing)

		if got, err := gate.Probe(t.Context()); err != nil || got.Reachable {
			t.Errorf("unreachable Probe = %+v, %v, want unreachable and nil", got, err)
		}

		if got := gate.Status().State; got != mountio.Unreachable {
			t.Errorf("missing source state = %q, want UNREACHABLE", got)
		}

		other := door.Source(newFakeSource())

		if got, err := other.Probe(t.Context()); err != nil || !got.Reachable {
			t.Errorf("other source Probe = %+v, %v, want reachable and nil", got, err)
		}

		if got := other.Status().State; got != mountio.OK {
			t.Errorf("other source state = %q, want OK", got)
		}

		neutral := []error{fs.ErrNotExist, fs.ErrPermission, fs.ErrInvalid, fs.ErrClosed, source.ErrLinkOutside, source.ErrLinkLoop, &source.PathError{Path: "x", Problem: "bad"}}

		for _, target := range neutral {
			fake := newFakeSource()
			fake.setPlan("Open", 0, fakePlan{err: target, remaining: -1})
			neutralGate := mustDoor(t, testLimits(1)).Source(fake)

			for range 3 {
				_, err := neutralGate.Open(t.Context(), "x")

				if !errors.Is(err, target) {
					t.Errorf("Open error = %v, want %v", err, target)
				}
			}

			if got := neutralGate.Status().State; got != mountio.OK {
				t.Errorf("three %v errors state = %q, want OK", target, got)
			}
		}
	})
}

func TestGateListLongPagesAndReceiver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := testLimits(1)
		fake := newFakeSource()

		for i := range 5 {
			fake.write(fmt.Sprintf("book-%d", i), "x", sourceStamp)
		}

		for page := 1; page <= 3; page++ {
			fake.setPlan("List", page, fakePlan{wait: 59 * time.Second})
		}

		gate := mustDoor(t, limits).Source(fake)
		var callerSet bool
		var pages int
		started := time.Now()
		err := gate.List(t.Context(), ".", func(entries []source.Entry) error {
			callerSet = true
			pages++

			if len(entries) == 0 {
				return errors.New("empty page")
			}

			return nil
		})

		if err != nil || pages != 3 || !callerSet {
			t.Errorf("three slow List pages = %d, %v, receiver set %v, want 3 pages, nil and true", pages, err, callerSet)
		}

		if got := time.Since(started); got < 177*time.Second {
			t.Errorf("pretend page time = %s, want at least 177 seconds", got)
		}

		if status := gate.Status(); status.State != mountio.OK {
			t.Errorf("state after long List = %q, want OK", status.State)
		}

		stop := errors.New("receiver stopped")
		pages = 0
		err = gate.List(t.Context(), ".", func([]source.Entry) error {
			pages++
			return stop
		})

		waitBubble(t)

		if !errors.Is(err, stop) || pages != 1 {
			t.Errorf("receiver error List = %d pages, %v, want one page and receiver error", pages, err)
		}

		if got := gate.Status().State; got != mountio.OK {
			t.Errorf("state after receiver error = %q, want OK", got)
		}

		quick := newFakeSource()
		quick.write("book", "x", sourceStamp)
		quickGate := mustDoor(t, limits).Source(quick)
		err = quickGate.List(t.Context(), ".", func([]source.Entry) error {
			time.Sleep(5 * time.Minute)
			return nil
		})

		if err != nil {
			t.Errorf("List with five minute receiver = %v, want nil", err)
		}

		if got := quickGate.Status().State; got != mountio.OK {
			t.Errorf("state after five minute receiver = %q, want OK", got)
		}
	})
}

func TestGateFailedCallsAndStuckLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := testLimits(4)
		// With 10, the four hanging calls do not close the door for a pause. Only the limit of hanging calls is tested here.
		limits.Failures = 10
		fake := newFakeSource()
		gate := mustDoor(t, limits).Source(fake)
		releases := make([]chan struct{}, 4)

		for i := range 4 {
			releases[i] = make(chan struct{})
			fake.setPlan("Probe", 0, fakePlan{hang: releases[i]})
			result := make(chan error, 1)
			go func() {
				_, err := gate.Probe(t.Context())
				result <- err
			}()

			waitBubble(t)
			time.Sleep(60 * time.Second)
			waitBubble(t)

			if err := <-result; !errors.Is(err, mountio.ErrStalled) {
				t.Errorf("Probe %d after 60 seconds = %v, want ErrStalled", i+1, err)
			}
		}

		calls := fake.callCount("Probe", 0)
		before := time.Now()

		if _, err := gate.Probe(t.Context()); !errors.Is(err, mountio.ErrUnreachable) || errors.Is(err, fs.ErrNotExist) || errors.Is(err, mountio.ErrStalled) {
			t.Errorf("fifth Probe = %v, want only ErrUnreachable", err)
		}

		if elapsed := time.Since(before); elapsed != 0 {
			t.Errorf("refused Probe advanced pretend time by %s, want 0", elapsed)
		}

		if got := fake.callCount("Probe", 0); got != calls {
			t.Errorf("driver Probe calls after refusal = %d, want %d", got, calls)
		}

		close(releases[0])
		waitBubble(t)
		result := make(chan error, 1)
		go func() {
			_, err := gate.Probe(t.Context())
			result <- err
		}()

		waitBubble(t)

		if got := fake.maximumInside(); got != 4 {
			t.Errorf("driver calls inside after one release = %d, want 4", got)
		}

		close(releases[1])
		close(releases[2])
		close(releases[3])
		waitBubble(t)

		if err := <-result; err != nil {
			t.Errorf("Probe after releases = %v, want nil", err)
		}
	})
}

func TestGateFailureCountAndPauseProbe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := testLimits(1)
		limits.Failures = 3
		fake := newFakeSource()
		failure := errors.New("storage failed")
		fake.setPlan("Open", 0, fakePlan{err: failure, remaining: -1})
		gate := mustDoor(t, limits).Source(fake)

		for i := 1; i <= 3; i++ {
			_, err := gate.Open(t.Context(), "x")

			if !errors.Is(err, failure) {
				t.Errorf("failure %d = %v, want storage error", i, err)
			}

			if i < 3 && gate.Status().State != mountio.Degraded {
				t.Errorf("state after failure %d = %q, want DEGRADED", i, gate.Status().State)
			}
		}

		if got := gate.Status().State; got != mountio.Unreachable {
			t.Errorf("state after third failure = %q, want UNREACHABLE", got)
		}

		calls := fake.callCount("Open", 0)

		if _, err := gate.Open(t.Context(), "x"); !errors.Is(err, mountio.ErrUnreachable) {
			t.Errorf("call while closed = %v, want ErrUnreachable", err)
		}

		if got := fake.callCount("Open", 0); got != calls {
			t.Errorf("driver calls while closed = %d, want %d", got, calls)
		}

		time.Sleep(29 * time.Second)
		waitBubble(t)

		if _, err := gate.Open(t.Context(), "x"); !errors.Is(err, mountio.ErrUnreachable) {
			t.Errorf("call at 29 seconds = %v, want ErrUnreachable", err)
		}

		time.Sleep(time.Second)
		waitBubble(t)
		fake.setPlan("Probe", 0, fakePlan{})

		if _, err := gate.Open(t.Context(), "x"); err == nil {
			t.Error("post-pause Open error = nil, want the configured Open error")
		}

		if got := fake.callCount("Probe", 0); got != 1 {
			t.Errorf("post-pause test Probe calls = %d, want 1", got)
		}

		if got := gate.Status().State; got != mountio.Unreachable {
			t.Errorf("state after good pause test and failed call = %q, want UNREACHABLE", got)
		}
	})
}

func TestGateSuccessBreaksFailureStreak(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := testLimits(1)
		fake := newFakeSource()
		fake.write("book", "x", sourceStamp)
		failure := errors.New("temporary storage error")
		fake.setSequence("Open",
			fakePlan{err: failure, remaining: -1},
			fakePlan{err: failure, remaining: -1},
			fakePlan{},
			fakePlan{err: failure, remaining: -1},
			fakePlan{err: failure, remaining: -1},
		)
		gate := mustDoor(t, limits).Source(fake)

		for i := 1; i <= 2; i++ {
			if _, err := gate.Open(t.Context(), "book"); !errors.Is(err, failure) {
				t.Errorf("failure %d = %v, want temporary storage error", i, err)
			}
		}

		if got := gate.Status().State; got != mountio.Degraded {
			t.Errorf("state after two failures = %q, want DEGRADED", got)
		}

		file, err := gate.Open(t.Context(), "book")

		if err != nil {
			t.Fatalf("successful Open between failures = %v, want nil", err)
		}

		if err := file.Close(); err != nil {
			t.Errorf("Close after successful Open = %v, want nil", err)
		}

		for i := 1; i <= 2; i++ {
			if _, err := gate.Open(t.Context(), "book"); !errors.Is(err, failure) {
				t.Errorf("failure after success %d = %v, want temporary storage error", i, err)
			}
		}

		if got := gate.Status().State; got != mountio.Degraded {
			t.Errorf("state after two failures following success = %q, want DEGRADED", got)
		}
	})
}

func TestGateFailedPauseProbeStartsAnotherPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := testLimits(1)
		fake := newFakeSource()
		fake.write("book", "x", sourceStamp)
		failure := errors.New("storage is offline")
		fake.setPlan("Open", 0, fakePlan{err: failure, remaining: -1})
		gate := mustDoor(t, limits).Source(fake)

		for range 3 {
			_, _ = gate.Open(t.Context(), "book")
		}

		if got := gate.Status().State; got != mountio.Unreachable {
			t.Fatalf("state after three failures = %q, want UNREACHABLE", got)
		}

		fake.setPlan("Probe", 0, fakePlan{err: failure, remaining: -1})
		time.Sleep(30 * time.Second)
		waitBubble(t)
		openCalls := fake.callCount("Open", 0)

		if _, err := gate.Open(t.Context(), "book"); !errors.Is(err, mountio.ErrUnreachable) || errors.Is(err, fs.ErrNotExist) || errors.Is(err, mountio.ErrStalled) {
			t.Errorf("call after failed pause Probe = %v, want only ErrUnreachable", err)
		}

		if got := fake.callCount("Open", 0); got != openCalls {
			t.Errorf("Open calls after failed pause Probe = %d, want %d", got, openCalls)
		}

		if got := fake.callCount("Probe", 0); got != 1 {
			t.Errorf("failed pause Probe calls = %d, want 1", got)
		}

		time.Sleep(29 * time.Second)
		waitBubble(t)

		if _, err := gate.Open(t.Context(), "book"); !errors.Is(err, mountio.ErrUnreachable) {
			t.Errorf("call 29 seconds into renewed pause = %v, want ErrUnreachable", err)
		}

		if got := fake.callCount("Probe", 0); got != 1 {
			t.Errorf("test Probe ran before renewed pause ended: got %d calls, want 1", got)
		}

		time.Sleep(time.Second)
		waitBubble(t)
		fake.setPlan("Probe", 0, fakePlan{})
		fake.setPlan("Open", 0, fakePlan{})
		file, err := gate.Open(t.Context(), "book")

		if err != nil {
			t.Errorf("Open after good retry Probe = %v, want nil", err)
		}

		if file != nil {
			_ = file.Close()
		}

		if got := fake.callCount("Probe", 0); got != 2 {
			t.Errorf("good retry Probe calls = %d, want 2", got)
		}

		if got := gate.Status().State; got != mountio.OK {
			t.Errorf("state after good retry and Open = %q, want OK", got)
		}
	})
}

func TestGateFolderMissingIsLocalToGate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		door := mustDoor(t, testLimits(1))
		probeMissing := newFakeSource()
		probeMissing.unreachable = true
		missingGate := door.Source(probeMissing)

		if result, err := missingGate.Probe(t.Context()); err != nil || result.Reachable {
			t.Errorf("false Probe = %+v, %v, want unreachable and nil", result, err)
		}

		if got := missingGate.Status().State; got != mountio.Unreachable {
			t.Errorf("false Probe state = %q, want UNREACHABLE", got)
		}

		probeMissing.unreachable = false

		if result, err := missingGate.Probe(t.Context()); err != nil || !result.Reachable {
			t.Errorf("good Probe after false Probe = %+v, %v, want reachable and nil", result, err)
		}

		if got := missingGate.Status().State; got != mountio.OK {
			t.Errorf("state after good Probe = %q, want OK", got)
		}

		notMounted := newFakeSource()
		notMounted.setPlan("Probe", 0, fakePlan{err: source.ErrNotMounted, remaining: -1})
		notMountedGate := door.Source(notMounted)

		if _, err := notMountedGate.Probe(t.Context()); !errors.Is(err, source.ErrNotMounted) {
			t.Errorf("not-mounted Probe = %v, want ErrNotMounted", err)
		}

		if got := notMountedGate.Status().State; got != mountio.Unreachable {
			t.Errorf("not-mounted Gate state = %q, want UNREACHABLE", got)
		}

		rootMissing := newFakeSource()
		rootMissing.setPlan("List", 0, fakePlan{err: fmt.Errorf("root: %w", fs.ErrNotExist), remaining: -1})
		rootGate := door.Source(rootMissing)

		if err := rootGate.List(t.Context(), ".", func([]source.Entry) error { return nil }); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("root List error = %v, want fs.ErrNotExist", err)
		}

		if got := rootGate.Status().State; got != mountio.Unreachable {
			t.Errorf("missing root state = %q, want UNREACHABLE", got)
		}

		other := door.Source(newFakeSource())

		if result, err := other.Probe(t.Context()); err != nil || !result.Reachable {
			t.Errorf("other Gate Probe = %+v, %v, want reachable and nil", result, err)
		}

		if got := other.Status().State; got != mountio.OK {
			t.Errorf("other Gate state = %q, want OK", got)
		}

		if err := other.List(t.Context(), ".", func([]source.Entry) error { return nil }); err != nil {
			t.Errorf("other Gate List = %v, want nil", err)
		}

		missingChild := newFakeSource()
		childGate := mustDoor(t, testLimits(1)).Source(missingChild)

		if err := childGate.List(t.Context(), "missing", func([]source.Entry) error { return nil }); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("missing subfolder List = %v, want fs.ErrNotExist", err)
		}

		if got := childGate.Status().State; got != mountio.OK {
			t.Errorf("missing subfolder state = %q, want OK", got)
		}

		if _, err := childGate.Probe(t.Context()); err != nil {
			t.Errorf("good Probe after missing subfolder = %v, want nil", err)
		}
	})
}

func TestGateEmptyAndLostEntries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := newFakeSource()
		fake.write("one", "1", sourceStamp)
		fake.write("two", "2", sourceStamp)
		fake.empty = true
		gate := mustDoor(t, testLimits(1)).Source(fake)
		var entries int

		if err := gate.List(t.Context(), ".", func(page []source.Entry) error {
			entries += len(page)
			return nil
		}); err != nil || entries != 0 {
			t.Errorf("empty List = %d entries, %v, want zero and nil", entries, err)
		}

		if got := gate.Status().State; got != mountio.OK {
			t.Errorf("empty List state = %q, want OK", got)
		}

		fake.empty = false
		fake.lost = "two"
		entries = 0
		var names []string

		if err := gate.List(t.Context(), ".", func(page []source.Entry) error {
			entries += len(page)

			for _, entry := range page {
				names = append(names, entry.Name)
			}

			return nil
		}); err != nil || entries != 1 || len(names) != 1 || names[0] != "one" {
			t.Errorf("List after losing two = %v entries %v, %v, want only one", entries, names, err)
		}

		if got := gate.Status().State; got != mountio.OK {
			t.Errorf("lost entry List state = %q, want OK", got)
		}
	})
}
