package radar

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"
)

// endedEnv is a radar with deals that came from Promobit or Telegram, matched or not, and a fake Promobit
// status per offer URL.
type endedEnv struct {
	*env
	asked []string
}

// newEndedEnv inserts the deals of the CheckEnded tests and answers statuses from statuses.
func newEndedEnv(t *testing.T, statuses map[string]string) *endedEnv {
	t.Helper()
	e := &endedEnv{env: newEnv(t)}
	e.OfferStatus = func(_ context.Context, url string) (string, error) {
		e.asked = append(e.asked, url)
		if s, ok := statuses[url]; ok {
			return s, nil
		}
		return "", errors.New("unreachable")
	}
	topic := e.addTopic(t, "TV", true, false, 0, "tv")
	deal := func(id int64, kind, url, seen, verdict string) {
		exec(t, e.db, `INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES (?, ?, 'TV', ?, ?)`,
			id, url, url, seen)
		exec(t, e.db, `INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at, seen_at)
			VALUES (?, (SELECT id FROM sources WHERE kind = ? LIMIT 1), ?, ?, ?, ?)`, id, kind, url, url, seen, seen)
		if verdict != "" {
			exec(t, e.db, `INSERT INTO matches (deal_id, topic_id, verdict, decided_by, created_at) VALUES (?, ?, ?, 'rules', ?)`,
				id, topic, verdict, seen)
		}
	}
	recent := _now.Add(-2 * time.Hour).Format(timeLayout)
	deal(1, "promobit", "https://pb/oferta/ended/", recent, "yes")
	deal(2, "promobit", "https://pb/oferta/running/", recent, "maybe")
	deal(3, "promobit", "https://pb/oferta/no-match/", recent, "")                                     // nobody sees it
	deal(4, "telegram", "https://cutt.ly/x", recent, "yes")                                            // not Promobit
	deal(5, "promobit", "https://pb/oferta/old/", _now.Add(-8*24*time.Hour).Format(timeLayout), "yes") // too old
	deal(6, "promobit", "https://pb/oferta/broken/", recent, "yes")                                    // fetch fails
	return e
}

// TestCheckEnded checks which deals are asked about and that only FINISHED marks a deal ended.
func TestCheckEnded(t *testing.T) {
	t.Parallel()
	e := newEndedEnv(t, map[string]string{"https://pb/oferta/ended/": "FINISHED", "https://pb/oferta/running/": "APPROVED"})
	if err := e.CheckEnded(context.Background()); err != nil {
		t.Fatal(err)
	}
	sort.Strings(e.asked)
	want := []string{"https://pb/oferta/broken/", "https://pb/oferta/ended/", "https://pb/oferta/running/"}
	if !reflect.DeepEqual(e.asked, want) {
		t.Errorf("asked = %q, want %q", e.asked, want)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM deals WHERE ended_at IS NOT NULL`); n != 1 {
		t.Errorf("ended deals = %d, want 1", n)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM deals WHERE id = 1 AND ended_at = ?`, _now.Format(timeLayout)); n != 1 {
		t.Error("deal 1 is not marked ended at the current time")
	}

	e.asked = nil
	if err := e.CheckEnded(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, u := range e.asked {
		if u == "https://pb/oferta/ended/" {
			t.Error("a deal already ended was asked about again")
		}
	}
}

// TestEndedDealsAreNotPushedOrMailed checks that an ended deal leaves the push queue and the digest.
func TestEndedDealsAreNotPushedOrMailed(t *testing.T) {
	t.Parallel()
	e := newEndedEnv(t, map[string]string{"https://pb/oferta/ended/": "FINISHED"})
	if err := e.CheckEnded(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := e.NotifyPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	// yes matches: 1 (ended), 4, 5 (older than the push window), 6
	if n := len(e.push.pushes); n != 2 {
		t.Errorf("pushes = %d, want 2 (deals 4 and 6; deal 1 ended)", n)
	}
	data, _, err := e.digestData(context.Background(), e.userID, _now)
	if err != nil {
		t.Fatal(err)
	}
	for _, topic := range data.Topics {
		for _, d := range topic.Deals {
			if d.URL == "https://pb/oferta/ended/" {
				t.Error("the ended deal is in the digest")
			}
		}
	}
}
