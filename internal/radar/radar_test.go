package radar

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"ofertas/internal/notify"
	"ofertas/internal/source"
)

// TestRunOnceMatches checks the deal and match rows and the pushes for one post per case.
func TestRunOnceMatches(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		urgent       bool
		paused       bool
		maxPrice     int64
		post         source.Post
		wantVerdict  string // "" means no match row
		wantNotified bool
		wantPushes   int
	}{
		{"yes on an urgent topic pushes", true, false, 0, post("1", "TV LG OLED C6 55", 700000), "yes", true, 1},
		{"yes on a digest topic waits for the digest", false, false, 0, post("1", "TV LG OLED C6 55", 700000), "yes", false, 0},
		{"paused topic is ignored", true, true, 0, post("1", "TV LG OLED C6 55", 700000), "", false, 0},
		{"above the ceiling is not stored", true, false, 500000, post("1", "TV LG OLED C6 55", 700000), "", false, 0},
		{"missing price under a ceiling is a maybe", true, false, 500000, post("1", "TV LG OLED C6 55", 0), "maybe", false, 0},
		{"unrelated title is not stored", true, false, 0, post("1", "Cadeira gamer", 90000), "", false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.addSource(t, "vrlofertas", tt.post)
			topic := e.addTopic(t, "TV LG C6", tt.urgent, tt.paused, tt.maxPrice, "oled", "c6")
			e.run(t)

			if n := count(t, e.db, `SELECT COUNT(*) FROM deals`); n != 1 {
				t.Fatalf("deals = %d, want 1 (a deal with no match is still stored)", n)
			}
			got := str(t, e.db, `SELECT verdict FROM matches WHERE topic_id = ?`, topic)
			if got != tt.wantVerdict {
				t.Errorf("verdict = %q, want %q", got, tt.wantVerdict)
			}
			notified := str(t, e.db, `SELECT notified_at FROM matches WHERE topic_id = ?`, topic) != ""
			if notified != tt.wantNotified {
				t.Errorf("notified = %v, want %v", notified, tt.wantNotified)
			}
			if n := len(e.push.pushes); n != tt.wantPushes {
				t.Errorf("pushes = %d, want %d", n, tt.wantPushes)
			}
		})
	}
}

// TestRunOncePushCarriesTheAppLink checks that the push gets the deal and the app URL.
func TestRunOncePushCarriesTheAppLink(t *testing.T) {
	t.Parallel()
	for _, publicURL := range []string{"https://ofertas.example", ""} {
		e := newEnv(t)
		e.Cfg.PublicURL = publicURL
		e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6 55", 700000))
		topicID := e.addTopic(t, "TV LG C6", true, false, 0, "oled")
		e.run(t)
		if len(e.push.pushes) != 1 {
			t.Fatalf("pushes = %d, want 1", len(e.push.pushes))
		}
		want := ""
		if publicURL != "" {
			want = fmt.Sprintf("%s/?t=%d", publicURL, topicID)
		}
		p := e.push.pushes[0]
		if p.AppURL != want || p.Click != "https://short.example/1" {
			t.Errorf("push = %+v, want app URL %q and the deal link", p, want)
		}
	}
}

