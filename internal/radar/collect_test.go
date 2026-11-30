package radar

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"ofertas/internal/source"
)

// waitFor polls cond until it holds or two seconds pass.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// startLoop runs Loop with a timer that never fires, so only RunNow starts a second round. It returns the
// number of fetches seen so far and stops the loop at the end of the test.
func startLoop(t *testing.T, e *env) func() int {
	t.Helper()
	src := e.addSource(t, "vrlofertas", post("1", "TV", 1000))
	fetches := make(chan struct{}, 16)
	counting := &countingSource{fakeSource: src, fetched: fetches}
	e.NewSource = func(SourceRow) source.Source { return counting }
	e.Jitter = func() time.Duration { return 0 }
	e.After = func(time.Duration) <-chan time.Time { return make(chan time.Time) }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Loop(ctx, 5*time.Minute); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	n := 0
	return func() int {
		for {
			select {
			case <-fetches:
				n++
			default:
				return n
			}
		}
	}
}

// countingSource reports every fetch on a channel.
type countingSource struct {
	*fakeSource
	fetched chan struct{}
}

// Fetch reports the call and returns the canned answer.
func (c *countingSource) Fetch(ctx context.Context, lastPostID string) ([]source.Post, error) {
	c.fetched <- struct{}{}
	return c.fakeSource.Fetch(ctx, lastPostID)
}

// TestRunNowStartsARound checks that RunNow wakes the loop before its timer, and that Status reports the round.
func TestRunNowStartsARound(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	fetches := startLoop(t, e)
	waitFor(t, "the first round", func() bool { s, ok := e.Status(); return ok && !s.Running && fetches() == 1 })

	s, _ := e.Status()
	if !s.LastRunAt.Equal(_now) || !s.NextRunAt.Equal(_now.Add(5*time.Minute)) {
		t.Errorf("Status = %+v, want last %v and next %v", s, _now, _now.Add(5*time.Minute))
	}
	if err := e.RunNow(); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	waitFor(t, "the manual round", func() bool { return fetches() == 2 })
}

// TestRunNowOncePerMinute checks the cooldown between manual requests.
func TestRunNowOncePerMinute(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var now atomic.Int64
	now.Store(_now.UnixNano())
	e.Now = func() time.Time { return time.Unix(0, now.Load()).UTC() }
	fetches := startLoop(t, e)
	idle := func(n int) func() bool {
		return func() bool { s, _ := e.Status(); return fetches() == n && !s.Running }
	}
	waitFor(t, "the first round", idle(1))

	if err := e.RunNow(); err != nil {
		t.Fatalf("first RunNow: %v", err)
	}
	waitFor(t, "the manual round", idle(2))
	now.Store(_now.Add(59 * time.Second).UnixNano())
	if err := e.RunNow(); !errors.Is(err, ErrTooSoon) {
		t.Errorf("RunNow 59 s later = %v, want ErrTooSoon", err)
	}
	now.Store(_now.Add(61 * time.Second).UnixNano())
	if err := e.RunNow(); err != nil {
		t.Errorf("RunNow 61 s later = %v, want nil", err)
	}
	waitFor(t, "the third round", idle(3))
}

// TestRunNowWhileRunningDoesNotQueue checks that a request during a round neither runs a second round in
// parallel nor right after.
func TestRunNowWhileRunningDoesNotQueue(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	release := make(chan struct{})
	started := make(chan struct{}, 4)
	e.addSource(t, "vrlofertas")
	blocking := &blockingSource{started: started, release: release}
	e.NewSource = func(SourceRow) source.Source { return blocking }
	e.Jitter = func() time.Duration { return 0 }
	e.After = func(time.Duration) <-chan time.Time { return make(chan time.Time) }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Loop(ctx, 5*time.Minute); close(done) }()
	defer func() { cancel(); <-done }()

	<-started
	if s, ok := e.Status(); !ok || !s.Running {
		t.Fatalf("Status during the round = %+v, %v; want running", s, ok)
	}
	if err := e.RunNow(); err != nil {
		t.Fatalf("RunNow during a round: %v", err)
	}
	close(release)
	waitFor(t, "the round to end", func() bool { s, _ := e.Status(); return !s.Running })
	select {
	case <-started:
		t.Error("a second round started after a request made during the first")
	case <-time.After(100 * time.Millisecond):
	}
}

// blockingSource reports each fetch and then waits for release.
type blockingSource struct {
	started chan struct{}
	release chan struct{}
}

// Fetch reports the call and blocks until release is closed.
func (b *blockingSource) Fetch(ctx context.Context, _ string) ([]source.Post, error) {
	b.started <- struct{}{}
	select {
	case <-b.release:
	case <-ctx.Done():
	}
	return nil, nil
}

// TestRunNowWithoutLoop checks that RunNow and Status say so when collection is off.
func TestRunNowWithoutLoop(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if err := e.RunNow(); !errors.Is(err, ErrNotRunning) {
		t.Errorf("RunNow = %v, want ErrNotRunning", err)
	}
	if _, ok := e.Status(); ok {
		t.Error("Status reports a loop that never started")
	}
}
