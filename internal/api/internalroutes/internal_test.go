package internalroutes_test

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"ofertas/internal/api/apitest"
	"ofertas/internal/api/httpx"
	"ofertas/internal/config"
)

// now is the frozen clock of the tests: 12:00 in São Paulo.
var now = time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)

// pendingBody is the body of GET /internal/pending.
type pendingBody struct {
	Pairs []struct {
		DealID  int64 `json:"deal_id"`
		TopicID int64 `json:"topic_id"`
		Deal    struct {
			Title      string `json:"title"`
			Store      string `json:"store"`
			PriceCents int64  `json:"price_cents"`
		} `json:"deal"`
		Topic struct {
			Name          string   `json:"name"`
			MaxPriceCents int64    `json:"max_price_cents"`
			MinPriceCents int64    `json:"min_price_cents"`
			All           []string `json:"all"`
			Any           []string `json:"any"`
			None          []string `json:"none"`
		} `json:"topic"`
	} `json:"pairs"`
	CallsToday int `json:"calls_today"`
	DailyCap   int `json:"daily_cap"`
}

// verdictsBody is the body of POST /internal/verdicts.
type verdictsBody struct {
	Applied int `json:"applied"`
	Ignored int `json:"ignored"`
}

// verdict is one entry of the verdicts request.
type verdict struct {
	DealID  int64  `json:"deal_id"`
	TopicID int64  `json:"topic_id"`
	Verdict string `json:"verdict"`
}

func newApp(t *testing.T, tweak func(*config.Config)) *apitest.App {
	t.Helper()
	app := apitest.NewWith(t, tweak)
	app.SetNow(func() time.Time { return now })
	return app
}

// at returns the stored timestamp of the clock minus ago.
func at(ago time.Duration) string { return httpx.Stamp(now.Add(-ago)) }

// seed adds an urgent topic with terms and n deals, each with a "maybe" match created one minute after the
// previous one.
func seed(app *apitest.App, n int) {
	app.Exec(`INSERT INTO users (id, name, email, password_hash, push_topic) VALUES (9001, 'Dono', 'dono@example.com', 'x', 'topic-dono')`)
	app.Exec(`INSERT INTO topics (id, name, max_price_cents, min_price_cents, urgent, user_id) VALUES (1, 'TV LG C6', 600000, 100000, 1, 9001)`)
	app.Exec(`INSERT INTO topic_terms (topic_id, kind, term) VALUES
		(1, 'all', 'oled'), (1, 'all', 'c6'), (1, 'any', '55'), (1, 'any', '65'), (1, 'none', 'nanocell')`)
	for i := 1; i <= n; i++ {
		app.Exec(`INSERT INTO deals (id, product_key, title, store, url, price_cents, first_seen_at) VALUES (?, ?, ?, 'Amazon', 'https://a.example/x', ?, ?)`,
			i, fmt.Sprint("k", i), fmt.Sprint("TV LG OLED ", i), 500000, at(time.Hour))
		app.Exec(`INSERT INTO matches (deal_id, topic_id, verdict, decided_by, created_at) VALUES (?, 1, 'maybe', 'rules', ?)`,
			i, at(time.Duration(n-i+1)*time.Minute))
	}
}