// TestRunOnceTwiceNotifiesOnce checks that reading the same post again changes nothing.
func TestRunOnceTwiceNotifiesOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	src := e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6 55", 700000))
	e.addTopic(t, "TV LG C6", true, false, 0, "oled")
	e.run(t)
	e.run(t)
	if n := len(e.push.pushes); n != 1 {
		t.Errorf("pushes = %d, want 1", n)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM deals`); n != 1 {
		t.Errorf("deals = %d, want 1", n)
	}
	if src.got != "1" {
		t.Errorf("second fetch asked for %q, want the stored last post id", src.got)
	}
}

// TestRunOnceSkipsPostsWithoutLink checks that a post with no URL makes no deal but still moves the cursor.
func TestRunOnceSkipsPostsWithoutLink(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	p := post("7", "TV LG OLED C6 55", 700000)
	p.URL = ""
	e.addSource(t, "vrlofertas", p)
	e.addTopic(t, "TV LG C6", true, false, 0, "oled")
	e.run(t)
	if n := count(t, e.db, `SELECT COUNT(*) FROM deals`); n != 0 {
		t.Errorf("deals = %d, want 0", n)
	}
	if got := str(t, e.db, `SELECT last_post_id FROM sources WHERE handle = 'vrlofertas'`); got != "7" {
		t.Errorf("last_post_id = %q, want 7", got)
	}
}

// TestRunOnceDedup checks the product key from a resolved link and the title key when resolution fails.
func TestRunOnceDedup(t *testing.T) {
	t.Parallel()
	amazon := "https://www.amazon.com.br/dp/B0ABCDEFGH"
	tests := []struct {
		name      string
		resolved  map[string]string
		a, b      source.Post
		wantDeals int
		wantKey   string
		wantStore string
	}{
		{
			"same product behind different short links is one deal",
			map[string]string{"https://short.example/a": amazon, "https://short.example/b": amazon + "?tag=x"},
			post("a", "TV LG OLED", 700000), post("b", "TV LG OLED C6", 690000),
			1, "amazon:B0ABCDEFGH", "Amazon",
		},
		{
			"unresolved links fall back to the title key",
			nil,
			post("a", "TV LG OLED", 700000), post("b", "tv lg  oled!", 700000),
			1, "title:tv lg oled|700000", "",
		},
		{
			"unresolved links with other prices are two deals",
			nil,
			post("a", "TV LG OLED", 700000), post("b", "TV LG OLED", 650000),
			2, "title:tv lg oled|700000", "",
		},
		{
			"the store of the source wins over the one from the link",
			map[string]string{"https://short.example/a": amazon},
			func() source.Post { p := post("a", "TV LG OLED", 700000); p.Store = "Loja do Promobit"; return p }(),
			post("zz", "Outra coisa", 100),
			2, "amazon:B0ABCDEFGH", "Loja do Promobit",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.Resolver = fakeResolver(tt.resolved)
			e.addSource(t, "vrlofertas", tt.a)
			e.addSource(t, "escolhasegura", tt.b)
			e.run(t)
			if n := count(t, e.db, `SELECT COUNT(*) FROM deals`); n != tt.wantDeals {
				t.Fatalf("deals = %d, want %d", n, tt.wantDeals)
			}
			if got := str(t, e.db, `SELECT product_key FROM deals ORDER BY id LIMIT 1`); got != tt.wantKey {
				t.Errorf("product_key = %q, want %q", got, tt.wantKey)
			}
			if got := str(t, e.db, `SELECT store FROM deals ORDER BY id LIMIT 1`); got != tt.wantStore {
				t.Errorf("store = %q, want %q", got, tt.wantStore)
			}
		})
	}
}

// TestRunOnceRepostFromAnotherSourceDoesNotPushAgain checks that the same product posted by a second source in a
// later round joins the deal and does not push again.
func TestRunOnceRepostFromAnotherSourceDoesNotPushAgain(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	amazon := "https://www.amazon.com.br/dp/B0ABCDEFGH"
	e.Resolver = fakeResolver{"https://short.example/a": amazon, "https://short.example/b": amazon + "?tag=x"}
	e.addSource(t, "vrlofertas", post("a", "TV LG OLED C6", 700000))
	e.addTopic(t, "TV LG C6", true, false, 0, "oled")
	e.run(t)
	if n := len(e.push.pushes); n != 1 {
		t.Fatalf("pushes after the first round = %d, want 1", n)
	}

	e.addSource(t, "escolhasegura", post("b", "TV LG OLED C6 55", 700000))
	e.run(t)
	if n := len(e.push.pushes); n != 1 {
		t.Errorf("pushes after the repost = %d, want still 1", n)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM deals`); n != 1 {
		t.Errorf("deals = %d, want 1", n)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM deal_posts`); n != 2 {
		t.Errorf("deal_posts = %d, want 2 (one per source)", n)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM matches`); n != 1 {
		t.Errorf("matches = %d, want 1", n)
	}
}

