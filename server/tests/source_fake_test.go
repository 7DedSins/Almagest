package tests

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/7DedSins/Almagest/server/internal/source"
)

// fakeSource adds controlled delays and failures to the in-memory driver.
type fakeSource struct {
	*memorySource
	mu          sync.Mutex
	plans       map[string]*fakePlan
	folders     map[string]*fakePlan
	listed      []string
	sequences   map[string][]*fakePlan
	calls       map[string]int
	inside      int
	highest     int
	empty       bool
	lost        string
	unreachable bool
}

// fakePlan says how one kind of call behaves. hang waits until the channel is closed, and wait only takes its time.
// err is returned remaining times, or always when remaining is -1.
type fakePlan struct {
	hang      <-chan struct{}
	wait      time.Duration
	err       error
	remaining int
}

func newFakeSource() *fakeSource {
	return &fakeSource{
		memorySource: newMemorySourceCase(nil).src.(*memorySource),
		plans:        make(map[string]*fakePlan),
		folders:      make(map[string]*fakePlan),
		sequences:    make(map[string][]*fakePlan),
		calls:        make(map[string]int),
	}
}

// change is for a test that changes the source while a scan in another goroutine may read it.
func (f *fakeSource) change(work func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	work()
}

// setFolder gives one folder its own plan, for example an error for "shelf" only.
func (f *fakeSource) setFolder(dir string, plan fakePlan) {
	f.mu.Lock()
	f.folders[dir] = &plan
	f.mu.Unlock()
}

// setSequence gives every call its own plan: the first plan for the first call. The last one stays for all later calls.
func (f *fakeSource) setSequence(op string, plans ...fakePlan) {
	sequence := make([]*fakePlan, len(plans))

	for i, plan := range plans {
		sequence[i] = &plan
	}

	f.mu.Lock()
	f.sequences[fakePlanKey(op, 0)] = sequence
	f.mu.Unlock()
}

func fakePlanKey(op string, page int) string {
	if page > 0 {
		return fmt.Sprintf("%s:%d", op, page)
	}

	return op
}

// setPlan("List", 2, plan) is for page 2 of a listing. Page 0 is for the call itself, before any page.
func (f *fakeSource) setPlan(op string, page int, plan fakePlan) {
	f.mu.Lock()
	f.plans[fakePlanKey(op, page)] = &plan
	f.mu.Unlock()
}

func (f *fakeSource) begin(op string, page int) *fakePlan {
	key := fakePlanKey(op, page)
	f.mu.Lock()
	callNumber := f.calls[key]
	plan := f.plans[key]

	if sequence := f.sequences[key]; len(sequence) > 0 {
		plan = sequence[min(callNumber, len(sequence)-1)]
	}

	f.calls[key]++
	f.inside++

	if f.inside > f.highest {
		f.highest = f.inside
	}

	f.mu.Unlock()
	return plan
}

func (f *fakeSource) end() {
	f.mu.Lock()
	f.inside--
	f.mu.Unlock()
}

func (f *fakeSource) pagePlan(op string, page int) *fakePlan {
	key := fakePlanKey(op, page)
	f.mu.Lock()
	callNumber := f.calls[key]
	plan := f.plans[key]

	if sequence := f.sequences[key]; len(sequence) > 0 {
		plan = sequence[min(callNumber, len(sequence)-1)]
	}

	f.calls[key]++
	f.mu.Unlock()
	return plan
}

func (f *fakeSource) answer(plan *fakePlan) error {
	if plan == nil {
		return nil
	}

	if plan.hang != nil {
		<-plan.hang
	}

	if plan.wait > 0 {
		time.Sleep(plan.wait)
	}

	if plan.err != nil {
		f.mu.Lock()

		if plan.remaining < 0 || plan.remaining > 0 {
			if plan.remaining > 0 {
				plan.remaining--
			}

			f.mu.Unlock()
			return plan.err
		}

		f.mu.Unlock()
	}

	return nil
}

func (f *fakeSource) ID() string      { return f.memorySource.ID() }
func (f *fakeSource) Profile() string { return f.memorySource.Profile() }

func (f *fakeSource) Probe(ctx context.Context) (source.ProbeResult, error) {
	plan := f.begin("Probe", 0)
	defer f.end()

	if err := f.answer(plan); err != nil {
		return source.ProbeResult{}, err
	}

	if err := ctx.Err(); err != nil {
		return source.ProbeResult{}, err
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.unreachable {
		return source.ProbeResult{}, nil
	}

	return f.memorySource.Probe(ctx)
}

func (f *fakeSource) List(ctx context.Context, dir string, page func([]source.Entry) error) error {
	f.mu.Lock()
	f.listed = append(f.listed, dir)
	plan := f.folders[dir]
	f.mu.Unlock()

	if plan == nil {
		plan = f.begin("List", 0)
	} else {
		f.mu.Lock()
		f.calls[fakePlanKey("List", 0)]++
		f.inside++

		if f.inside > f.highest {
			f.highest = f.inside
		}

		f.mu.Unlock()
	}

	defer f.end()

	if err := f.answer(plan); err != nil {
		return err
	}

	var entries []source.Entry
	f.mu.Lock()
	err := f.memorySource.List(ctx, dir, func(got []source.Entry) error {
		entries = append(entries, got...)
		return nil
	})

	f.mu.Unlock()

	if err != nil {
		return err
	}

	f.mu.Lock()
	empty, lost := f.empty, f.lost
	f.mu.Unlock()

	if empty {
		return nil
	}

	filtered := entries[:0]

	for _, entry := range entries {
		if entry.Name != lost {
			filtered = append(filtered, entry)
		}
	}

	for i := 0; i < len(filtered); i += 2 {
		pageNumber := i/2 + 1

		if err := f.answer(f.pagePlan("List", pageNumber)); err != nil {
			return err
		}

		end := min(i+2, len(filtered))

		if err := page(filtered[i:end]); err != nil {
			return err
		}
	}

	return ctx.Err()
}

func (f *fakeSource) listedDirs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.listed...)
}

func (f *fakeSource) Open(ctx context.Context, name string) (source.File, error) {
	plan := f.begin("Open", 0)
	defer f.end()

	if err := f.answer(plan); err != nil {
		return nil, err
	}

	if plan != nil && plan.hang != nil {
		// A dead mount does not notice that ctx was cancelled. It can still hand over the open file later.
		ctx = context.WithoutCancel(ctx)
	}

	f.mu.Lock()
	file, err := f.memorySource.Open(ctx, name)
	f.mu.Unlock()

	if err != nil {
		return nil, err
	}

	return &fakeFile{File: file, source: f}, nil
}

type fakeFile struct {
	source.File
	source *fakeSource
}

func (f *fakeFile) ReadAt(p []byte, off int64) (int, error) {
	plan := f.source.begin("ReadAt", 0)
	defer f.source.end()

	if err := f.source.answer(plan); err != nil {
		return 0, err
	}

	return f.File.ReadAt(p, off)
}

func (f *fakeFile) Close() error {
	plan := f.source.begin("Close", 0)
	defer f.source.end()

	if err := f.source.answer(plan); err != nil {
		return err
	}

	return f.File.Close()
}

func (f *fakeSource) callCount(op string, page int) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[fakePlanKey(op, page)]
}

func (f *fakeSource) maximumInside() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.highest
}

var _ source.Source = (*fakeSource)(nil)
var _ io.Closer = (*fakeFile)(nil)
