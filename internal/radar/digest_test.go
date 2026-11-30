package radar

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"ofertas/internal/source"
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
		{"disabled in settings", _now.Add(8 * time.Hour), `INSERT INTO settings (key, value) VALUES ('digest_enabled', '0')`, false, nil, 0, 0, false},
		{"custom hour", _now.Add(time.Hour), `INSERT INTO settings (key, value) VALUES ('digest_hour', '13')`, false, nil, 1, 1, false},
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

// TestDigestLoopBacksOffAfterAFailure checks that the loop ticks every minute, waits 15 minutes after a failed
// send before trying again, and stops on cancel.
func TestDigestLoopBacksOffAfterAFailure(t *testing.T) {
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
			e.mail.err = nil // the mail server is back, but the loop must still wait out its backoff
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
	if e.mail.attempts != 2 {
		t.Errorf("send attempts = %d, want 2: one failure, then one retry after 15 minutes (not one per tick)", e.mail.attempts)
	}
}

// TestDigestIncludesClaudeYes checks that a "yes" Claude gave to an old deal, one too old for a push, still
// goes into the digest while the deal is inside the digest window.
func TestDigestIncludesClaudeYes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6", 0))
	e.addTopic(t, "TV LG C6", true, false, 500000, "oled")
	e.run(t)
	if got := str(t, e.db, `SELECT verdict FROM matches`); got != "maybe" {
		t.Fatalf("verdict = %q, want maybe (price unknown under a ceiling)", got)
	}
	exec(t, e.db, `UPDATE deals SET first_seen_at = '2026-11-27T15:00:00Z'`) // three days old
	exec(t, e.db, `UPDATE matches SET verdict = 'yes', decided_by = 'claude'`)
	if err := e.NotifyPending(context.Background()); err != nil || len(e.push.pushes) != 0 {
		t.Fatalf("NotifyPending: err = %v, pushes = %d, want none for a deal older than 24 h", err, len(e.push.pushes))
	}

	e.Now = func() time.Time { return _now.Add(8 * time.Hour) }
	if err := e.digestOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.mail.html) != 1 || !contains(e.mail.html[0], "TV LG OLED C6") {
		t.Fatalf("digest = %v, want one mail with the deal", e.mail.subjects)
	}
}

// TestDigestDayBoundaryLocal checks that "today" is the local day: a digest sent at 23:30 São Paulo time, which is
// already the next day in UTC, counts for the local day, and 00:30 the next local day is before the digest hour.
func TestDigestDayBoundaryLocal(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6", 700000))
	e.addTopic(t, "TV LG C6", false, false, 0, "oled")
	e.run(t)

	e.Now = func() time.Time { return time.Date(2026, 12, 1, 2, 30, 0, 0, time.UTC) } // 23:30 on Nov 30 in São Paulo
	if err := e.digestOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.mail.subjects) != 1 {
		t.Fatalf("digests at 23:30 = %d, want 1", len(e.mail.subjects))
	}
	if got := str(t, e.db, `SELECT value FROM settings WHERE key = 'digest_last_sent'`); got != "2026-11-30" {
		t.Errorf("digest_last_sent = %q, want the local date 2026-11-30", got)
	}

	// a new deal arrives; at 00:30 the next local day the digest hour has not come yet
	e.Now = func() time.Time { return time.Date(2026, 12, 1, 3, 30, 0, 0, time.UTC) }
	e.sources["vrlofertas"].posts = []source.Post{post("2", "TV LG OLED C6 65", 800000)}
	e.run(t)
	if err := e.digestOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.mail.subjects) != 1 {
		t.Errorf("digests at 00:30 = %d, want still 1", len(e.mail.subjects))
	}

	e.Now = func() time.Time { return time.Date(2026, 12, 1, 23, 30, 0, 0, time.UTC) } // 20:30 on Dec 1
	if err := e.digestOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.mail.subjects) != 2 {
		t.Errorf("digests on Dec 1 evening = %d, want 2", len(e.mail.subjects))
	}
}

// TestDigestUnknownPriceRendersSemPreco checks that a deal with no price shows "Sem preço" in both bodies.
func TestDigestUnknownPriceRendersSemPreco(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6", 0))
	e.addTopic(t, "TV LG C6", false, false, 0, "oled")
	e.run(t)
	e.Now = func() time.Time { return _now.Add(8 * time.Hour) }
	if err := e.digestOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.mail.html) != 1 {
		t.Fatalf("digests = %d, want 1", len(e.mail.html))
	}
	if !contains(e.mail.html[0], "Sem preço") || !contains(e.mail.text[0], "Sem preço") {
		t.Errorf("bodies lack \"Sem preço\":\nhtml: %s\ntext: %s", e.mail.html[0], e.mail.text[0])
	}
	if contains(e.mail.html[0]+e.mail.text[0], "R$ 0,00") {
		t.Error("a zero price was printed")
	}
}

// TestSendTestDigest checks the test digest: it sends the latest confirmed deals even if they went out already, says
// it is a test, falls back to a sample deal, and never marks anything as sent.
func TestSendTestDigest(t *testing.T) {
	t.Parallel()
	t.Run("latest confirmed deals, already sent or not", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		topic := e.addTopic(t, "TV", false, false, 0, "tv")
		for i, seen := range []string{"2026-11-30T10:00:00Z", "2026-11-30T11:00:00Z"} {
			exec(t, e.db, `INSERT INTO deals (id, product_key, title, url, price_cents, first_seen_at) VALUES (?, ?, ?, 'https://x/', 100000, ?)`,
				i+1, "k"+string(rune('a'+i)), "TV "+string(rune('A'+i)), seen)
			exec(t, e.db, `INSERT INTO matches (deal_id, topic_id, verdict, decided_by, digest_at, created_at) VALUES (?, ?, 'yes', 'rules', ?, ?)`,
				i+1, topic, seen, seen) // both already went out in a digest
		}
		exec(t, e.db, `UPDATE matches SET hidden_at = '2026-11-30T12:00:00Z' WHERE deal_id = 1`)

		if err := e.SendTestDigest(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(e.mail.subjects) != 1 || !strings.HasPrefix(e.mail.subjects[0], "[Teste] Ofertas de hoje") {
			t.Fatalf("subjects = %q, want one starting with [Teste]", e.mail.subjects)
		}
		if !strings.Contains(e.mail.html[0], "TV B") || strings.Contains(e.mail.html[0], "TV A") {
			t.Error("the test digest should hold the visible confirmed deal (TV B) and not the hidden one (TV A)")
		}
		if n := count(t, e.db, `SELECT COUNT(*) FROM matches WHERE digest_at IS NULL`); n != 0 {
			t.Errorf("%d matches changed", n)
		}
		if got := str(t, e.db, `SELECT COALESCE((SELECT value FROM settings WHERE key = 'digest_last_sent'), '')`); got != "" {
			t.Errorf("digest_last_sent = %q: a test must not use up the day's digest", got)
		}
	})
	t.Run("a sample deal when there is nothing", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		if err := e.SendTestDigest(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(e.mail.html) != 1 || !strings.Contains(e.mail.html[0], "Oferta de exemplo") {
			t.Fatalf("html = %q, want the sample deal", e.mail.html)
		}
	})
	t.Run("no mailer", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.Mailer = nil
		if err := e.SendTestDigest(context.Background()); !errors.Is(err, ErrNoMailer) {
			t.Errorf("error = %v, want ErrNoMailer", err)
		}
	})
	t.Run("a failed send is returned", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.mail.err = errors.New("smtp down")
		if err := e.SendTestDigest(context.Background()); err == nil {
			t.Error("want an error")
		}
	})
}