// TestRunOnceOneDealTwoUrgentTopics checks that a deal that matches two urgent topics is pushed once per topic.
func TestRunOnceOneDealTwoUrgentTopics(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6 55", 700000))
	a := e.addTopic(t, "TV LG C6", true, false, 0, "oled")
	b := e.addTopic(t, "Qualquer OLED", true, false, 0, "oled", "lg")
	e.run(t)
	if n := len(e.push.pushes); n != 2 {
		t.Fatalf("pushes = %d, want 2", n)
	}
	got := map[string]bool{}
	for _, p := range e.push.pushes {
		got[p.AppURL] = true
	}
	for _, id := range []int64{a, b} {
		if want := fmt.Sprintf("https://ofertas.example/?t=%d", id); !got[want] {
			t.Errorf("no push led to %s; app URLs = %v", want, got)
		}
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM matches WHERE notified_at IS NOT NULL`); n != 2 {
		t.Errorf("notified matches = %d, want 2", n)
	}
	e.run(t)
	if n := len(e.push.pushes); n != 2 {
		t.Errorf("pushes after another round = %d, want still 2", n)
	}
}

// TestRunOnceTitleKeyWindowAcrossSources checks that two sources posting the same title and price (links that do
// not resolve) share a deal inside the 72 hour window and get one each outside it.
func TestRunOnceTitleKeyWindowAcrossSources(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		later     time.Duration
		wantDeals int
	}{
		{"71 hours later", 71 * time.Hour, 1},
		{"exactly 72 hours later", 72 * time.Hour, 1},
		{"73 hours later", 73 * time.Hour, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.addSource(t, "vrlofertas", post("a", "TV LG OLED C6", 700000))
			e.run(t)
			e.Now = func() time.Time { return _now.Add(tt.later) }
			e.addSource(t, "escolhasegura", post("b", "TV LG OLED C6", 700000))
			e.run(t)
			if n := count(t, e.db, `SELECT COUNT(*) FROM deals`); n != tt.wantDeals {
				t.Errorf("deals = %d, want %d", n, tt.wantDeals)
			}
		})
	}
}

// TestRunOnceWithoutTopics checks that deals are stored, and nothing else happens, when no topic exists.
func TestRunOnceWithoutTopics(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6 55", 700000))
	e.run(t)
	if n := count(t, e.db, `SELECT COUNT(*) FROM deals`); n != 1 {
		t.Errorf("deals = %d, want 1", n)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM matches`); n != 0 {
		t.Errorf("matches = %d, want 0", n)
	}
	if n := len(e.push.pushes); n != 0 {
		t.Errorf("pushes = %d, want 0", n)
	}
	if got := str(t, e.db, `SELECT last_error FROM sources WHERE handle = 'vrlofertas'`); got != "" {
		t.Errorf("last_error = %q, want none", got)
	}
}

// TestRunOnceLowerPriceUpgradesTheVerdict checks that a cheaper repost turns a maybe into a push.
func TestRunOnceLowerPriceUpgradesTheVerdict(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.Resolver = fakeResolver{
		"https://short.example/a": "https://www.amazon.com.br/dp/B0ABCDEFGH",
		"https://short.example/b": "https://www.amazon.com.br/dp/B0ABCDEFGH",
	}
	first := e.addSource(t, "vrlofertas", post("a", "TV LG OLED C6", 0))
	e.addTopic(t, "TV LG C6", true, false, 500000, "oled")
	e.run(t)
	if len(e.push.pushes) != 0 {
		t.Fatalf("a maybe must not push, got %d", len(e.push.pushes))
	}
	first.posts = nil
	e.addSource(t, "escolhasegura", post("b", "TV LG OLED C6", 450000))
	e.run(t)
	if got := e.push.titles(); len(got) != 1 {
		t.Errorf("pushes = %v, want one", got)
	}
	if got := str(t, e.db, `SELECT verdict FROM matches`); got != "yes" {
		t.Errorf("verdict = %q, want yes", got)
	}
	e.run(t)
	if len(e.push.pushes) != 1 {
		t.Errorf("pushes after another run = %d, want 1", len(e.push.pushes))
	}
}