func TestTokenIsRequired(t *testing.T) {
	app := newApp(t, nil)
	tests := []struct {
		name  string
		token string
	}{
		{"none", ""},
		{"wrong", "wrong-token"},
		{"prefix of the right one", apitest.InternalToken[:10]},
		{"right one with extra", apitest.InternalToken + "x"},
	}
	routes := [][2]string{{"GET", "/internal/pending"}, {"POST", "/internal/verdicts"}, {"POST", "/internal/calls"}}
	for _, tt := range tests {
		for _, r := range routes {
			t.Run(tt.name+" "+r[0]+" "+r[1], func(t *testing.T) {
				if got := app.Internal(tt.token, r[0], r[1], map[string]any{}, nil); got != 401 {
					t.Fatalf("status %d, want 401", got)
				}
			})
		}
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM review_calls`); n != 0 {
		t.Fatalf("a refused call was counted")
	}
}

func TestEmptyConfiguredTokenRefusesEverything(t *testing.T) {
	app := newApp(t, func(c *config.Config) { c.InternalToken = "" })
	if got := app.Internal("", "GET", "/internal/pending", nil, nil); got != 401 {
		t.Fatalf("no header: status %d, want 401", got)
	}
	if got := app.Internal(" ", "GET", "/internal/pending", nil, nil); got != 401 {
		t.Fatalf("blank token: status %d, want 401", got)
	}
}

func TestPublicServerDoesNotServeInternalRoutes(t *testing.T) {
	app := newApp(t, nil)
	ana := app.Register("Ana", "ana@example.com")
	var out map[string]any
	ana.DoRaw("GET", "/internal/pending", nil, &out) // the public listener answers with the web app, not JSON
	if _, ok := out["pairs"]; ok {
		t.Fatal("the public listener answered an internal route")
	}
	ana.Status("POST", "/internal/calls", map[string]any{})
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM review_calls`); n != 0 {
		t.Fatal("the public listener counted a call")
	}
}

func TestPendingPayloadAndIssuing(t *testing.T) {
	app := newApp(t, nil)
	seed(app, 3)
	var out pendingBody
	if got := app.Internal(apitest.InternalToken, "GET", "/internal/pending", nil, &out); got != 200 {
		t.Fatalf("status %d", got)
	}
	if len(out.Pairs) != 3 || out.DailyCap != 60 || out.CallsToday != 0 {
		t.Fatalf("out = %+v", out)
	}
	p := out.Pairs[0]
	if p.DealID != 1 || p.TopicID != 1 || p.Deal.Title != "TV LG OLED 1" || p.Deal.Store != "Amazon" || p.Deal.PriceCents != 500000 ||
		p.Topic.Name != "TV LG C6" || p.Topic.MaxPriceCents != 600000 || p.Topic.MinPriceCents != 100000 ||
		!reflect.DeepEqual(p.Topic.All, []string{"c6", "oled"}) || !reflect.DeepEqual(p.Topic.Any, []string{"55", "65"}) ||
		!reflect.DeepEqual(p.Topic.None, []string{"nanocell"}) {
		t.Fatalf("pair = %+v", p)
	}
	if got := []int64{out.Pairs[0].DealID, out.Pairs[1].DealID, out.Pairs[2].DealID}; !reflect.DeepEqual(got, []int64{1, 2, 3}) {
		t.Errorf("order = %v, want oldest first", got)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE review_issued_at = '`+httpx.Stamp(now)+`'`); n != 3 {
		t.Errorf("%d pairs marked issued, want 3", n)
	}

	// issued pairs are not handed out again within the hour...
	var again pendingBody
	app.Internal(apitest.InternalToken, "GET", "/internal/pending", nil, &again)
	if len(again.Pairs) != 0 || again.Pairs == nil {
		t.Errorf("second call: pairs = %v, want []", again.Pairs)
	}
	// ...but are after it
	app.SetNow(func() time.Time { return now.Add(61 * time.Minute) })
	app.Internal(apitest.InternalToken, "GET", "/internal/pending", nil, &again)
	if len(again.Pairs) != 3 {
		t.Errorf("after an hour: %d pairs, want 3", len(again.Pairs))
	}
}

func TestPendingSkipsHiddenMatchesAndPausedTopics(t *testing.T) {
	app := newApp(t, nil)
	seed(app, 3)
	app.Exec(`UPDATE matches SET hidden_at = ? WHERE deal_id = 1`, at(time.Minute))
	var out pendingBody
	app.Internal(apitest.InternalToken, "GET", "/internal/pending", nil, &out)
	if len(out.Pairs) != 2 || out.Pairs[0].DealID != 2 {
		t.Fatalf("pairs = %+v, want deals 2 and 3 only", out.Pairs)
	}
	app.Exec(`UPDATE matches SET review_issued_at = NULL`)
	app.Exec(`UPDATE topics SET paused = 1`)
	app.Internal(apitest.InternalToken, "GET", "/internal/pending", nil, &out)
	if len(out.Pairs) != 0 {
		t.Fatalf("%d pairs of a paused topic handed out, want 0", len(out.Pairs))
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE review_issued_at IS NOT NULL`); n != 0 {
		t.Errorf("%d pairs marked issued although none was handed out", n)
	}
}

