package radar

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"ofertas/internal/source"
)

// fakeClock is a clock the test moves by hand: After hands the wait to the test, which decides when it ends.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiting chan fakeTimer
}

// fakeTimer is one wait asked through After.
type fakeTimer struct {
	d time.Duration
	c chan time.Time
}

// newFakeClock returns a clock that starts at _now.
func newFakeClock() *fakeClock {
	return &fakeClock{now: _now, waiting: make(chan fakeTimer, 64)}
}

// Now returns the time of the clock.
func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// After records the wait for tick and returns a channel that tick fires.
func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	c.waiting <- fakeTimer{d: d, c: ch}
	return ch
}

// next waits for the loop to ask for its next wait and returns it, not yet ended.
func (c *fakeClock) next(t *testing.T) fakeTimer {
	t.Helper()
	select {
	case ft := <-c.waiting:
		return ft
	case <-time.After(2 * time.Second):
		t.Fatal("the loop did not ask for a wait")
		return fakeTimer{}
	}
}

// fire moves the clock by the wait of ft and ends it.
func (c *fakeClock) fire(ft fakeTimer) {
	c.mu.Lock()
	c.now = c.now.Add(ft.d)
	now := c.now
	c.mu.Unlock()
	ft.c <- now
}

// tick waits for the loop to ask for its next wait, moves the clock by it and ends it. It returns the wait.
func (c *fakeClock) tick(t *testing.T) time.Duration {
	t.Helper()
	ft := c.next(t)
	c.fire(ft)
	return ft.d
}

// loopEnv is a radar whose Loop runs on a fake clock over one source, with fetches counted.
type loopEnv struct {
	*env
	clock   *fakeClock
	fetches chan struct{}
	n       int
}

// newLoopEnv starts Loop with the default interval and no jitter, and stops it at the end of the test.
func newLoopEnv(t *testing.T, interval time.Duration, setup func(*env)) *loopEnv {
	t.Helper()
	e := newEnv(t)
	src := e.addSource(t, "vrlofertas", post("1", "TV", 1000))
	l := &loopEnv{env: e, clock: newFakeClock(), fetches: make(chan struct{}, 64)}
	counting := &countingSource{fakeSource: src, fetched: l.fetches}
	e.NewSource = func(SourceRow) source.Source { return counting }
	e.Jitter = func() time.Duration { return 0 }
	e.Now = l.clock.Now
	e.After = l.clock.After
	if setup != nil {
		setup(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Loop(ctx, interval); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return l
}

// seen returns how many fetches happened so far.
func (l *loopEnv) seen() int {
	for {
		select {
		case <-l.fetches:
			l.n++
		default:
			return l.n
		}
	}
}

// set stores an app-wide setting.
func (l *loopEnv) set(t *testing.T, key, value string) {
	t.Helper()
	exec(t, l.db, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
}

// TestLoopWaitsInSlices checks that the loop waits for the next round in slices of at most a minute and starts it
// once the interval plus the jitter has passed since the last round ended.
func TestLoopWaitsInSlices(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		interval time.Duration
		jitter   time.Duration
		want     []time.Duration
	}{
		{"jitter adds", 2 * time.Minute, 20 * time.Second, []time.Duration{time.Minute, time.Minute, 20 * time.Second}},
		{"jitter subtracts", 2 * time.Minute, -30 * time.Second, []time.Duration{time.Minute, 30 * time.Second}},
		{"never negative", time.Second, -30 * time.Second, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l := newLoopEnv(t, tt.interval, func(e *env) { e.Jitter = func() time.Duration { return tt.jitter } })
			waitFor(t, "the first round", func() bool { return l.seen() == 1 })
			for _, want := range tt.want {
				if l.seen() != 1 {
					t.Fatal("the second round started before the wait ended")
				}
				if got := l.clock.tick(t); got != want {
					t.Fatalf("wait = %s, want %s", got, want)
				}
			}
			waitFor(t, "the second round", func() bool { return l.seen() == 2 })
		})
	}
}

// untilRound ticks the clock until fetch number n happened and returns the time that passed meanwhile.
func (l *loopEnv) untilRound(t *testing.T, n int) time.Duration {
	t.Helper()
	start := l.clock.Now()
	deadline := time.Now().Add(2 * time.Second)
	for l.seen() < n {
		if time.Now().After(deadline) {
			t.Fatalf("round %d did not start", n)
		}
		select {
		case ft := <-l.clock.waiting:
			l.clock.fire(ft)
		default:
			time.Sleep(2 * time.Millisecond)
		}
	}
	return l.clock.Now().Sub(start)
}

// TestLoopStoredInterval checks that the interval saved in the app wins over the default, and that a change is
// picked up within a minute while the loop waits, counting from the end of the last round.
func TestLoopStoredInterval(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		stored    string // before the first round
		changeTo  string // after one minute of waiting; "" changes nothing
		wantTotal time.Duration
	}{
		{"default when absent", "", "", 5 * time.Minute},
		{"stored wins", "2", "", 2 * time.Minute},
		{"shorter later starts sooner", "", "3", 3 * time.Minute},
		{"longer later delays", "2", "4", 4 * time.Minute},
		{"not a number falls back", "abc", "", 5 * time.Minute},
		{"out of range falls back", "0", "", 5 * time.Minute},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l := newLoopEnv(t, 5*time.Minute, func(e *env) {
				if tt.stored != "" {
					exec(t, e.db, `INSERT INTO settings (key, value) VALUES ('poll_interval_minutes', ?)`, tt.stored)
				}
			})
			waitFor(t, "the first round", func() bool { return l.seen() == 1 })
			passed := time.Duration(0)
			if tt.changeTo != "" {
				first := l.clock.tick(t)
				second := l.clock.next(t) // the loop has read the settings once more
				l.set(t, "poll_interval_minutes", tt.changeTo)
				l.clock.fire(second)
				passed = first + second.d
			}
			passed += l.untilRound(t, 2)
			if passed != tt.wantTotal {
				t.Errorf("the second round started after %s, want %s", passed, tt.wantTotal)
			}
		})
	}
}

