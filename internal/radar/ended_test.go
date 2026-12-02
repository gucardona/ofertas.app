package radar

import (
	"context"
	"errors"
	"fmt"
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
	deal(3, "promobit", "https://pb/oferta/no-match/", recent, "")                                       // nobody sees it
	deal(4, "telegram", "https://cutt.ly/x", recent, "yes")                                              // not Promobit
	deal(5, "promobit", "https://pb/oferta/old/", _now.Add(-31*24*time.Hour).Format(timeLayout), "yes")  // too old
	deal(7, "promobit", "https://pb/oferta/week/", _now.Add(-20*24*time.Hour).Format(timeLayout), "yes") // old, still in the window
	deal(6, "promobit", "https://pb/oferta/broken/", recent, "yes")                                      // fetch fails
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
	want := []string{"https://pb/oferta/broken/", "https://pb/oferta/ended/", "https://pb/oferta/running/", "https://pb/oferta/week/"}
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

// TestCheckEndedStampsThePagesAsked checks that every page asked gets ended_checked_at, FINISHED or not and
// failed fetches too, so a removed offer does not sit first in line forever.
func TestCheckEndedStampsThePagesAsked(t *testing.T) {
	t.Parallel()
	e := newEndedEnv(t, map[string]string{"https://pb/oferta/ended/": "FINISHED", "https://pb/oferta/running/": "APPROVED"})
	if err := e.CheckEnded(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		id      int64
		stamped bool
	}{{1, true}, {2, true}, {6, true}, {3, false}, {4, false}, {5, false}} {
		got := count(t, e.db, `SELECT COUNT(*) FROM deals WHERE id = ? AND ended_checked_at = ?`, tt.id, _now.Format(timeLayout)) == 1
		if got != tt.stamped {
			t.Errorf("deal %d: ended_checked_at set = %v, want %v", tt.id, got, tt.stamped)
		}
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM deals WHERE id = 6 AND ended_at IS NULL`); n != 1 {
		t.Error("a failed fetch must not mark the deal ended")
	}
}

// TestCheckEndedRotates checks that with more deals than one call asks about, two calls ask all of them and none is
// asked twice before the others have been asked once.
func TestCheckEndedRotates(t *testing.T) {
	t.Parallel()
	e := &endedEnv{env: newEnv(t)}
	e.OfferStatus = func(_ context.Context, url string) (string, error) {
		e.asked = append(e.asked, url)
		return "APPROVED", nil
	}
	topic := e.addTopic(t, "TV", true, false, 0, "tv")
	const total = 51
	for i := int64(1); i <= total; i++ {
		url := fmt.Sprintf("https://pb/oferta/%d/", i)
		seen := _now.Add(-time.Duration(i) * time.Hour).Format(timeLayout)
		exec(t, e.db, `INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES (?, ?, 'TV', ?, ?)`, i, url, url, seen)
		exec(t, e.db, `INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at, seen_at)
			VALUES (?, (SELECT id FROM sources WHERE kind = 'promobit' LIMIT 1), ?, ?, ?, ?)`, i, url, url, seen, seen)
		exec(t, e.db, `INSERT INTO matches (deal_id, topic_id, verdict, decided_by, created_at) VALUES (?, ?, 'yes', 'rules', ?)`,
			i, topic, seen)
	}
	if err := e.CheckEnded(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.asked) != endedBatch {
		t.Fatalf("round 1 asked %d, want %d", len(e.asked), endedBatch)
	}
	first := map[string]bool{}
	for _, u := range e.asked {
		first[u] = true
	}
	if len(first) != endedBatch {
		t.Fatalf("round 1 asked %d distinct URLs, want %d", len(first), endedBatch)
	}
	e.asked = nil
	if err := e.CheckEnded(context.Background()); err != nil {
		t.Fatal(err)
	}
	if e.asked[0] != "https://pb/oferta/51/" || first[e.asked[0]] {
		t.Errorf("round 2 started with %q, want the one deal round 1 left out (51)", e.asked[0])
	}
	seen := map[string]bool{}
	for _, u := range e.asked {
		if seen[u] {
			t.Errorf("round 2 asked %q twice", u)
		}
		seen[u] = true
	}
	all := map[string]bool{}
	for u := range first {
		all[u] = true
	}
	for _, u := range e.asked {
		all[u] = true
	}
	if len(all) != total {
		t.Errorf("two rounds asked %d distinct deals, want %d", len(all), total)
	}
}

// TestCheckEndedFailingFetchesDoNotStarveTheRest checks that 50 deals whose fetch always fails (offers removed from
// Promobit) do not keep a healthy deal from being asked: after two rounds it was.
func TestCheckEndedFailingFetchesDoNotStarveTheRest(t *testing.T) {
	t.Parallel()
	e := &endedEnv{env: newEnv(t)}
	e.OfferStatus = func(_ context.Context, url string) (string, error) {
		e.asked = append(e.asked, url)
		if url == "https://pb/oferta/healthy/" {
			return "APPROVED", nil
		}
		return "", errors.New("404")
	}
	topic := e.addTopic(t, "TV", true, false, 0, "tv")
	add := func(id int64, url string, ago time.Duration) {
		seen := _now.Add(-ago).Format(timeLayout)
		exec(t, e.db, `INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES (?, ?, 'TV', ?, ?)`, id, url, url, seen)
		exec(t, e.db, `INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at, seen_at)
			VALUES (?, (SELECT id FROM sources WHERE kind = 'promobit' LIMIT 1), ?, ?, ?, ?)`, id, url, url, seen, seen)
		exec(t, e.db, `INSERT INTO matches (deal_id, topic_id, verdict, decided_by, created_at) VALUES (?, ?, 'yes', 'rules', ?)`, id, topic, seen)
	}
	for i := int64(1); i <= endedBatch; i++ {
		add(i, fmt.Sprintf("https://pb/oferta/gone-%d/", i), time.Duration(i)*time.Hour)
	}
	add(100, "https://pb/oferta/healthy/", 20*24*time.Hour)
	for round := 0; round < 2; round++ {
		if err := e.CheckEnded(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	asked := false
	for _, u := range e.asked {
		asked = asked || u == "https://pb/oferta/healthy/"
	}
	if !asked {
		t.Error("the healthy deal was never asked in two rounds: failing fetches starve the rotation")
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
