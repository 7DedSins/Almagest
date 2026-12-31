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
	for _, leaves := range []bool{false, true} {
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
			ask(t.Context(), "scan next", nil)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ask(mountio.Waiting(ctx), "person", nil)

			// Whoever gives up must not keep the scan out.
			if leaves {
				cancel()
				waitBubble(t)
			}

			close(release)
			wait.Wait()
			want := []string{"scan running", "person", "scan next"}

			if leaves {
				want = []string{"scan running", "scan next"}
			}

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