func TestPendingLimitsToFiftyAndOnlyMaybe(t *testing.T) {
	app := newApp(t, nil)
	seed(app, 55)
	app.Exec(`UPDATE matches SET verdict = 'yes' WHERE deal_id = 1`)
	app.Exec(`UPDATE matches SET verdict = 'no' WHERE deal_id = 2`)
	var out pendingBody
	app.Internal(apitest.InternalToken, "GET", "/internal/pending", nil, &out)
	if len(out.Pairs) != 50 || out.Pairs[0].DealID != 3 {
		t.Fatalf("%d pairs, first deal %d; want 50 starting at deal 3", len(out.Pairs), out.Pairs[0].DealID)
	}
	var rest pendingBody
	app.Internal(apitest.InternalToken, "GET", "/internal/pending", nil, &rest)
	if len(rest.Pairs) != 3 {
		t.Fatalf("second call: %d pairs, want the 3 left (deals 53 to 55)", len(rest.Pairs))
	}
}

func TestPendingServesOneOwnerPerPass(t *testing.T) {
	app := newApp(t, nil)
	seed(app, 60) // owner 9001, topic 1: a broad topic with 60 pairs, created 60 to 1 minutes ago
	app.Exec(`INSERT INTO users (id, name, email, password_hash) VALUES (9002, 'Outra', 'outra@example.com', 'x')`)
	app.Exec(`INSERT INTO topics (id, name, user_id) VALUES (2, 'Geladeira', 9002)`)
	app.Exec(`INSERT INTO topic_terms (topic_id, kind, term) VALUES (2, 'all', 'geladeira')`)
	app.Exec(`INSERT INTO matches (deal_id, topic_id, verdict, decided_by, created_at) VALUES
		(1, 2, 'maybe', 'rules', ?), (2, 2, 'maybe', 'rules', ?)`, at(30*time.Minute), at(30*time.Minute))

	topics := func(out pendingBody) map[int64]int {
		n := map[int64]int{}
		for _, p := range out.Pairs {
			n[p.TopicID]++
		}
		return n
	}
	tests := []struct {
		pass string
		want map[int64]int
	}{
		{"first: the owner of the oldest pair, up to 50", map[int64]int{1: 50}},
		{"second: the other owner, whose pairs now wait longest", map[int64]int{2: 2}},
		{"third: the rest of the broad topic", map[int64]int{1: 10}},
		{"fourth: nothing left", map[int64]int{}},
	}
	for _, tt := range tests {
		var out pendingBody
		app.Internal(apitest.InternalToken, "GET", "/internal/pending", nil, &out)
		if got := topics(out); !reflect.DeepEqual(got, tt.want) {
			t.Fatalf("%s: pairs per topic = %v, want %v", tt.pass, got, tt.want)
		}
	}
}

func TestPendingSkipsTopicsWithoutAnOwner(t *testing.T) {
	app := newApp(t, nil)
	app.Exec(`INSERT INTO topics (id, name) VALUES (1, 'Sem dono')`)
	app.Exec(`INSERT INTO topic_terms (topic_id, kind, term) VALUES (1, 'all', 'tv')`)
	app.Exec(`INSERT INTO deals (id, product_key, title, store, url, first_seen_at) VALUES (1, 'k', 'TV', 'Amazon', 'https://a.example/x', ?)`, at(time.Hour))
	app.Exec(`INSERT INTO matches (deal_id, topic_id, verdict, decided_by, created_at) VALUES (1, 1, 'maybe', 'rules', ?)`, at(time.Hour))

	var out pendingBody
	app.Internal(apitest.InternalToken, "GET", "/internal/pending", nil, &out)
	if len(out.Pairs) != 0 || out.CallsToday != 0 {
		t.Fatalf("a topic nobody owns was sent to the reviewer: %+v", out)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE review_issued_at IS NOT NULL`); n != 0 {
		t.Fatalf("%d matches marked as issued, want 0", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM review_calls`); n != 0 {
		t.Fatalf("review_calls changed")
	}
}