// TestRunOnceNeverDowngradesClaude checks that a rules verdict does not overwrite one decided by Claude.
func TestRunOnceNeverDowngradesClaude(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		claude string
	}{
		{"claude yes stays", "yes"},
		{"claude no stays", "no"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.Resolver = fakeResolver{
				"https://short.example/a": "https://www.amazon.com.br/dp/B0ABCDEFGH",
				"https://short.example/b": "https://www.amazon.com.br/dp/B0ABCDEFGH",
			}
			first := e.addSource(t, "vrlofertas", post("a", "TV LG OLED C6", 0))
			topic := e.addTopic(t, "TV LG C6", false, false, 500000, "oled")
			e.run(t)
			exec(t, e.db, `UPDATE matches SET verdict = ?, decided_by = 'claude'`, tt.claude)
			first.posts = nil
			e.addSource(t, "escolhasegura", post("b", "TV LG OLED C6", 450000))
			e.run(t)
			if got := str(t, e.db, `SELECT verdict || '/' || decided_by FROM matches WHERE topic_id = ?`, topic); got != tt.claude+"/claude" {
				t.Errorf("match = %q, want %s/claude", got, tt.claude)
			}
		})
	}
}

// TestRunOnceSourceFailureIsolated checks that one failing source does not stop the others and that
// last_error is kept and then cleared.
func TestRunOnceSourceFailureIsolated(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	bad := e.addSource(t, "vrlofertas")
	bad.err = errors.New("boom")
	e.addSource(t, "escolhasegura", post("5", "TV LG OLED C6", 700000))
	e.addTopic(t, "TV LG C6", false, false, 0, "oled")
	e.run(t)

	if got := str(t, e.db, `SELECT last_error FROM sources WHERE handle = 'vrlofertas'`); got != "boom" {
		t.Errorf("last_error = %q, want boom", got)
	}
	if got := str(t, e.db, `SELECT last_fetch_at FROM sources WHERE handle = 'vrlofertas'`); got != "2026-11-30T15:00:00Z" {
		t.Errorf("last_fetch_at = %q", got)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM deals`); n != 1 {
		t.Errorf("deals = %d, want 1 from the healthy source", n)
	}
	if got := str(t, e.db, `SELECT last_post_id FROM sources WHERE handle = 'escolhasegura'`); got != "5" {
		t.Errorf("last_post_id = %q, want 5", got)
	}

	bad.err = nil
	e.run(t)
	if got := str(t, e.db, `SELECT last_error FROM sources WHERE handle = 'vrlofertas'`); got != "" {
		t.Errorf("last_error after recovery = %q, want empty", got)
	}
}

// TestRunOnceKeepsCursorWithoutPosts checks that an empty fetch keeps last_post_id.
func TestRunOnceKeepsCursorWithoutPosts(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.addSource(t, "vrlofertas")
	exec(t, e.db, `UPDATE sources SET last_post_id = '41' WHERE handle = 'vrlofertas'`)
	e.run(t)
	if got := str(t, e.db, `SELECT last_post_id FROM sources WHERE handle = 'vrlofertas'`); got != "41" {
		t.Errorf("last_post_id = %q, want 41", got)
	}
}

// TestRunOnceCancelled checks that a cancelled context stops the run without recording an error.
func TestRunOnceCancelled(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.addSource(t, "vrlofertas", post("1", "TV", 1000))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := e.RunOnce(ctx); err == nil {
		t.Error("RunOnce on a cancelled context should fail")
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM deals`); n != 0 {
		t.Errorf("deals = %d, want 0", n)
	}
}