// TestLoopPaused checks that a paused loop starts no round, however long it waits, and that resuming starts one at
// once, through Wake or by itself within a minute.
func TestLoopPaused(t *testing.T) {
	t.Parallel()
	pause := func(e *env) { exec(t, e.db, `INSERT INTO settings (key, value) VALUES ('collect_paused', '1')`) }
	t.Run("paused from the start", func(t *testing.T) {
		t.Parallel()
		l := newLoopEnv(t, 5*time.Minute, pause)
		for range 8 {
			if got := l.clock.tick(t); got != time.Minute {
				t.Fatalf("wait = %s, want a minute", got)
			}
		}
		if n := l.seen(); n != 0 {
			t.Fatalf("fetches while paused = %d, want 0", n)
		}
		if _, ok := l.Status(); !ok {
			t.Error("Status says the loop is not running while paused")
		}
	})
	t.Run("pausing after a round", func(t *testing.T) {
		t.Parallel()
		l := newLoopEnv(t, 5*time.Minute, nil)
		waitFor(t, "the first round", func() bool { return l.seen() == 1 })
		l.set(t, "collect_paused", "1")
		for range 10 {
			l.clock.tick(t)
		}
		if n := l.seen(); n != 1 {
			t.Fatalf("fetches = %d, want only the first", n)
		}
	})
	t.Run("resume and wake", func(t *testing.T) {
		t.Parallel()
		l := newLoopEnv(t, 5*time.Minute, pause)
		l.clock.tick(t)
		l.set(t, "collect_paused", "0")
		l.Wake()
		waitFor(t, "the round after resuming", func() bool { return l.seen() == 1 })
	})
	t.Run("resume found by the next look", func(t *testing.T) {
		t.Parallel()
		l := newLoopEnv(t, 5*time.Minute, pause)
		l.clock.tick(t)
		pending := l.clock.next(t)
		l.set(t, "collect_paused", "0")
		l.clock.fire(pending)
		waitFor(t, "the round after resuming", func() bool { return l.seen() == 1 })
	})
	t.Run("wake while paused starts nothing", func(t *testing.T) {
		t.Parallel()
		l := newLoopEnv(t, 5*time.Minute, pause)
		l.clock.tick(t)
		l.Wake()
		l.clock.tick(t)
		l.clock.tick(t)
		if n := l.seen(); n != 0 {
			t.Fatalf("fetches = %d, want 0", n)
		}
	})
}

