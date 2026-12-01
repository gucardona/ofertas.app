package api_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"ofertas/internal/api/apitest"
	"ofertas/internal/api/httpx"
)

// ownerNow is the frozen clock of the ownership tests.
var ownerNow = time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)

// ownedApp is an app with two accounts and data for both: Ana (the first account) owns topics 1 and 2, Bia (the
// second) owns topic 3.
//
//	topic 1 (Ana): deal 1 yes, deal 2 maybe, deal 3 yes but hidden, deal 4 no by hand
//	topic 2 (Ana): deal 1 yes
//	topic 3 (Bia): deal 1 yes, deal 2 maybe
type ownedApp struct {
	app      *apitest.App
	ana, bia *apitest.Client
}

// newOwnedApp starts an app with the data of ownedApp.
func newOwnedApp(t *testing.T) ownedApp {
	t.Helper()
	app := apitest.New(t)
	app.SetNow(func() time.Time { return ownerNow })
	ana := app.Register("Ana", "ana@example.com")
	bia := app.SecondUser()
	at := func(ago time.Duration) string { return httpx.Stamp(ownerNow.Add(-ago)) }
	app.Exec(`UPDATE users SET push_topic = 'ana-secret-push-code', digest_to = 'ana@outro.example', digest_hour = 7 WHERE id = ?`, ana.User.ID)
	app.Exec(`INSERT INTO topics (id, name, user_id) VALUES (1, 'TV LG C6', ?), (2, 'Geladeira', ?), (3, 'Notebook', ?)`,
		ana.User.ID, ana.User.ID, bia.User.ID)
	app.Exec(`INSERT INTO topic_terms (topic_id, kind, term) VALUES (1, 'all', 'c6'), (2, 'all', 'geladeira'), (3, 'all', 'notebook')`)
	app.Exec(`INSERT INTO deals (id, product_key, title, store, url, price_cents, first_seen_at) VALUES
		(1, 'a', 'TV LG C6 55', 'Amazon', 'https://a.example/1', 500000, ?),
		(2, 'b', 'TV LG C6 65', 'KaBuM', 'https://a.example/2', 600000, ?),
		(3, 'c', 'TV LG C6 77', 'Magalu', 'https://a.example/3', 900000, ?),
		(4, 'd', 'TV LG C6 83', 'Amazon', 'https://a.example/4', 990000, ?)`,
		at(4*time.Hour), at(3*time.Hour), at(2*time.Hour), at(time.Hour))
	app.Exec(`INSERT INTO matches (deal_id, topic_id, verdict, decided_by, hidden_at, manual_at) VALUES
		(1, 1, 'yes', 'rules', NULL, NULL), (2, 1, 'maybe', 'rules', NULL, NULL), (3, 1, 'yes', 'rules', ?, NULL),
		(4, 1, 'no', 'rules', NULL, ?), (1, 2, 'yes', 'rules', NULL, NULL),
		(1, 3, 'yes', 'rules', NULL, NULL), (2, 3, 'maybe', 'rules', NULL, NULL)`, at(time.Minute), at(time.Minute))
	return ownedApp{app: app, ana: ana, bia: bia}
}

