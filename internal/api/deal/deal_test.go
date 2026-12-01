package deal_test

import (
	"reflect"
	"testing"
	"time"

	"ofertas/internal/api/apitest"
	"ofertas/internal/api/httpx"
)

// now is the frozen clock of the tests.
var now = time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)

// listResponse is the body of GET /api/deals.
type listResponse struct {
	Deals []struct {
		ID            int64    `json:"id"`
		Title         string   `json:"title"`
		Store         string   `json:"store"`
		URL           string   `json:"url"`
		PriceCents    int64    `json:"price_cents"`
		OldPriceCents int64    `json:"old_price_cents"`
		Coupon        string   `json:"coupon"`
		FirstSeenAt   string   `json:"first_seen_at"`
		EndedAt       *string  `json:"ended_at"`
		Sources       []string `json:"sources"`
		Topic         struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"topic"`
		Hidden bool `json:"hidden"`
	} `json:"deals"`
	ReviewCount int `json:"review_count"`
}

// seed fills the database with two topics and four deals:
//
//	deal 1 (oldest, two sources, coupon) yes for topic 1; deal 2 maybe for topic 1; deal 3 yes for topic 2;
//	deal 4 (newest) yes for topic 1 but hidden.
func seed(app *apitest.App) {
	at := func(ago time.Duration) string { return httpx.Stamp(now.Add(-ago)) }
	app.Exec(`INSERT INTO topics (id, name, user_id) VALUES (1, 'TV LG C6', (SELECT MIN(id) FROM users)), (2, 'Geladeira', (SELECT MIN(id) FROM users))`)
	app.Exec(`INSERT INTO deals (id, product_key, title, store, url, price_cents, old_price_cents, coupon, first_seen_at) VALUES
		(1, 'a', 'TV LG C6 55', 'Amazon', 'https://a.example/1', 500000, 700000, 'CUPOM10', ?),
		(2, 'b', 'TV LG C6 65', 'KaBuM', 'https://a.example/2', NULL, NULL, NULL, ?),
		(3, 'c', 'Geladeira Frost Free', 'Magalu', 'https://a.example/3', 300000, NULL, NULL, ?),
		(4, 'd', 'TV LG C6 77', 'Amazon', 'https://a.example/4', 900000, NULL, NULL, ?)`,
		at(3*time.Hour), at(2*time.Hour), at(time.Hour), at(time.Minute))
	app.Exec(`INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at) VALUES
		(1, 2, 'p1', 'https://a.example/1', ?), (1, 1, 'p2', 'https://a.example/1', ?), (2, 1, 'p3', 'https://a.example/2', ?)`,
		at(time.Hour), at(time.Hour), at(time.Hour))
	app.Exec(`INSERT INTO matches (deal_id, topic_id, verdict, decided_by, hidden_at) VALUES
		(1, 1, 'yes', 'rules', NULL), (2, 1, 'maybe', 'rules', NULL), (3, 2, 'yes', 'rules', NULL), (4, 1, 'yes', 'rules', ?)`, at(time.Second))
}

func newApp(t *testing.T) (*apitest.App, *apitest.Client) {
	t.Helper()
	app := apitest.New(t)
	app.SetNow(func() time.Time { return now })
	return app, app.Register("Ana", "ana@example.com")
}

func TestListConfirmedNewestFirst(t *testing.T) {
	app, ana := newApp(t)
	seed(app)

	var out listResponse
	ana.Do("GET", "/api/deals", nil, 200, &out)
	var ids []int64
	for _, d := range out.Deals {
		ids = append(ids, d.ID)
	}
	if want := []int64{3, 1}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("confirmed ids = %v, want %v (hidden left out, newest first)", ids, want)
	}
	if out.ReviewCount != 1 {
		t.Errorf("review_count = %d, want 1", out.ReviewCount)
	}
	d := out.Deals[1]
	if d.Title != "TV LG C6 55" || d.Store != "Amazon" || d.PriceCents != 500000 || d.OldPriceCents != 700000 ||
		d.Coupon != "CUPOM10" || d.Topic.ID != 1 || d.Topic.Name != "TV LG C6" || d.Hidden {
		t.Errorf("deal 1 = %+v", d)
	}
	if want := []string{"EscolhaSegura", "VRL Melhores Promoções"}; !reflect.DeepEqual(d.Sources, want) {
		t.Errorf("sources = %v, want %v", d.Sources, want)
	}
	if out.Deals[0].Sources == nil {
		t.Error("a deal with no posts must list sources as [], not null")
	}
	if d.EndedAt != nil {
		t.Errorf("ended_at = %q, want null for a deal not known to have ended", *d.EndedAt)
	}
}

func TestListShowsWhenADealEnded(t *testing.T) {
	app, ana := newApp(t)
	seed(app)
	app.Exec(`UPDATE deals SET ended_at = '2026-11-30T14:00:00Z' WHERE id = 1`)

	var out listResponse
	ana.Do("GET", "/api/deals", nil, 200, &out)
	for _, d := range out.Deals {
		if d.ID == 1 && (d.EndedAt == nil || *d.EndedAt != "2026-11-30T14:00:00Z") {
			t.Errorf("deal 1 ended_at = %v, want 2026-11-30T14:00:00Z", d.EndedAt)
		}
	}
}

func TestListFilters(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  []int64
	}{
		{"topic", "?topic=2", []int64{3}},
		{"review", "?status=review", []int64{2}},
		{"review of another topic", "?status=review&topic=2", nil},
		{"confirmed explicit", "?status=confirmed&topic=1", []int64{1}},
		{"with hidden", "?hidden=1", []int64{4, 3, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, ana := newApp(t)
			seed(app)
			var out listResponse
			ana.Do("GET", "/api/deals"+tt.query, nil, 200, &out)
			var got []int64
			for _, d := range out.Deals {
				got = append(got, d.ID)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ids = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestReviewExcludesPausedTopics(t *testing.T) {
	app, ana := newApp(t)
	seed(app)
	app.Exec(`UPDATE topics SET paused = 1 WHERE id = 1`)
	var out listResponse
	ana.Do("GET", "/api/deals?status=review", nil, 200, &out)
	if len(out.Deals) != 0 {
		t.Errorf("review list has %d deals of a paused topic, want 0", len(out.Deals))
	}
	if out.ReviewCount != 0 {
		t.Errorf("review_count = %d, want 0 while the topic is paused", out.ReviewCount)
	}
	app.Exec(`UPDATE topics SET paused = 0 WHERE id = 1`)
	ana.Do("GET", "/api/deals?status=review", nil, 200, &out)
	if len(out.Deals) != 1 || out.ReviewCount != 1 {
		t.Errorf("after resuming: %d deals, review_count %d, want 1 and 1", len(out.Deals), out.ReviewCount)
	}
}

func TestListRejectsBadFilters(t *testing.T) {
	_, ana := newApp(t)
	for _, q := range []string{"?status=x", "?topic=abc", "?topic=0"} {
		if got := ana.Status("GET", "/api/deals"+q, nil); got != 400 {
			t.Errorf("%s: status %d, want 400", q, got)
		}
	}
}

func TestListEmptyIsAnEmptyArray(t *testing.T) {
	_, ana := newApp(t)
	var raw map[string]any
	ana.Do("GET", "/api/deals", nil, 200, &raw)
	if list, ok := raw["deals"].([]any); !ok || len(list) != 0 {
		t.Fatalf("deals = %#v, want []", raw["deals"])
	}
}

func TestListNeedsLogin(t *testing.T) {
	app := apitest.New(t)
	if got := app.Anon().Status("GET", "/api/deals", nil); got != 401 {
		t.Fatalf("status %d, want 401", got)
	}
}

func TestHideAndUnhide(t *testing.T) {
	app, ana := newApp(t)
	seed(app)
	stream := apitest.OpenStream(t, ana)

	ana.Do("POST", "/api/matches/hide", map[string]int{"deal_id": 1, "topic_id": 1}, 204, nil)
	var out listResponse
	ana.Do("GET", "/api/deals", nil, 200, &out)
	if len(out.Deals) != 1 || out.Deals[0].ID != 3 {
		t.Fatalf("after hide: %+v", out.Deals)
	}
	select {
	case line := <-stream:
		if line == "" {
			t.Fatal("empty stream line")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("hiding did not tell the open tabs")
	}

	ana.Do("POST", "/api/matches/unhide", map[string]int{"deal_id": 1, "topic_id": 1}, 204, nil)
	ana.Do("GET", "/api/deals", nil, 200, &out)
	if len(out.Deals) != 2 {
		t.Fatalf("after unhide: %d deals, want 2", len(out.Deals))
	}
}

func TestHideErrors(t *testing.T) {
	app, ana := newApp(t)
	seed(app)
	tests := []struct {
		name string
		body any
		want int
	}{
		{"unknown pair", map[string]int{"deal_id": 3, "topic_id": 1}, 404},
		{"missing ids", map[string]int{"deal_id": 1}, 400},
		{"unknown field", map[string]any{"deal_id": 1, "topic_id": 1, "x": 1}, 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ana.Status("POST", "/api/matches/hide", tt.body); got != tt.want {
				t.Fatalf("status %d, want %d", got, tt.want)
			}
		})
	}
	if got := app.Anon().Status("POST", "/api/matches/hide", map[string]int{"deal_id": 1, "topic_id": 1}); got != 401 {
		t.Fatalf("anonymous: status %d, want 401", got)
	}
}

func TestDecideByHand(t *testing.T) {
	tests := []struct {
		name       string
		verdict    string
		wantStatus string // the list deal 2 ends up in
	}{
		{name: "confirm", verdict: "yes", wantStatus: "confirmed"},
		{name: "discard", verdict: "no", wantStatus: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, ana := newApp(t)
			seed(app)
			ana.Do("POST", "/api/matches/decide", map[string]any{"deal_id": 2, "topic_id": 1, "verdict": tt.verdict}, 204, nil)

			in := func(status string) bool {
				var out listResponse
				ana.Do("GET", "/api/deals?status="+status, nil, 200, &out)
				for _, d := range out.Deals {
					if d.ID == 2 {
						return true
					}
				}
				return false
			}
			if in("review") {
				t.Error("the deal is still under review")
			}
			if tt.wantStatus != "" && !in(tt.wantStatus) {
				t.Errorf("the deal is not in %s", tt.wantStatus)
			}
			if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE deal_id = 2 AND manual_at IS NOT NULL`); n != 1 {
				t.Error("the decision is not marked manual")
			}
			if len(app.Pushes().All()) != 0 {
				t.Error("a manual confirm pushed; the person is looking at it already")
			}

			ana.Do("POST", "/api/matches/undecide", map[string]any{"deal_id": 2, "topic_id": 1}, 204, nil)
			if !in("review") {
				t.Error("undo did not put the deal back under review")
			}
		})
	}
}