// TestNotifyPending checks which matches are pushed.
func TestNotifyPending(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		setup      string // statement run after the match is created
		noPusher   bool
		pushErr    error
		wantPushes int
		wantSet    bool // notified_at set afterwards
		wantErr    bool
	}{
		{"pending yes is pushed", "", false, nil, 1, true, false},
		{"hidden match is not pushed", `UPDATE matches SET hidden_at = '2026-11-30T14:00:00Z'`, false, nil, 0, false, false},
		{"already notified is not pushed", `UPDATE matches SET notified_at = '2026-11-30T14:00:00Z'`, false, nil, 0, true, false},
		{"stale deal is not pushed", `UPDATE deals SET first_seen_at = '2026-11-29T14:00:00Z'`, false, nil, 0, false, false},
		{"maybe is not pushed", `UPDATE matches SET verdict = 'maybe'`, false, nil, 0, false, false},
		{"no pusher does nothing", "", true, nil, 0, false, false},
		{"failed push is retried later", "", false, errors.New("down"), 0, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6", 700000))
			e.addTopic(t, "TV LG C6", false, false, 0, "oled")
			e.run(t)
			exec(t, e.db, `UPDATE topics SET urgent = 1`)
			if tt.setup != "" {
				exec(t, e.db, tt.setup)
			}
			if tt.noPusher {
				e.Ntfy = nil
			}
			e.push.err = tt.pushErr
			err := e.NotifyPending(context.Background())
			if (err != nil) != tt.wantErr {
				t.Fatalf("NotifyPending error = %v, wantErr %v", err, tt.wantErr)
			}
			if n := len(e.push.pushes); n != tt.wantPushes {
				t.Errorf("pushes = %d, want %d", n, tt.wantPushes)
			}
			set := str(t, e.db, `SELECT notified_at FROM matches`) != ""
			if set != tt.wantSet {
				t.Errorf("notified_at set = %v, want %v", set, tt.wantSet)
			}
			if tt.pushErr != nil {
				e.push.err = nil
				if err := e.NotifyPending(context.Background()); err != nil || len(e.push.pushes) != 1 {
					t.Errorf("retry: err = %v, pushes = %d, want one push", err, len(e.push.pushes))
				}
			}
		})
	}
}

// gatedPusher blocks every Send until release is closed, so a test can hold one call in flight.
type gatedPusher struct {
	fakePusher
	entered chan struct{}
	release chan struct{}
}

// Send announces the call, waits for the release and then records p.
func (g *gatedPusher) Send(ctx context.Context, topic string, p notify.Push) error {
	g.entered <- struct{}{}
	<-g.release
	return g.fakePusher.Send(ctx, topic, p)
}

// TestNotifyPendingConcurrentCallsPushOnce checks that a second call made while the first is still sending does
// not push the same match again.
func TestNotifyPendingConcurrentCallsPushOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	g := &gatedPusher{entered: make(chan struct{}, 2), release: make(chan struct{})}
	e.Ntfy = g
	e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6", 700000))
	e.addTopic(t, "TV LG C6", false, false, 0, "oled")
	e.run(t)
	exec(t, e.db, `UPDATE topics SET urgent = 1`)
	var wg sync.WaitGroup
	call := func() {
		defer wg.Done()
		if err := e.NotifyPending(context.Background()); err != nil {
			t.Error(err)
		}
	}
	wg.Add(1)
	go call()
	<-g.entered
	wg.Add(1)
	go call()
	time.Sleep(200 * time.Millisecond) // long enough for an unserialized second call to reach Send
	close(g.release)
	wg.Wait()
	if n := len(g.titles()); n != 1 {
		t.Errorf("pushes = %d, want 1", n)
	}
}