// snapshot dumps every row the account userID owns: its users row, its topics, their terms and their matches.
func snapshot(t *testing.T, app *apitest.App, userID int64) string {
	t.Helper()
	var b strings.Builder
	for _, q := range []string{
		`SELECT * FROM users WHERE id = ?`,
		`SELECT * FROM topics WHERE user_id = ? ORDER BY id`,
		`SELECT * FROM topic_terms WHERE topic_id IN (SELECT id FROM topics WHERE user_id = ?) ORDER BY topic_id, kind, term`,
		`SELECT * FROM matches WHERE topic_id IN (SELECT id FROM topics WHERE user_id = ?) ORDER BY deal_id, topic_id`,
	} {
		rows, err := app.Server().DB.Query(q, userID)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&b, "%q\n", vals)
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

// dealsBody is the part of GET /api/deals the ownership tests read.
type dealsBody struct {
	Deals []struct {
		ID    int64 `json:"id"`
		Topic struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"topic"`
	} `json:"deals"`
	ReviewCount int `json:"review_count"`
}

// TestSecondUserCannotReachTheFirstUsersData runs, as the second account, every route that takes or returns a topic,
// a match or a person's settings, aimed at the first account's ids. Each one gets 404 or sees only its own rows,
// and the first account's rows are unchanged afterwards. The same request by the owner then works, which shows the
// ids were right.
func TestSecondUserCannotReachTheFirstUsersData(t *testing.T) {
	t.Parallel()
	topicBody := map[string]any{"name": "Trocado", "all": []string{"trocado"}}
	tests := []struct {
		name         string
		method, path string
		body         any
		// want is the second account's status; owner is the first account's status for the same request
		// (0 skips it, for reads and for routes that only ever touch the caller's own rows).
		want, owner int
		// check reads the second account's response body.
		check func(t *testing.T, o ownedApp, raw []byte)
	}{
		{name: "list topics", method: "GET", path: "/api/topics", want: 200,
			check: func(t *testing.T, _ ownedApp, raw []byte) {
				var got struct {
					Topics []struct {
						ID int64 `json:"id"`
					} `json:"topics"`
				}
				decode(t, raw, &got)
				if len(got.Topics) != 1 || got.Topics[0].ID != 3 {
					t.Errorf("topics = %+v, want only topic 3", got.Topics)
				}
			}},
		{name: "create topic", method: "POST", path: "/api/topics", body: topicBody, want: 201,
			check: func(t *testing.T, o ownedApp, raw []byte) {
				var got struct {
					ID int64 `json:"id"`
				}
				decode(t, raw, &got)
				if n := apitest.CountRows(t, o.app, fmt.Sprintf(`SELECT COUNT(*) FROM topics WHERE id = %d AND user_id = %d`, got.ID, o.bia.User.ID)); n != 1 {
					t.Errorf("the new topic %d is not owned by its creator", got.ID)
				}
				var anas struct {
					Topics []struct {
						ID int64 `json:"id"`
					} `json:"topics"`
				}
				o.ana.Do("GET", "/api/topics", nil, 200, &anas)
				for _, tp := range anas.Topics {
					if tp.ID == got.ID {
						t.Errorf("the first account sees the second account's new topic %d", got.ID)
					}
				}
			}},
		{name: "update topic", method: "PUT", path: "/api/topics/1", body: topicBody, want: 404, owner: 200},
		{name: "delete topic", method: "DELETE", path: "/api/topics/1", want: 404, owner: 204},
		{name: "list deals", method: "GET", path: "/api/deals", want: 200, check: onlyTopic3(1)},
		{name: "list hidden deals", method: "GET", path: "/api/deals?hidden=1", want: 200, check: onlyTopic3(1)},
		{name: "list review", method: "GET", path: "/api/deals?status=review", want: 200, check: onlyTopic3(1)},
		{name: "deals of another's topic", method: "GET", path: "/api/deals?topic=1", want: 200, check: onlyTopic3(0)},
		{name: "review of another's topic", method: "GET", path: "/api/deals?topic=1&status=review", want: 200, check: onlyTopic3(0)},
		{name: "hidden deals of another's topic", method: "GET", path: "/api/deals?topic=1&hidden=1", want: 200, check: onlyTopic3(0)},
		{name: "hide", method: "POST", path: "/api/matches/hide", body: map[string]int64{"deal_id": 1, "topic_id": 1}, want: 404, owner: 204},
		{name: "unhide", method: "POST", path: "/api/matches/unhide", body: map[string]int64{"deal_id": 3, "topic_id": 1}, want: 404, owner: 204},
		{name: "decide", method: "POST", path: "/api/matches/decide", body: map[string]any{"deal_id": 2, "topic_id": 1, "verdict": "yes"}, want: 404, owner: 204},
		{name: "undecide", method: "POST", path: "/api/matches/undecide", body: map[string]int64{"deal_id": 4, "topic_id": 1}, want: 404, owner: 204},
		{name: "review state", method: "GET", path: "/api/review", want: 200},
		{name: "get settings", method: "GET", path: "/api/settings", want: 200,
			check: func(t *testing.T, _ ownedApp, raw []byte) {
				var got struct {
					PushTopic    *string `json:"push_topic"`
					DigestTo     string  `json:"digest_to"`
					DigestHour   int     `json:"digest_hour"`
					AccountEmail string  `json:"account_email"`
				}
				if err := json.Unmarshal(raw, &got); err != nil {
					t.Fatal(err)
				}
				if got.PushTopic == nil || *got.PushTopic == "ana-secret-push-code" {
					t.Errorf("push_topic = %v, want the second account's own code", got.PushTopic)
				}
				if got.DigestTo != "" || got.DigestHour != 20 || got.AccountEmail != "segunda@example.com" {
					t.Errorf("settings show another account's data: digest_to %q, hour %d, e-mail %q", got.DigestTo, got.DigestHour, got.AccountEmail)
				}
			}},
		{name: "put settings", method: "PUT", path: "/api/settings", body: map[string]any{"digest_enabled": false, "digest_hour": 9, "digest_to": "bia@outro.example"}, want: 200},
		{name: "rotate push code", method: "POST", path: "/api/settings/push-topic/rotate", want: 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			o := newOwnedApp(t)
			before := snapshot(t, o.app, o.ana.User.ID)
			var raw jsonRaw
			if got := o.bia.DoRaw(tt.method, tt.path, tt.body, &raw); got != tt.want {
				t.Fatalf("second account: %s %s = %d, want %d; body: %s", tt.method, tt.path, got, tt.want, raw)
			}
			if tt.check != nil {
				tt.check(t, o, raw)
			}
			if after := snapshot(t, o.app, o.ana.User.ID); after != before {
				t.Errorf("the first account's rows changed:\nbefore:\n%s\nafter:\n%s", before, after)
			}
			if tt.owner != 0 {
				if got := o.ana.Status(tt.method, tt.path, tt.body); got != tt.owner {
					t.Errorf("first account: %s %s = %d, want %d", tt.method, tt.path, got, tt.owner)
				}
			}
		})
	}
}

// jsonRaw keeps a response body as it came.
type jsonRaw []byte

// UnmarshalJSON keeps b.
func (j *jsonRaw) UnmarshalJSON(b []byte) error { *j = append((*j)[:0], b...); return nil }

// decode unmarshals raw into out or fails the test.
func decode(t *testing.T, raw []byte, out any) {
	t.Helper()
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
}

// onlyTopic3 checks a deal list holds only matches of topic 3 (the second account's), and that its review_count
// is wantReview.
func onlyTopic3(wantReview int) func(t *testing.T, o ownedApp, raw []byte) {
	return func(t *testing.T, _ ownedApp, raw []byte) {
		var got dealsBody
		decode(t, raw, &got)
		for _, d := range got.Deals {
			if d.Topic.ID != 3 {
				t.Errorf("the list shows deal %d of topic %d (%s), which is not the caller's", d.ID, d.Topic.ID, d.Topic.Name)
			}
		}
		if got.ReviewCount != wantReview {
			t.Errorf("review_count = %d, want %d", got.ReviewCount, wantReview)
		}
	}
}