func TestDecideErrors(t *testing.T) {
	app, ana := newApp(t)
	seed(app)
	tests := []struct {
		name string
		body map[string]any
		want int
	}{
		{"not under review", map[string]any{"deal_id": 1, "topic_id": 1, "verdict": "no"}, 404},
		{"unknown pair", map[string]any{"deal_id": 9, "topic_id": 1, "verdict": "yes"}, 404},
		{"other verdict", map[string]any{"deal_id": 2, "topic_id": 1, "verdict": "maybe"}, 400},
		{"no ids", map[string]any{"verdict": "yes"}, 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ana.Status("POST", "/api/matches/decide", tt.body); got != tt.want {
				t.Errorf("status %d, want %d", got, tt.want)
			}
		})
	}
	if got := ana.Status("POST", "/api/matches/undecide", map[string]any{"deal_id": 1, "topic_id": 1}); got != 404 {
		t.Errorf("undecide on a rules verdict: status %d, want 404", got)
	}
}

// twoReaders makes Ana and Bia both match deal 1, which source 1 (followed by both) and a channel only Ana follows
// posted. It returns their clients.
func twoReaders(t *testing.T) (app *apitest.App, ana, bia *apitest.Client) {
	t.Helper()
	app, ana = newApp(t)
	bia = app.SecondUser()
	app.Exec(`INSERT INTO sources (id, kind, name, handle) VALUES (50, 'telegram', '@canal_da_ana', 'canal_da_ana')`)
	app.Exec(`INSERT INTO user_sources (user_id, source_id) VALUES (?, 50)`, ana.User.ID)
	app.Exec(`INSERT INTO topics (id, name, user_id) VALUES (1, 'TV Ana', ?), (2, 'TV Bia', ?)`, ana.User.ID, bia.User.ID)
	app.Exec(`INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES (1, 'a', 'TV LG', 'https://a.example/1', ?)`,
		httpx.Stamp(now.Add(-time.Hour)))
	app.Exec(`INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at) VALUES
		(1, 50, 'p1', 'u', ?), (1, 1, 'p2', 'u', ?)`, httpx.Stamp(now), httpx.Stamp(now))
	app.Exec(`INSERT INTO matches (deal_id, topic_id, verdict, decided_by) VALUES (1, 1, 'yes', 'rules'), (1, 2, 'yes', 'rules')`)
	return app, ana, bia
}