func TestPendingStopsAtTheDailyCap(t *testing.T) {
	app := newApp(t, func(c *config.Config) { c.ReviewDailyCap = 2 })
	seed(app, 2)
	app.Exec(`INSERT INTO review_calls (day, calls) VALUES ('2026-11-30', 2)`)
	var out pendingBody
	app.Internal(apitest.InternalToken, "GET", "/internal/pending", nil, &out)
	if len(out.Pairs) != 0 || out.CallsToday != 2 || out.DailyCap != 2 {
		t.Fatalf("out = %+v", out)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE review_issued_at IS NOT NULL`); n != 0 {
		t.Errorf("%d pairs issued over the cap", n)
	}
}

func TestVerdicts(t *testing.T) {
	app := newApp(t, nil)
	seed(app, 6)
	// 1 and 2 issued now; 3 issued two hours ago (expired); 4 never issued; 5 issued now but already decided; 6 issued now
	app.Exec(`UPDATE matches SET review_issued_at = ? WHERE deal_id IN (1, 2, 5, 6)`, at(10*time.Minute))
	app.Exec(`UPDATE matches SET review_issued_at = ? WHERE deal_id = 3`, at(2*time.Hour))
	app.Exec(`UPDATE matches SET verdict = 'no' WHERE deal_id = 5`)

	var out verdictsBody
	status := app.Internal(apitest.InternalToken, "POST", "/internal/verdicts", map[string]any{"verdicts": []verdict{
		{1, 1, "yes"}, {2, 1, "no"}, {3, 1, "yes"}, {4, 1, "yes"}, {5, 1, "yes"},
		{6, 1, "maybe"}, {6, 1, "sure"}, {99, 1, "yes"}, {1, 99, "no"},
	}}, &out)
	if status != 200 {
		t.Fatalf("status %d", status)
	}
	if out.Applied != 2 || out.Ignored != 7 {
		t.Fatalf("out = %+v, want 2 applied and 7 ignored", out)
	}
	rows := map[int64][2]string{}
	r, err := app.Server().DB.Query(`SELECT deal_id, verdict, decided_by FROM matches`)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close() //nolint:errcheck // test
	for r.Next() {
		var id int64
		var v, by string
		if err := r.Scan(&id, &v, &by); err != nil {
			t.Fatal(err)
		}
		rows[id] = [2]string{v, by}
	}
	want := map[int64][2]string{
		1: {"yes", "claude"}, 2: {"no", "claude"}, 3: {"maybe", "rules"}, 4: {"maybe", "rules"}, 5: {"no", "rules"}, 6: {"maybe", "rules"},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("matches = %v, want %v", rows, want)
	}
}

func TestVerdictYesPushesForAnUrgentTopic(t *testing.T) {
	app := newApp(t, nil)
	seed(app, 2)
	app.Exec(`UPDATE matches SET review_issued_at = ?`, at(time.Minute))

	var out verdictsBody
	app.Internal(apitest.InternalToken, "POST", "/internal/verdicts", map[string]any{"verdicts": []verdict{{1, 1, "yes"}, {2, 1, "no"}}}, &out)
	pushes := app.Pushes().All()
	if len(pushes) != 1 || pushes[0].Title != "TV LG OLED 1 · R$ 5.000,00" {
		t.Fatalf("pushes = %+v", pushes)
	}
	if got := app.Pushes().Topics(); len(got) != 1 || got[0] != "topic-dono" {
		t.Errorf("push topics = %q, want the owner's", got)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE deal_id = 1 AND notified_at IS NOT NULL`); n != 1 {
		t.Error("the pushed match was not marked notified")
	}
}