// TestRunNowPaused checks that RunNow refuses while the fetches are paused, without using up the cooldown, and
// that Wake is not held back by it.
func TestRunNowPaused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	fetches := startLoop(t, e)
	waitFor(t, "the first round", func() bool { s, ok := e.Status(); return ok && !s.Running && fetches() == 1 })

	exec(t, e.db, `INSERT INTO settings (key, value) VALUES ('collect_paused', '1')`)
	if err := e.RunNow(); !errors.Is(err, ErrPaused) {
		t.Fatalf("RunNow while paused = %v, want ErrPaused", err)
	}
	exec(t, e.db, `DELETE FROM settings WHERE key = 'collect_paused'`)
	if err := e.RunNow(); err != nil {
		t.Fatalf("RunNow after resuming = %v, want nil (the refusal must not count as a request)", err)
	}
	waitFor(t, "the manual round", func() bool { return fetches() == 2 })
	if err := e.RunNow(); !errors.Is(err, ErrTooSoon) {
		t.Fatalf("second RunNow = %v, want ErrTooSoon", err)
	}
	waitFor(t, "the manual round to end", func() bool { s, _ := e.Status(); return !s.Running })
	e.Wake()
	waitFor(t, "the round Wake started", func() bool { return fetches() == 3 })
}

// TestRunNowPausedWithoutLoop checks that a stopped loop is reported before the pause.
func TestRunNowPausedWithoutLoop(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	exec(t, e.db, `INSERT INTO settings (key, value) VALUES ('collect_paused', '1')`)
	if err := e.RunNow(); !errors.Is(err, ErrNotRunning) {
		t.Errorf("RunNow = %v, want ErrNotRunning", err)
	}
}

// TestReadCollectConfig checks the values read from the settings table and the fallbacks.
func TestReadCollectConfig(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		give       map[string]string
		wantPaused bool
		want       time.Duration
	}{
		{"nothing stored", nil, false, 5 * time.Minute},
		{"paused", map[string]string{"collect_paused": "1"}, true, 5 * time.Minute},
		{"not paused", map[string]string{"collect_paused": "0"}, false, 5 * time.Minute},
		{"interval", map[string]string{"poll_interval_minutes": "30"}, false, 30 * time.Minute},
		{"the longest", map[string]string{"poll_interval_minutes": "1440"}, false, 24 * time.Hour},
		{"too long", map[string]string{"poll_interval_minutes": "1441"}, false, 5 * time.Minute},
		{"empty", map[string]string{"poll_interval_minutes": ""}, false, 5 * time.Minute},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			for k, v := range tt.give {
				exec(t, e.db, `INSERT INTO settings (key, value) VALUES (?, ?)`, k, v)
			}
			got, err := ReadCollectConfig(context.Background(), e.db, 5*time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if got.Paused != tt.wantPaused || got.Interval != tt.want {
				t.Errorf("config = %+v, want paused %v and interval %s", got, tt.wantPaused, tt.want)
			}
		})
	}
}

// TestStoreCollectConfig checks that a field left nil keeps its stored value.
func TestStoreCollectConfig(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	yes, minutes := true, 15
	if err := StoreCollectConfig(context.Background(), e.db, &yes, &minutes); err != nil {
		t.Fatal(err)
	}
	no := false
	if err := StoreCollectConfig(context.Background(), e.db, &no, nil); err != nil {
		t.Fatal(err)
	}
	got, err := ReadCollectConfig(context.Background(), e.db, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.Paused || got.Interval != 15*time.Minute {
		t.Errorf("config = %+v, want running every 15 minutes", got)
	}
}

// TestCheckEndedPaused checks that the end check asks Promobit nothing while the fetches are paused, and goes on
// when they are resumed.
func TestCheckEndedPaused(t *testing.T) {
	t.Parallel()
	e := newEndedEnv(t, map[string]string{"https://pb/oferta/ended/": "FINISHED"})
	exec(t, e.db, `INSERT INTO settings (key, value) VALUES ('collect_paused', '1')`)
	if err := e.CheckEnded(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.asked) != 0 {
		t.Fatalf("asked %v while paused, want nothing", e.asked)
	}
	exec(t, e.db, `UPDATE settings SET value = '0' WHERE key = 'collect_paused'`)
	if err := e.CheckEnded(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.asked) == 0 {
		t.Error("the end check asked nothing after resuming")
	}
}