func TestListNamesOnlySourcesTheCallerFollows(t *testing.T) {
	_, ana, bia := twoReaders(t)
	var out listResponse
	ana.Do("GET", "/api/deals", nil, 200, &out)
	if want := []string{"@canal_da_ana", "VRL Melhores Promoções"}; !reflect.DeepEqual(out.Deals[0].Sources, want) {
		t.Errorf("Ana sources = %v, want %v", out.Deals[0].Sources, want)
	}
	bia.Do("GET", "/api/deals", nil, 200, &out)
	if want := []string{"VRL Melhores Promoções"}; !reflect.DeepEqual(out.Deals[0].Sources, want) {
		t.Errorf("Bia sources = %v, want only %v", out.Deals[0].Sources, want)
	}
}

func TestListNamesNothingWhenNoFollowedSourcePostedIt(t *testing.T) {
	app, _, bia := twoReaders(t)
	app.Exec(`DELETE FROM user_sources WHERE user_id = ? AND source_id = 1`, bia.User.ID)
	var out listResponse
	bia.Do("GET", "/api/deals", nil, 200, &out)
	if len(out.Deals) != 1 || out.Deals[0].Sources == nil || len(out.Deals[0].Sources) != 0 {
		t.Errorf("after unfollowing, deals = %+v, want the match kept with sources []", out.Deals)
	}
}

