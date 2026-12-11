package radar

import (
	"context"
	"errors"
	"time"
)

// manualCooldown is the least time between two manual rounds asked through RunNow.
const manualCooldown = time.Minute

// ErrTooSoon is returned by RunNow when the previous manual request was less than a minute ago.
var ErrTooSoon = errors.New("radar: a manual round was asked less than a minute ago")

// ErrNotRunning is returned by RunNow when the fetch loop is not running, as when collection is off.
var ErrNotRunning = errors.New("radar: the fetch loop is not running")

// Status is the state of the fetch loop.
type Status struct {
	// Running tells whether a round is in progress.
	Running bool
	// LastRunAt is when the last round ended; zero before the first one ends.
	LastRunAt time.Time
	// NextRunAt is when the next automatic round starts; zero before the first one ends.
	NextRunAt time.Time
}

// loopState is what Status and RunNow read and Loop writes, under Radar.stateMu.
type loopState struct {
	looping    bool
	status     Status
	lastManual time.Time
	// wake has room for one signal: RunNow puts one in, Loop takes it while waiting for the next round.
	wake chan struct{}
}

// wakeChan returns the channel RunNow signals, creating it the first time. The caller holds stateMu.
func (r *Radar) wakeChan() chan struct{} {
	if r.state.wake == nil {
		r.state.wake = make(chan struct{}, 1)
	}
	return r.state.wake
}

// Status returns the state of the fetch loop, and false when the loop is not running.
func (r *Radar) Status() (Status, bool) {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	return r.state.status, r.state.looping
}

// RunNow asks the fetch loop to start a round now instead of at its next time. While a round is running it does
// nothing more: the request is not queued for after it. It returns ErrNotRunning when the loop is not running,
// ErrPaused when the fetches are paused and ErrTooSoon when the previous manual request was less than a minute ago.
func (r *Radar) RunNow() error {
	if _, ok := r.Status(); !ok {
		return ErrNotRunning
	}
	if r.paused(context.Background()) {
		return ErrPaused
	}
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	if !r.state.looping {
		return ErrNotRunning
	}
	now := r.now()
	if !r.state.lastManual.IsZero() && now.Sub(r.state.lastManual) < manualCooldown {
		return ErrTooSoon
	}
	r.state.lastManual = now
	if r.state.status.Running {
		return nil
	}
	select {
	case r.wakeChan() <- struct{}{}:
	default: // a signal is already waiting
	}
	return nil
}

// startLoop marks the loop as running and returns the channel RunNow signals.
func (r *Radar) startLoop() <-chan struct{} {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	r.state.looping = true
	return r.wakeChan()
}

// stopLoop marks the loop as stopped.
func (r *Radar) stopLoop() {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	r.state.looping = false
	r.state.status.Running = false
}

// beginRound marks a round as running. A wake signal sent before it started is dropped, since this round
// serves it.
func (r *Radar) beginRound() {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	r.state.status.Running = true
	select {
	case <-r.wakeChan():
	default:
	}
}

// endRound records the end of a round and the time of the next one, wait from now.
func (r *Radar) endRound(wait time.Duration) {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	now := r.now()
	r.state.status = Status{LastRunAt: now, NextRunAt: now.Add(wait)}
}

// setNextRun records when the next automatic round starts, after a change of the interval moved it.
func (r *Radar) setNextRun(t time.Time) {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	if !r.state.status.Running {
		r.state.status.NextRunAt = t
	}
}
