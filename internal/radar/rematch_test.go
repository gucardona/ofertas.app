package radar

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

// TestRematch checks which deals a topic is matched against, and that the matches of the last 24 hours are pushed
// for an urgent topic, once.
func TestRematch(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		paused      bool
		urgent      bool
		wantMatches int
		wantPushes  []string
	}{
		{"recent deals match, the last day is pushed", false, true, 3, []string{"TV LG OLED C6 nova · R$ 7.000,00"}},
		{"a topic that is not urgent pushes nothing", false, false, 3, nil},
		{"paused topic is left alone", true, true, 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			insert := func(key, title, seen string) {
				exec(t, e.db, `INSERT INTO deals (product_key, title, url, price_cents, first_seen_at)
					VALUES (?, ?, 'https://x/', 700000, ?)`, key, title, seen)
			}
			insert("k0", "TV LG OLED C6 nova", "2026-11-30T12:00:00Z") // 3 h before _now: pushed
			insert("k1", "TV LG OLED C6", "2026-11-29T10:00:00Z")      // 29 h: matched, too old to push
			insert("k2", "Monitor OLED", "2026-11-24T16:00:00Z")
			insert("k3", "TV LG OLED antiga", "2026-11-20T10:00:00Z") // older than 7 days
			insert("k4", "Geladeira", "2026-11-30T10:00:00Z")
			topic := e.addTopic(t, "OLED", tt.urgent, tt.paused, 0, "oled")

			for range 2 { // a second save of the topic does not push the same deals again
				if err := e.Rematch(context.Background(), topic); err != nil {
					t.Fatal(err)
				}
			}
			if n := count(t, e.db, `SELECT COUNT(*) FROM matches WHERE topic_id = ?`, topic); n != tt.wantMatches {
				t.Errorf("matches = %d, want %d", n, tt.wantMatches)
			}
			if got := e.push.titles(); !reflect.DeepEqual(got, tt.wantPushes) {
				t.Errorf("pushes = %q, want %q", got, tt.wantPushes)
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

// TestManualVerdictSurvivesTheRules checks that a fetch-time rules verdict never overwrites a manual decision.
func TestManualVerdictSurvivesTheRules(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	exec(t, e.db, `INSERT INTO deals (product_key, title, url, first_seen_at) VALUES ('k1', 'TV LG OLED C6', 'https://x/1', ?)`,
		_now.Add(-time.Hour).Format(timeLayout))
	topic := e.addTopic(t, "TV", false, false, 0, "oled", "c6", "lg", "evo") // 3 of 4 terms: maybe
	if err := e.Rematch(context.Background(), topic); err != nil {
		t.Fatal(err)
	}
	if got := str(t, e.db, `SELECT verdict FROM matches WHERE deal_id = 1`); got != "maybe" {
		t.Fatalf("rules verdict = %q, want maybe", got)
	}
	exec(t, e.db, `UPDATE matches SET verdict = 'no', manual_at = ? WHERE deal_id = 1`, _now.Format(timeLayout))
	exec(t, e.db, `DELETE FROM topic_terms WHERE term = 'evo'`) // now the rules would say yes

	if err := e.Rematch(context.Background(), topic); err != nil {
		t.Fatal(err)
	}
	if got := str(t, e.db, `SELECT verdict FROM matches WHERE deal_id = 1`); got != "no" {
		t.Errorf("verdict after the rules ran again = %q, want the manual no", got)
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