func TestVerdictYesOnOldDealGoesToDigestOnly(t *testing.T) {
	app := newApp(t, nil)
	seed(app, 1)
	app.Exec(`UPDATE deals SET first_seen_at = ?`, at(48*time.Hour))
	app.Exec(`UPDATE matches SET review_issued_at = ?`, at(time.Minute))

	var out verdictsBody
	app.Internal(apitest.InternalToken, "POST", "/internal/verdicts", map[string]any{"verdicts": []verdict{{1, 1, "yes"}}}, &out)
	if out.Applied != 1 {
		t.Fatalf("out = %+v, want the verdict applied", out)
	}
	if pushes := app.Pushes().All(); len(pushes) != 0 {
		t.Errorf("pushes = %+v, want none: a deal first seen 48 h ago is outside the 24 h push window", pushes)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE verdict = 'yes' AND notified_at IS NULL AND digest_at IS NULL`); n != 1 {
		t.Error("the confirmed match must stay unnotified so the digest picks it up")
	}
}

func TestVerdictIssuanceBoundary(t *testing.T) {
	app := newApp(t, nil)
	seed(app, 2)
	app.Exec(`UPDATE matches SET review_issued_at = ? WHERE deal_id = 1`, at(59*time.Minute))
	app.Exec(`UPDATE matches SET review_issued_at = ? WHERE deal_id = 2`, at(61*time.Minute))
	var out verdictsBody
	app.Internal(apitest.InternalToken, "POST", "/internal/verdicts", map[string]any{"verdicts": []verdict{{1, 1, "no"}, {2, 1, "no"}}}, &out)
	if out.Applied != 1 || out.Ignored != 1 {
		t.Fatalf("out = %+v, want 1 applied (issued 59 min ago) and 1 ignored (issued 61 min ago)", out)
	}
	if got := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE deal_id = 1 AND decided_by = 'claude'`); got != 1 {
		t.Error("the verdict on the pair issued 59 minutes ago was not applied")
	}
	if got := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE deal_id = 2 AND decided_by = 'claude'`); got != 0 {
		t.Error("the verdict on the pair issued 61 minutes ago was applied")
	}
}

func TestPendingIssuesJustUnderTheDailyCap(t *testing.T) {
	app := newApp(t, nil)
	seed(app, 2)
	app.Exec(`INSERT INTO review_calls (day, calls) VALUES ('2026-11-30', 59)`)
	var out pendingBody
	app.Internal(apitest.InternalToken, "GET", "/internal/pending", nil, &out)
	if len(out.Pairs) != 2 || out.CallsToday != 59 || out.DailyCap != 60 {
		t.Fatalf("out = %+v, want both pairs at 59 of 60 calls", out)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE review_issued_at IS NOT NULL`); n != 2 {
		t.Errorf("%d pairs issued, want 2", n)
	}
}

func TestVerdictsTellTheOpenTabs(t *testing.T) {
	app := newApp(t, nil)
	ana := app.Register("Ana", "ana@example.com")
	stream := apitest.OpenStream(t, ana)
	seed(app, 1)
	app.Exec(`UPDATE matches SET review_issued_at = ?`, at(time.Minute))
	app.Internal(apitest.InternalToken, "POST", "/internal/verdicts", map[string]any{"verdicts": []verdict{{1, 1, "no"}}}, nil)
	select {
	case <-stream:
	case <-time.After(2 * time.Second):
		t.Fatal("a verdict did not tell the open tabs")
	}
}

