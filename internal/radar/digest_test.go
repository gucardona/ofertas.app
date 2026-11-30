package radar

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestDigestOnce checks when the digest goes out and what it marks.
func TestDigestOnce(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		now       time.Time
		setup     string
		noMailer  bool
		mailErr   error
		wantSent  int
		wantMarks int // matches with digest_at set afterwards
		wantErr   bool
	}{
		{"after the hour it sends", _now.Add(9 * time.Hour), "", false, nil, 1, 1, false}, // 21:00 BRT
		{"at the hour it sends", _now.Add(8 * time.Hour), "", false, nil, 1, 1, false},    // 20:00 BRT
		{"before the hour it waits", _now.Add(4 * time.Hour), "", false, nil, 0, 0, false},
		{"disabled in settings", _now.Add(8 * time.Hour), `UPDATE settings SET value = '0' WHERE key = 'digest_enabled'`, false, nil, 0, 0, false},
		{"custom hour", _now.Add(time.Hour), `UPDATE settings SET value = '13' WHERE key = 'digest_hour'`, false, nil, 1, 1, false},
		{"already sent today", _now.Add(8 * time.Hour), `INSERT INTO settings (key, value) VALUES ('digest_last_sent', '2026-11-30')`, false, nil, 0, 0, false},
		{"sent yesterday", _now.Add(8 * time.Hour), `INSERT INTO settings (key, value) VALUES ('digest_last_sent', '2026-11-29')`, false, nil, 1, 1, false},
		{"hidden match is left out", _now.Add(8 * time.Hour), `UPDATE matches SET hidden_at = '2026-11-30T16:00:00Z'`, false, nil, 0, 0, false},
		{"already in a digest", _now.Add(8 * time.Hour), `UPDATE matches SET digest_at = '2026-11-29T23:00:00Z'`, false, nil, 0, 0, false},
		{"maybe is left out", _now.Add(8 * time.Hour), `UPDATE matches SET verdict = 'maybe'`, false, nil, 0, 0, false},
		{"paused topic is left out", _now.Add(8 * time.Hour), `UPDATE topics SET paused = 1`, false, nil, 0, 0, false},
		{"stale deal is left out", _now.Add(8 * time.Hour), `UPDATE deals SET first_seen_at = '2026-11-20T10:00:00Z'`, false, nil, 0, 0, false},
		{"no mailer", _now.Add(8 * time.Hour), "", true, nil, 0, 0, false},
		{"mail failure leaves everything for a retry", _now.Add(8 * time.Hour), "", false, errors.New("smtp down"), 0, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6", 700000))
			e.addTopic(t, "TV LG C6", false, false, 0, "oled")
			e.run(t)
			if tt.setup != "" {
				exec(t, e.db, tt.setup)
			}
			now := tt.now
			e.Now = func() time.Time { return now }
			if tt.noMailer {
				e.Mailer = nil
			}
			e.mail.err = tt.mailErr

			err := e.digestOnce(context.Background())
			if (err != nil) != tt.wantErr {
				t.Fatalf("digestOnce error = %v, wantErr %v", err, tt.wantErr)
			}
			if len(e.mail.subjects) != tt.wantSent {
				t.Fatalf("digests sent = %d, want %d", len(e.mail.subjects), tt.wantSent)
			}
			marks := count(t, e.db, `SELECT COUNT(*) FROM matches WHERE digest_at IS NOT NULL AND digest_at >= '2026-11-30'`)
			if marks != tt.wantMarks {
				t.Errorf("matches marked = %d, want %d", marks, tt.wantMarks)
			}
			if tt.wantSent == 1 {
				if got := str(t, e.db, `SELECT value FROM settings WHERE key = 'digest_last_sent'`); got != "2026-11-30" {
					t.Errorf("digest_last_sent = %q, want 2026-11-30", got)
				}
				if !contains(e.mail.html[0], "TV LG OLED C6", "https://ofertas.example/ajustes") {
					t.Errorf("html misses the deal or the settings link:\n%s", e.mail.html[0])
				}
			}
		})
	}
}

// TestDigestOnceSendsOncePerDay checks that a second tick the same day sends nothing, and that a match
// that arrives later waits for the next day.
func TestDigestOnceSendsOncePerDay(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6", 700000))
	e.addTopic(t, "TV LG C6", false, false, 0, "oled")
	e.run(t)
	now := _now.Add(8 * time.Hour)
	e.Now = func() time.Time { return now }
	for i := 0; i < 2; i++ {
		if err := e.digestOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.mail.subjects) != 1 {
		t.Errorf("digests = %d, want 1", len(e.mail.subjects))
	}
	now = now.Add(24 * time.Hour)
	exec(t, e.db, `INSERT INTO deals (product_key, title, url, first_seen_at) VALUES ('k', 'Outra OLED', 'https://x/', ?)`,
		now.Add(-time.Hour).Format(timeLayout))
	e.sources["vrlofertas"].posts = nil
	exec(t, e.db, `INSERT INTO matches (deal_id, topic_id, verdict, decided_by) VALUES (2, 1, 'yes', 'rules')`)
	if err := e.digestOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.mail.subjects) != 2 {
		t.Errorf("digests after a day = %d, want 2", len(e.mail.subjects))
	}
}

// TestDigestOnceEmptyDoesNotConsumeTheDay checks that with nothing to send the day stays open.
func TestDigestOnceEmptyDoesNotConsumeTheDay(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.Now = func() time.Time { return _now.Add(8 * time.Hour) }
	if err := e.digestOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.mail.subjects) != 0 || count(t, e.db, `SELECT COUNT(*) FROM settings WHERE key = 'digest_last_sent'`) != 0 {
		t.Error("an empty digest must send nothing and leave digest_last_sent alone")
	}
}

// TestDigestLoop checks that the loop ticks every minute, backs off after a failure and stops on cancel.
func TestDigestLoop(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6", 700000))
	e.addTopic(t, "TV LG C6", false, false, 0, "oled")
	e.run(t)
	clock := _now.Add(8 * time.Hour)
	e.Now = func() time.Time { return clock }
	e.mail.err = errors.New("smtp down")

	var waits []time.Duration
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.After = func(d time.Duration) <-chan time.Time {
		waits = append(waits, d)
		clock = clock.Add(d)
		if len(waits) == 3 {
			e.mail.err = nil
		}
		if len(waits) == 20 {
			cancel()
		}
		c := make(chan time.Time, 1)
		c <- clock
		return c
	}
	done := make(chan struct{})
	go func() { e.DigestLoop(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("DigestLoop did not stop")
	}
	for _, w := range waits {
		if w != time.Minute {
			t.Fatalf("waits = %v, want one minute each", waits)
		}
	}
	if len(e.mail.subjects) != 1 {
		t.Errorf("digests = %d, want 1 after the retry window", len(e.mail.subjects))
	}
}