// TestLoop checks that Loop runs right away, waits the interval plus jitter, and stops on cancel.
func TestLoop(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		interval time.Duration
		jitter   time.Duration
		wantWait time.Duration
	}{
		{"jitter adds", 5 * time.Minute, 20 * time.Second, 5*time.Minute + 20*time.Second},
		{"jitter subtracts", 5 * time.Minute, -30 * time.Second, 5*time.Minute - 30*time.Second},
		{"never negative", time.Second, -30 * time.Second, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.addSource(t, "vrlofertas", post("1", "TV", 1000))
			var waits []time.Duration
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			e.Jitter = func() time.Duration { return tt.jitter }
			e.After = func(d time.Duration) <-chan time.Time {
				waits = append(waits, d)
				if len(waits) == 2 {
					cancel()
				}
				c := make(chan time.Time, 1)
				c <- _now
				return c
			}
			done := make(chan struct{})
			go func() { e.Loop(ctx, tt.interval); close(done) }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("Loop did not stop")
			}
			if n := count(t, e.db, `SELECT COUNT(*) FROM deals`); n != 1 {
				t.Errorf("deals = %d, want 1 (a run happened right away)", n)
			}
			if len(waits) == 0 || !reflect.DeepEqual(waits[0], tt.wantWait) {
				t.Errorf("waits = %v, want first %v", waits, tt.wantWait)
			}
		})
	}
}

// TestDefaultSource checks the sources built from the table.
func TestDefaultSource(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		row  SourceRow
		want any
	}{
		{"telegram", SourceRow{Kind: "telegram", Handle: "vrlofertas"}, &source.Telegram{}},
		{"promobit", SourceRow{Kind: "promobit", Handle: "promobit"}, &source.Promobit{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := DefaultSource(tt.row)
			if reflect.TypeOf(got) != reflect.TypeOf(tt.want) {
				t.Errorf("DefaultSource(%+v) = %T, want %T", tt.row, got, tt.want)
			}
		})
	}
	if DefaultSource(SourceRow{Kind: "other"}) != nil {
		t.Error("an unknown kind should give no source")
	}
}

// TestOnChange checks that the radar tells the open screens when a fetch round or an end check changed what they show.
func TestOnChange(t *testing.T) {
	t.Parallel()
	t.Run("every fetch round", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.addSource(t, "vrlofertas", post("1", "TV", 1000))
		calls := 0
		e.OnChange = func() { calls++ }
		if err := e.RunOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		if calls != 1 {
			t.Errorf("OnChange calls after a round = %d, want 1", calls)
		}
	})
	t.Run("an end check only when a deal ended", func(t *testing.T) {
		t.Parallel()
		e := newEndedEnv(t, map[string]string{"https://pb/oferta/running/": "APPROVED"})
		calls := 0
		e.OnChange = func() { calls++ }
		if err := e.CheckEnded(context.Background()); err != nil {
			t.Fatal(err)
		}
		if calls != 0 {
			t.Errorf("OnChange calls with nothing ended = %d, want 0", calls)
		}
		e2 := newEndedEnv(t, map[string]string{"https://pb/oferta/ended/": "FINISHED"})
		e2.OnChange = func() { calls++ }
		if err := e2.CheckEnded(context.Background()); err != nil {
			t.Fatal(err)
		}
		if calls != 1 {
			t.Errorf("OnChange calls after a deal ended = %d, want 1", calls)
		}
	})
	t.Run("nil is fine", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		if err := e.RunOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	})
}

