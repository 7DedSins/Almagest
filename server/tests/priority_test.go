package tests

import (
	"context"
	"slices"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/source"
)

// TestSomebodyWaitingGoesFirst checks that a download does not stand behind a scan.
func TestSomebodyWaitingGoesFirst(t *testing.T) {
	// Who wakes first is up to Go, so one round could be right by luck. 40 rounds are not.
	for round := range 40 {
		leaves := round%2 == 1
		synctest.Test(t, func(t *testing.T) {
			gate := mustDoor(t, testLimits(1)).Source(newFakeSource())
			release := make(chan struct{})
			var mu sync.Mutex
			var order []string
			var wait sync.WaitGroup
			ask := func(ctx context.Context, name string, hold <-chan struct{}) {
				wait.Go(func() {
					_, err := mountio.Ask(ctx, gate, func(context.Context) (int, error) {
						mu.Lock()
						order = append(order, name)
						mu.Unlock()

						if hold != nil {
							<-hold
						}

						return 0, nil
					})

					if err != nil && ctx.Err() == nil {
						t.Errorf("%s: %v", name, err)
					}
				})
				waitBubble(t)
			}

			ask(t.Context(), "scan running", release)
			scans := func() {
				for range 5 {
					ask(t.Context(), "scan next", nil)
				}
			}

			// The person stands in the middle of the line, so that neither the first nor the last to wait goes first by luck.
			scans()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ask(mountio.Waiting(ctx), "person", nil)
			scans()

			// Whoever gives up must not keep the scan out.
			if leaves {
				cancel()
				waitBubble(t)
			}

			close(release)
			wait.Wait()
			want := []string{"scan running", "person"}

			if leaves {
				want = []string{"scan running"}
			}

			want = append(want, slices.Repeat([]string{"scan next"}, 10)...)

			if !slices.Equal(order, want) {
				t.Errorf("order = %v, want %v", order, want)
			}
		})
	}
}

func TestGateKnowsItsDoor(t *testing.T) {
	door := mustDoor(t, mountio.LimitsFor(source.ProfileSlow))

	if door.Source(newFakeSource()).Door() != door {
		t.Fatal("Door() gives another door")
	}
}