func TestListKeepsMatchesAfterUnfollowAndSwitchOff(t *testing.T) {
	app, _, bia := twoReaders(t)
	var out listResponse
	app.Exec(`UPDATE user_sources SET enabled = 0 WHERE user_id = ? AND source_id = 1`, bia.User.ID)
	bia.Do("GET", "/api/deals", nil, 200, &out)
	if len(out.Deals) != 1 || !reflect.DeepEqual(out.Deals[0].Sources, []string{"VRL Melhores Promoções"}) {
		t.Errorf("after the switch is off: %+v, want the match, with its source still named (still followed)", out.Deals)
	}
	app.Exec(`DELETE FROM user_sources WHERE user_id = ? AND source_id = 1`, bia.User.ID)
	bia.Do("GET", "/api/deals", nil, 200, &out)
	if len(out.Deals) != 1 {
		t.Errorf("after unfollowing: %d deals, want the existing match kept", len(out.Deals))
	}
}

// ids returns the deal ids of a list response, in order.
func (l listResponse) ids() []int64 {
	out := []int64{}
	for _, d := range l.Deals {
		out = append(out, d.ID)
	}
	return out
}

// TestTwoPeopleWithDifferentLimitsSeeDifferentLists checks that the same deal, ended five days ago, is gone from the
// list of the person with the 3-day default and still in the list of the person who chose 7 days.
func TestTwoPeopleWithDifferentLimitsSeeDifferentLists(t *testing.T) {
	app, ana, bia := twoReaders(t)
	app.Exec(`UPDATE deals SET ended_at = ? WHERE id = 1`, httpx.Stamp(now.Add(-5*24*time.Hour)))
	app.Exec(`UPDATE users SET ended_ttl_days = 7 WHERE id = ?`, bia.User.ID)
	var out listResponse
	ana.Do("GET", "/api/deals", nil, 200, &out)
	if got := out.ids(); len(got) != 0 {
		t.Errorf("Ana (3 days) sees %v, want nothing", got)
	}
	bia.Do("GET", "/api/deals", nil, 200, &out)
	if got, want := out.ids(), []int64{1}; !reflect.DeepEqual(got, want) {
		t.Errorf("Bia (7 days) sees %v, want %v", got, want)
	}
}