// TestNotifyPendingPerOwner checks that each push goes to its owner's topic, that a failed push stops only that
// owner's rows, and that an owner with no push topic (or no owner) gets no push and keeps the match unnotified.
func TestNotifyPendingPerOwner(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	bia := e.addUser(t, "Bia", "bia@example.com", "topic-bia")
	cid := e.addUser(t, "Cid", "cid@example.com", "")
	e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6", 700000), post("2", "TV LG OLED C6 65", 800000))
	e.Ntfy = nil // collect the matches first, push by hand below
	e.addTopic(t, "TV da Ana", true, false, 0, "oled")
	e.addTopicFor(t, bia, "TV da Bia", true, false, 0, "oled")
	e.addTopicFor(t, cid, "TV do Cid", true, false, 0, "oled")
	e.addTopicFor(t, 0, "TV sem dono", true, false, 0, "oled")
	e.run(t)
	e.Ntfy = e.push
	e.push.failTopics = map[string]bool{"topic-ana": true}

	err := e.NotifyPending(context.Background())
	if err == nil {
		t.Fatal("NotifyPending error = nil, want the failed push of the first owner")
	}
	if got := e.push.topics; len(got) != 2 || got[0] != "topic-bia" || got[1] != "topic-bia" {
		t.Errorf("push topics = %q, want both of Bia's pushes and none to Ana (failed) or Cid and the orphan topic", got)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM matches m JOIN topics t ON t.id = m.topic_id
		WHERE t.name = 'TV da Ana' AND m.notified_at IS NOT NULL`); n != 0 {
		t.Errorf("Ana's notified matches = %d, want 0 after the failed push", n)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM matches m JOIN topics t ON t.id = m.topic_id
		WHERE t.name = 'TV da Bia' AND m.notified_at IS NOT NULL`); n != 2 {
		t.Errorf("Bia's notified matches = %d, want 2", n)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM matches m JOIN topics t ON t.id = m.topic_id
		WHERE t.name IN ('TV do Cid', 'TV sem dono') AND m.notified_at IS NOT NULL`); n != 0 {
		t.Errorf("matches without a push topic marked notified = %d, want 0 (they wait for the digest)", n)
	}

	e.push.failTopics = nil
	if err := e.NotifyPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(e.push.topics); n != 4 {
		t.Errorf("pushes after the retry = %d, want 4 (Ana's two joined Bia's two)", n)
	}
}

// TestNotifyPendingFailedOwnerDoesNotBlockWithinTheBatch checks the order of rows: the owner whose push fails comes
// first, and the other owner's push still goes out in the same call.
func TestNotifyPendingFailedOwnerDoesNotBlockWithinTheBatch(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	bia := e.addUser(t, "Bia", "bia@example.com", "topic-bia")
	e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6", 700000))
	e.Ntfy = nil
	e.addTopic(t, "TV da Ana", true, false, 0, "oled")
	e.addTopicFor(t, bia, "TV da Bia", true, false, 0, "oled")
	e.run(t)
	e.Ntfy = e.push
	e.push.failTopics = map[string]bool{"topic-ana": true}
	_ = e.NotifyPending(context.Background())
	if got := e.push.topics; len(got) != 1 || got[0] != "topic-bia" {
		t.Errorf("push topics = %q, want only Bia's", got)
	}
}

// TestNotifyPendingFailingOwnerCannotFillTheBatch checks the batch is shared out per owner: an owner with 30
// older rows whose pushes keep failing does not fill the batch, and the other owner's push still goes out.
func TestNotifyPendingFailingOwnerCannotFillTheBatch(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	bia := e.addUser(t, "Bia", "bia@example.com", "topic-bia")
	ana := e.addTopic(t, "TV da Ana", true, false, 0, "oled")
	biaTopic := e.addTopicFor(t, bia, "TV da Bia", true, false, 0, "oled")
	for i := 1; i <= 31; i++ {
		seen := _now.Add(-2*time.Hour + time.Duration(i)*time.Minute).Format(timeLayout)
		exec(t, e.db, `INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES (?, ?, 'TV LG OLED', 'https://a.example/x', ?)`,
			i, fmt.Sprint("k", i), seen)
		topic := ana
		if i == 31 { // the newest deal is Bia's
			topic = biaTopic
		}
		exec(t, e.db, `INSERT INTO matches (deal_id, topic_id, verdict, decided_by) VALUES (?, ?, 'yes', 'rules')`, i, topic)
	}
	e.push.failTopics = map[string]bool{"topic-ana": true}

	if err := e.NotifyPending(context.Background()); err == nil {
		t.Fatal("NotifyPending error = nil, want Ana's failed push")
	}
	if got := e.push.topics; len(got) != 1 || got[0] != "topic-bia" {
		t.Errorf("push topics = %q, want Bia's push although Ana has 30 older failing rows", got)
	}
}
