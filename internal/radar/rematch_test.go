package radar

import (
	"context"
	"errors"
	"testing"
)

// TestRematch checks which deals a topic is matched against and that no push is sent.
func TestRematch(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		paused      bool
		urgent      bool
		wantMatches int
	}{
		{"recent deals match, old ones do not", false, true, 2},
		{"paused topic is left alone", true, true, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			insert := func(key, title, seen string) {
				exec(t, e.db, `INSERT INTO deals (product_key, title, url, price_cents, first_seen_at)
					VALUES (?, ?, 'https://x/', 700000, ?)`, key, title, seen)
			}
			insert("k1", "TV LG OLED C6", "2026-11-29T10:00:00Z")
			insert("k2", "Monitor OLED", "2026-11-24T16:00:00Z")
			insert("k3", "TV LG OLED antiga", "2026-11-20T10:00:00Z") // older than 7 days
			insert("k4", "Geladeira", "2026-11-30T10:00:00Z")
			topic := e.addTopic(t, "OLED", tt.urgent, tt.paused, 0, "oled")

			if err := e.Rematch(context.Background(), topic); err != nil {
				t.Fatal(err)
			}
			if n := count(t, e.db, `SELECT COUNT(*) FROM matches WHERE topic_id = ?`, topic); n != tt.wantMatches {
				t.Errorf("matches = %d, want %d", n, tt.wantMatches)
			}
			if n := count(t, e.db, `SELECT COUNT(*) FROM matches WHERE verdict = 'yes' AND notified_at IS NULL`); n != 0 {
				t.Errorf("%d yes matches would still be pushed", n)
			}
			if err := e.NotifyPending(context.Background()); err != nil {
				t.Fatal(err)
			}
			if n := len(e.push.pushes); n != 0 {
				t.Errorf("pushes = %d, want 0", n)
			}
		})
	}
}

// TestRematchTopicChanges checks that a topic edit updates rules verdicts and keeps Claude's.
func TestRematchTopicChanges(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	exec(t, e.db, `INSERT INTO deals (product_key, title, url, first_seen_at) VALUES
		('k1', 'TV LG OLED C6', 'https://x/1', '2026-11-30T10:00:00Z'),
		('k2', 'TV LG OLED G5', 'https://x/2', '2026-11-30T10:00:00Z')`)
	topic := e.addTopic(t, "TV", false, false, 0, "oled")
	if err := e.Rematch(context.Background(), topic); err != nil {
		t.Fatal(err)
	}
	exec(t, e.db, `UPDATE matches SET verdict = 'yes', decided_by = 'claude' WHERE deal_id = 2`)
	exec(t, e.db, `INSERT INTO topic_terms (topic_id, kind, term) VALUES (?, 'none', 'c6')`, topic)
	exec(t, e.db, `INSERT INTO topic_terms (topic_id, kind, term) VALUES (?, 'none', 'g5')`, topic)

	if err := e.Rematch(context.Background(), topic); err != nil {
		t.Fatal(err)
	}
	if got := str(t, e.db, `SELECT verdict FROM matches WHERE deal_id = 1`); got != "no" {
		t.Errorf("rules verdict = %q, want no", got)
	}
	if got := str(t, e.db, `SELECT verdict FROM matches WHERE deal_id = 2`); got != "yes" {
		t.Errorf("claude verdict = %q, want yes", got)
	}
}

// TestRematchUnknownTopic checks the error for a topic that does not exist.
func TestRematchUnknownTopic(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if err := e.Rematch(context.Background(), 99); !errors.Is(err, ErrNoTopic) {
		t.Errorf("Rematch error = %v, want ErrNoTopic", err)
	}
}