func TestVerdictsRejectUnknownFieldsAndBadBodies(t *testing.T) {
	app := newApp(t, nil)
	seed(app, 1)
	app.Exec(`UPDATE matches SET review_issued_at = ?`, at(time.Minute))
	bad := []any{
		map[string]any{"verdicts": []map[string]any{{"deal_id": 1, "topic_id": 1, "verdict": "yes", "note": "free text"}}},
		map[string]any{"verdicts": []verdict{}, "extra": 1},
	}
	for i, body := range bad {
		if got := app.Internal(apitest.InternalToken, "POST", "/internal/verdicts", body, nil); got != 400 {
			t.Errorf("body %d: status %d, want 400", i, got)
		}
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE decided_by = 'claude'`); n != 0 {
		t.Errorf("a rejected body changed %d matches", n)
	}
}

func TestCallsCountTheLocalDay(t *testing.T) {
	app := newApp(t, nil)
	var out struct {
		CallsToday int `json:"calls_today"`
		DailyCap   int `json:"daily_cap"`
	}
	for want := 1; want <= 2; want++ {
		if got := app.Internal(apitest.InternalToken, "POST", "/internal/calls", map[string]any{}, &out); got != 200 {
			t.Fatalf("status %d", got)
		}
		if out.CallsToday != want || out.DailyCap != 60 {
			t.Fatalf("call %d: out = %+v", want, out)
		}
	}
	// 01:00 UTC on Dec 1 is still Nov 30 in São Paulo
	app.SetNow(func() time.Time { return time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC) })
	app.Internal(apitest.InternalToken, "POST", "/internal/calls", map[string]any{}, &out)
	if out.CallsToday != 3 {
		t.Fatalf("calls_today = %d, want 3 (same local day)", out.CallsToday)
	}
	app.SetNow(func() time.Time { return time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC) })
	app.Internal(apitest.InternalToken, "POST", "/internal/calls", map[string]any{}, &out)
	if out.CallsToday != 1 {
		t.Fatalf("calls_today = %d, want 1 on the new local day", out.CallsToday)
	}
	if got := app.Internal(apitest.InternalToken, "POST", "/internal/calls", map[string]any{"x": 1}, nil); got != 400 {
		t.Errorf("unknown field: status %d, want 400", got)
	}
}

// pauseOf returns the stored pause: until and at, empty when not paused.
func pauseOf(t *testing.T, app *apitest.App) (until, at string, paused bool) {
	t.Helper()
	rows, err := app.Server().DB.Query(`SELECT key, value FROM settings WHERE key IN ('review_paused_until', 'review_paused_at')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close() //nolint:errcheck // test
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		paused = true
		if k == "review_paused_until" {
			until = v
		} else {
			at = v
		}
	}
	return until, at, paused
}

func TestPausedIsRecordedAndClearedByVerdicts(t *testing.T) {
	tests := []struct {
		name       string
		give       map[string]any
		wantStatus int
		wantUntil  string
	}{
		{name: "with the reset time", give: map[string]any{"resumes_at": "2026-11-30T21:40:00Z"}, wantStatus: 204, wantUntil: "2026-11-30T21:40:00Z"},
		{name: "reset time unknown", give: map[string]any{"resumes_at": nil}, wantStatus: 204, wantUntil: ""},
		{name: "not a timestamp", give: map[string]any{"resumes_at": "6:40pm"}, wantStatus: 400},
		{name: "free text is refused", give: map[string]any{"resumes_at": nil, "message": "limit"}, wantStatus: 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := newApp(t, nil)
			if got := app.Internal(apitest.InternalToken, "POST", "/internal/paused", tt.give, nil); got != tt.wantStatus {
				t.Fatalf("status %d, want %d", got, tt.wantStatus)
			}
			until, at, paused := pauseOf(t, app)
			if tt.wantStatus != 204 {
				if paused {
					t.Error("a refused request stored a pause")
				}
				return
			}
			if !paused || until != tt.wantUntil || at != httpx.Stamp(now) {
				t.Fatalf("pause = %q at %q (%v), want %q at %q", until, at, paused, tt.wantUntil, httpx.Stamp(now))
			}
			app.Internal(apitest.InternalToken, "POST", "/internal/verdicts", map[string]any{"verdicts": []verdict{}}, nil)
			if _, _, paused := pauseOf(t, app); paused {
				t.Error("verdicts from a working pass did not clear the pause")
			}
		})
	}
}

func TestPausedNeedsTheToken(t *testing.T) {
	app := newApp(t, nil)
	if got := app.Internal("wrong-token-wrong-token-wrong-token", "POST", "/internal/paused", map[string]any{"resumes_at": nil}, nil); got != 401 {
		t.Errorf("status %d, want 401", got)
	}
}
