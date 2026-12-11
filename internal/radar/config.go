package radar

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"
)

const (
	// settingPaused is the settings key that holds "1" while the fetches are paused.
	settingPaused = "collect_paused"
	// settingInterval is the settings key that holds the minutes between two fetch rounds.
	settingInterval = "poll_interval_minutes"
	// MaxIntervalMinutes is the longest interval between two fetch rounds the app accepts, one day.
	MaxIntervalMinutes = 1440
	// recheckEvery is the longest the fetch loop waits before it reads the settings again.
	recheckEvery = time.Minute
)

// CollectConfig is what the administrator can change about the fetches without a restart.
type CollectConfig struct {
	// Paused tells whether no fetch round and no end check may start.
	Paused bool
	// Interval is the time between the end of a round and the start of the next one, before jitter.
	Interval time.Duration
}

// Execer runs a statement. *sql.DB and *sql.Tx implement it.
type Execer interface {
	// ExecContext runs query with args.
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// ReadCollectConfig reads the pause and the interval from the settings table. A missing, malformed or out of range
// interval gives def.
func ReadCollectConfig(ctx context.Context, d *sql.DB, def time.Duration) (CollectConfig, error) {
	cfg := CollectConfig{Interval: def}
	rows, err := d.QueryContext(ctx, `SELECT key, value FROM settings WHERE key IN (?, ?)`, settingPaused, settingInterval)
	if err != nil {
		return cfg, fmt.Errorf("radar: read the fetch settings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return cfg, fmt.Errorf("radar: read the fetch settings: %w", err)
		}
		switch key {
		case settingPaused:
			cfg.Paused = value == "1"
		case settingInterval:
			if n, err := strconv.Atoi(value); err == nil && n >= 1 && n <= MaxIntervalMinutes {
				cfg.Interval = time.Duration(n) * time.Minute
			}
		}
	}
	if err := rows.Err(); err != nil {
		return cfg, fmt.Errorf("radar: read the fetch settings: %w", err)
	}
	return cfg, nil
}

// StoreCollectConfig saves the pause and the interval in minutes; a nil argument leaves that setting as it is. The
// caller has checked the interval.
func StoreCollectConfig(ctx context.Context, q Execer, paused *bool, minutes *int) error {
	const upsert = `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`
	if paused != nil {
		v := "0"
		if *paused {
			v = "1"
		}
		if _, err := q.ExecContext(ctx, upsert, settingPaused, v); err != nil {
			return fmt.Errorf("radar: store the pause: %w", err)
		}
	}
	if minutes != nil {
		if _, err := q.ExecContext(ctx, upsert, settingInterval, strconv.Itoa(*minutes)); err != nil {
			return fmt.Errorf("radar: store the interval: %w", err)
		}
	}
	return nil
}

// ErrPaused is returned by RunNow while the administrator has paused the fetches.
var ErrPaused = errors.New("radar: the fetches are paused")

// Config returns the fetch settings, with the interval of the configuration when none is saved.
func (r *Radar) Config(ctx context.Context) (CollectConfig, error) {
	return ReadCollectConfig(ctx, r.DB, r.Cfg.PollInterval)
}

// loopConfig reads the settings for the fetch loop. When they cannot be read it returns a paused state, so a
// failing database never starts a round, and the next look tries again.
func (r *Radar) loopConfig(ctx context.Context, def time.Duration) CollectConfig {
	cfg, err := ReadCollectConfig(ctx, r.DB, def)
	if err != nil {
		if ctx.Err() == nil {
			r.Log.Error("read the fetch settings", "err", err)
		}
		cfg.Paused = true
	}
	return cfg
}

// paused tells whether the fetches are paused; a failed read counts as paused.
func (r *Radar) paused(ctx context.Context) bool {
	return r.loopConfig(ctx, r.Cfg.PollInterval).Paused
}

// awaitRound waits until the next fetch round may start and reports false when ctx ended first. A round may start
// once the interval plus jitter has passed since last (the end of the previous round, zero before the first), or at
// once after Wake, and never while the fetches are paused. The settings are read again at least every minute, so a
// change counts within a minute.
func (r *Radar) awaitRound(ctx context.Context, wake <-chan struct{}, def time.Duration, last time.Time, jitter time.Duration) bool {
	woken := false
	for {
		cfg := r.loopConfig(ctx, def)
		if ctx.Err() != nil {
			return false
		}
		var remaining time.Duration
		if !last.IsZero() {
			due := last.Add(max(cfg.Interval+jitter, 0))
			remaining = due.Sub(r.now())
			r.setNextRun(due)
		}
		if !cfg.Paused && (woken || remaining <= 0) {
			return true
		}
		woken = false
		slice := recheckEvery
		if !cfg.Paused && remaining < slice {
			slice = remaining
		}
		select {
		case <-ctx.Done():
			return false
		case <-r.after(slice):
		case <-wake:
			woken = true
		}
	}
}

// Wake starts a fetch round now, as RunNow does but without its one-minute limit and without checking the pause
// itself: the loop starts nothing while the fetches are paused. The API calls it when the administrator resumes.
func (r *Radar) Wake() {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	if !r.state.looping || r.state.status.Running {
		return
	}
	select {
	case r.wakeChan() <- struct{}{}:
	default: // a signal is already waiting
	}
}