// TestListHidesEndedDealsPastTheLimit checks one ended deal against several limits: the deal ended five days ago.
func TestListHidesEndedDealsPastTheLimit(t *testing.T) {
	app, ana, _ := twoReaders(t)
	app.Exec(`UPDATE deals SET ended_at = ? WHERE id = 1`, httpx.Stamp(now.Add(-5*24*time.Hour)))
	tests := []struct {
		name string
		give int
		want []int64
	}{
		{"default of 3 days hides it", 3, []int64{}},
		{"7 days keeps it", 7, []int64{1}},
		{"30 days keeps it", 30, []int64{1}},
		{"never hide keeps it", 0, []int64{1}},
		{"5 days keeps it, the edge", 5, []int64{1}},
		{"1 day hides it", 1, []int64{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app.Exec(`UPDATE users SET ended_ttl_days = ? WHERE id = ?`, tt.give, ana.User.ID)
			var out listResponse
			ana.Do("GET", "/api/deals", nil, 200, &out)
			if got := out.ids(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Ana with %d days sees %v, want %v", tt.give, got, tt.want)
			}
		})
	}
}

// TestListKeepsDealsThatEndedInsideTheLimit checks that a deal ended one day ago still shows, struck through.
func TestListKeepsDealsThatEndedInsideTheLimit(t *testing.T) {
	app, ana, _ := twoReaders(t)
	app.Exec(`UPDATE deals SET ended_at = ? WHERE id = 1`, httpx.Stamp(now.Add(-24*time.Hour)))
	var out listResponse
	ana.Do("GET", "/api/deals", nil, 200, &out)
	if len(out.Deals) != 1 || out.Deals[0].EndedAt == nil {
		t.Errorf("deals = %+v, want the ended deal inside the 3-day limit", out.Deals)
	}
}

// TestListLimitAppliesToTopicFilterAndReviewCount checks that the same limit leaves an ended deal out of the topic
// filter and of review_count, and that review_count counts it again when the limit is lifted.
func TestListLimitAppliesToTopicFilterAndReviewCount(t *testing.T) {
	app, ana := newApp(t)
	seed(app)
	app.Exec(`UPDATE deals SET ended_at = ? WHERE id IN (1, 2)`, httpx.Stamp(now.Add(-5*24*time.Hour)))

	var out listResponse
	ana.Do("GET", "/api/deals?topic=1", nil, 200, &out)
	if len(out.Deals) != 0 || out.ReviewCount != 0 {
		t.Errorf("topic 1 with the 3-day limit: deals %v, review_count %d; want none and 0", out.ids(), out.ReviewCount)
	}
	ana.Do("GET", "/api/deals?status=review", nil, 200, &out)
	if len(out.Deals) != 0 {
		t.Errorf("review list = %v, want the ended maybe left out", out.ids())
	}
	app.Exec(`UPDATE users SET ended_ttl_days = 0 WHERE id = ?`, ana.User.ID)
	ana.Do("GET", "/api/deals?topic=1", nil, 200, &out)
	if want := []int64{1}; !reflect.DeepEqual(out.ids(), want) || out.ReviewCount != 1 {
		t.Errorf("topic 1, never hide: deals %v, review_count %d; want %v and 1", out.ids(), out.ReviewCount, want)
	}
}
