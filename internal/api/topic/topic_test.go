package topic_test

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	"ofertas/internal/api/apitest"
	"ofertas/internal/api/httpx"
)

// now is the frozen clock of the tests.
var now = time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)

// topicBody is a topic as the API returns it.
type topicBody struct {
	ID            int64    `json:"id"`
	Name          string   `json:"name"`
	Path          string   `json:"path"`
	MaxPriceCents *int64   `json:"max_price_cents"`
	MinPriceCents *int64   `json:"min_price_cents"`
	Urgent        bool     `json:"urgent"`
	Paused        bool     `json:"paused"`
	All           []string `json:"all"`
	Any           []string `json:"any"`
	None          []string `json:"none"`
}

// errorBody is the error format of every API failure.
type errorBody struct {
	Error struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Fields  map[string]string `json:"fields"`
	} `json:"error"`
}

func newApp(t *testing.T) (*apitest.App, *apitest.Client) {
	t.Helper()
	app := apitest.New(t)
	app.SetNow(func() time.Time { return now })
	return app, app.Register("Ana", "ana@example.com")
}

// price returns a pointer to n.
func price(n int64) *int64 { return &n }

func TestCreateListUpdateDelete(t *testing.T) {
	app, ana := newApp(t)
	stream := apitest.OpenStream(t, ana)

	var created topicBody
	ana.Do("POST", "/api/topics", map[string]any{
		"name": "  TV LG C6 ", "path": "Eletrônicos › TVs", "max_price_cents": 600000, "min_price_cents": 300000, "urgent": true,
		"all": []string{"oled", " c6 ", "OLED", ""}, "any": []string{"55", "65"}, "none": []string{"nanocell"},
	}, 201, &created)
	if created.ID == 0 || created.Name != "TV LG C6" || created.Path != "Eletrônicos › TVs" || created.MaxPriceCents == nil ||
		*created.MaxPriceCents != 600000 || created.MinPriceCents == nil || *created.MinPriceCents != 300000 || !created.Urgent || created.Paused {
		t.Fatalf("created = %+v", created)
	}
	if want := []string{"c6", "oled"}; !reflect.DeepEqual(created.All, want) {
		t.Errorf("all = %v, want %v (trimmed, deduplicated, sorted)", created.All, want)
	}
	select {
	case <-stream:
	case <-time.After(2 * time.Second):
		t.Fatal("creating did not tell the open tabs")
	}

	var list struct {
		Topics []topicBody `json:"topics"`
	}
	ana.Do("GET", "/api/topics", nil, 200, &list)
	if len(list.Topics) != 1 || !reflect.DeepEqual(list.Topics[0], created) {
		t.Fatalf("list = %+v", list.Topics)
	}

	var updated topicBody
	ana.Do("PUT", "/api/topics/"+itoa(created.ID), map[string]any{
		"name": "TV LG", "paused": true, "any": []string{"c6"},
	}, 200, &updated)
	if updated.Name != "TV LG" || !updated.Paused || updated.Urgent || updated.MaxPriceCents != nil || updated.MinPriceCents != nil ||
		len(updated.All) != 0 || !reflect.DeepEqual(updated.Any, []string{"c6"}) || len(updated.None) != 0 {
		t.Fatalf("updated = %+v (the update replaces every field)", updated)
	}

	ana.Do("DELETE", "/api/topics/"+itoa(created.ID), nil, 204, nil)
	ana.Do("GET", "/api/topics", nil, 200, &list)
	if len(list.Topics) != 0 {
		t.Fatalf("after delete: %+v", list.Topics)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM topic_terms`); n != 0 {
		t.Fatalf("%d terms left after the delete", n)
	}
}

func TestEmptyListIsAnEmptyArray(t *testing.T) {
	_, ana := newApp(t)
	var raw map[string]any
	ana.Do("GET", "/api/topics", nil, 200, &raw)
	if list, ok := raw["topics"].([]any); !ok || len(list) != 0 {
		t.Fatalf("topics = %#v, want []", raw["topics"])
	}
}

func TestValidation(t *testing.T) {
	long := make([]byte, 81)
	for i := range long {
		long[i] = 'a'
	}
	tests := []struct {
		name  string
		body  map[string]any
		field string
		want  string
	}{
		{"no name", map[string]any{"name": " ", "all": []string{"tv"}}, "name", "Dê um nome ao tópico."},
		{"long name", map[string]any{"name": string(long), "all": []string{"tv"}}, "name", "Use até 80 caracteres no nome."},
		{"zero price", map[string]any{"name": "TV", "max_price_cents": 0, "all": []string{"tv"}}, "max_price_cents", "Use um preço maior que zero."},
		{"negative price", map[string]any{"name": "TV", "max_price_cents": -5, "all": []string{"tv"}}, "max_price_cents", "Use um preço maior que zero."},
		{"zero minimum", map[string]any{"name": "TV", "min_price_cents": 0, "all": []string{"tv"}}, "min_price_cents", "Use um preço maior que zero."},
		{"negative minimum", map[string]any{"name": "TV", "min_price_cents": -5, "all": []string{"tv"}}, "min_price_cents", "Use um preço maior que zero."},
		{"minimum above the maximum", map[string]any{"name": "TV", "min_price_cents": 500001, "max_price_cents": 500000, "all": []string{"tv"}}, "min_price_cents", "O preço mínimo não pode ser maior que o máximo."},
		{"no terms", map[string]any{"name": "TV", "none": []string{"x"}}, "all", "Informe ao menos um termo em “Deve conter”."},
		{"long term", map[string]any{"name": "TV", "all": []string{string(long)}}, "all", "Use até 60 caracteres em cada termo."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ana := newApp(t)
			var out errorBody
			if got := ana.DoRaw("POST", "/api/topics", tt.body, &out); got != 400 {
				t.Fatalf("status %d, want 400", got)
			}
			if out.Error.Code != "validation" || out.Error.Fields[tt.field] != tt.want {
				t.Fatalf("error = %+v, want %s: %q", out.Error, tt.field, tt.want)
			}
		})
	}
}

func TestUnknownFieldAndMissingTopic(t *testing.T) {
	_, ana := newApp(t)
	if got := ana.Status("POST", "/api/topics", map[string]any{"name": "TV", "all": []string{"tv"}, "color": "red"}); got != 400 {
		t.Errorf("unknown field: status %d, want 400", got)
	}
	if got := ana.Status("PUT", "/api/topics/999", map[string]any{"name": "TV", "all": []string{"tv"}}); got != 404 {
		t.Errorf("update missing: status %d, want 404", got)
	}
	if got := ana.Status("DELETE", "/api/topics/999", nil); got != 404 {
		t.Errorf("delete missing: status %d, want 404", got)
	}
	if got := ana.Status("DELETE", "/api/topics/abc", nil); got != 404 {
		t.Errorf("delete bad id: status %d, want 404", got)
	}
}

func TestNeedsLogin(t *testing.T) {
	app := apitest.New(t)
	anon := app.Anon()
	for _, r := range [][2]string{{"GET", "/api/topics"}, {"POST", "/api/topics"}, {"PUT", "/api/topics/1"}, {"DELETE", "/api/topics/1"}} {
		if got := anon.Status(r[0], r[1], nil); got != 401 {
			t.Errorf("%s %s: status %d, want 401", r[0], r[1], got)
		}
	}
}

func TestSaveRematchesRecentDeals(t *testing.T) {
	app, ana := newApp(t)
	at := func(ago time.Duration) string { return httpx.Stamp(now.Add(-ago)) }
	app.Exec(`INSERT INTO deals (id, product_key, title, store, url, price_cents, first_seen_at) VALUES
		(1, 'a', 'TV LG OLED C6 55', 'Amazon', 'https://a.example/1', 500000, ?),
		(2, 'b', 'TV LG OLED C6 65', 'Amazon', 'https://a.example/2', 900000, ?),
		(3, 'c', 'TV LG OLED C6 77', 'Amazon', 'https://a.example/3', 400000, ?)`,
		at(time.Hour), at(time.Hour), at(30*24*time.Hour))
	app.Exec(`INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at) SELECT id, 1, 'p' || id, 'u', 'x' FROM deals`) // posted by a source Ana follows

	var created topicBody
	ana.Do("POST", "/api/topics", map[string]any{"name": "TV", "max_price_cents": 600000, "urgent": true, "all": []string{"oled", "c6"}}, 201, &created)
	ana.Do("PUT", "/api/topics/"+itoa(created.ID), map[string]any{"name": "TV", "max_price_cents": 600000, "urgent": true, "all": []string{"oled", "c6"}}, 200, nil)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE topic_id = `+itoa(created.ID)+` AND verdict = 'yes'`); n != 1 {
		t.Fatalf("%d yes matches after create, want 1 (deal 1 only: deal 2 is over the price, deal 3 is too old)", n)
	}
	if got := len(app.Pushes().All()); got != 1 {
		t.Errorf("%d pushes after creating an urgent topic, want 1 (the deal that already matched)", got)
	}

	ana.Do("PUT", "/api/topics/"+itoa(created.ID), map[string]any{"name": "TV", "max_price_cents": 1000000, "urgent": true, "all": []string{"oled", "c6"}}, 200, nil)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE verdict = 'yes'`); n != 2 {
		t.Fatalf("%d yes matches after raising the ceiling, want 2", n)
	}
	if got := len(app.Pushes().All()); got != 2 {
		t.Errorf("%d pushes after the edit, want 2 (deal 2 now matches; deal 1 is not pushed again)", got)
	}
}

func TestSaveResetsClaudeVerdicts(t *testing.T) {
	app, ana := newApp(t)
	app.Exec(`INSERT INTO deals (id, product_key, title, store, url, price_cents, first_seen_at) VALUES
		(1, 'a', 'TV LG OLED C6 55', 'Amazon', 'https://a.example/1', NULL, ?)`, httpx.Stamp(now.Add(-time.Hour)))
	app.Exec(`INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at) SELECT id, 1, 'p' || id, 'u', 'x' FROM deals`) // posted by a source Ana follows
	var created topicBody
	body := map[string]any{"name": "TV", "max_price_cents": 600000, "urgent": true, "all": []string{"oled", "c6"}}
	ana.Do("POST", "/api/topics", body, 201, &created)
	if v := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE verdict = 'maybe' AND decided_by = 'rules'`); v != 1 {
		t.Fatalf("%d rules maybe matches after create, want 1", v)
	}
	app.Exec(`UPDATE matches SET verdict = 'yes', decided_by = 'claude', review_issued_at = ?`, httpx.Stamp(now.Add(-time.Minute)))

	body["max_price_cents"] = 500000
	ana.Do("PUT", "/api/topics/"+itoa(created.ID), body, 200, nil)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE decided_by = 'claude'`); n != 0 {
		t.Errorf("%d matches still decided by claude after the topic was saved", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE review_issued_at IS NOT NULL`); n != 0 {
		t.Errorf("%d matches still carry an issue time", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE verdict = 'maybe' AND decided_by = 'rules'`); n != 1 {
		t.Errorf("the rules verdict was not recomputed: %d maybe matches", n)
	}
}

func TestDeleteTopicCascadesMatches(t *testing.T) {
	app, ana := newApp(t)
	app.Exec(`INSERT INTO deals (id, product_key, title, store, url, price_cents, first_seen_at) VALUES
		(1, 'a', 'TV LG OLED C6 55', 'Amazon', 'https://a.example/1', 500000, ?)`, httpx.Stamp(now.Add(-time.Hour)))
	app.Exec(`INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at) SELECT id, 1, 'p' || id, 'u', 'x' FROM deals`) // posted by a source Ana follows
	var one, two topicBody
	ana.Do("POST", "/api/topics", map[string]any{"name": "TV", "all": []string{"oled"}}, 201, &one)
	ana.Do("POST", "/api/topics", map[string]any{"name": "LG", "all": []string{"lg"}}, 201, &two)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches`); n != 2 {
		t.Fatalf("%d matches before the delete, want 2", n)
	}
	ana.Do("DELETE", "/api/topics/"+itoa(one.ID), nil, 204, nil)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE topic_id = `+itoa(one.ID)); n != 0 {
		t.Errorf("%d matches of the deleted topic remain", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE topic_id = `+itoa(two.ID)); n != 1 {
		t.Errorf("%d matches of the other topic remain, want 1", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM deals`); n != 1 {
		t.Errorf("deals = %d, want the deal kept", n)
	}
}

// itoa formats n for a URL.
func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestSaveClearsManualDecisions(t *testing.T) {
	app, ana := newApp(t)
	var created topicBody
	ana.Do("POST", "/api/topics", map[string]any{"name": "TV", "all": []string{"oled"}}, 201, &created)
	app.Exec(`INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES (1, 'a', 'Monitor', 'https://a.example/1', ?)`, httpx.Stamp(now))
	app.Exec(`INSERT INTO matches (deal_id, topic_id, verdict, decided_by, manual_at, created_at) VALUES (1, ?, 'no', 'rules', ?, ?)`,
		created.ID, httpx.Stamp(now), httpx.Stamp(now))

	ana.Do("PUT", "/api/topics/"+itoa(created.ID), map[string]any{"name": "TV", "all": []string{"oled", "lg"}}, 200, nil)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE manual_at IS NOT NULL`); n != 0 {
		t.Errorf("%d manual decisions kept after the topic changed, want 0", n)
	}
}

func TestAPersonHasAtMostThirtyTopics(t *testing.T) {
	app, ana := newApp(t)
	bia := app.SecondUser()
	app.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 30)
		INSERT INTO topics (name, user_id) SELECT 'tópico ' || i, ? FROM n`, ana.User.ID)

	var out errorBody
	if got := ana.DoRaw("POST", "/api/topics", map[string]any{"name": "Um a mais", "all": []string{"x"}}, &out); got != 409 {
		t.Fatalf("31st topic: status %d, want 409", got)
	}
	if out.Error.Message != "Você já tem 30 tópicos. Apague um para criar outro." {
		t.Errorf("message = %q", out.Error.Message)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM topics WHERE user_id = `+strconv.FormatInt(ana.User.ID, 10)); n != 30 {
		t.Fatalf("%d topics, want 30", n)
	}
	// another person's topics do not count, and deleting one makes room
	bia.Do("POST", "/api/topics", map[string]any{"name": "Da Bia", "all": []string{"x"}}, 201, nil)
	ana.Do("DELETE", "/api/topics/1", nil, 204, nil)
	ana.Do("POST", "/api/topics", map[string]any{"name": "Agora cabe", "all": []string{"x"}}, 201, nil)
}

func TestMinimumPrice(t *testing.T) {
	_, ana := newApp(t)
	tests := []struct {
		name string
		min  any
		max  any
		want *int64
	}{
		{"minimum only", 200000, nil, price(200000)},
		{"minimum equal to the maximum", 500000, 500000, price(500000)},
		{"a window", 200000, 500000, price(200000)},
		{"no minimum", nil, 500000, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := map[string]any{"name": "PS5", "min_price_cents": tt.min, "max_price_cents": tt.max, "all": []string{"ps5"}}
			var created, updated topicBody
			ana.Do("POST", "/api/topics", body, 201, &created)
			if !reflect.DeepEqual(created.MinPriceCents, tt.want) {
				t.Errorf("created minimum = %v, want %v", created.MinPriceCents, tt.want)
			}
			ana.Do("PUT", "/api/topics/"+itoa(created.ID), body, 200, &updated)
			if !reflect.DeepEqual(updated.MinPriceCents, tt.want) {
				t.Errorf("updated minimum = %v, want %v", updated.MinPriceCents, tt.want)
			}
		})
	}
}

// TestMinimumPriceRematches checks that saving a topic with a minimum turns off the matches of deals below it, and
// that another person's topic with the same terms is not touched.
func TestMinimumPriceRematches(t *testing.T) {
	app, ana := newApp(t)
	bia := app.Register("Bia", "bia@example.com")
	app.Exec(`INSERT INTO deals (id, product_key, title, store, url, price_cents, first_seen_at) VALUES
		(1, 'a', 'Console PS5', 'Amazon', 'https://a.example/1', 400000, ?),
		(2, 'b', 'Ghost of Ytei PS5', 'Amazon', 'https://a.example/2', 25000, ?)`,
		httpx.Stamp(now.Add(-time.Hour)), httpx.Stamp(now.Add(-time.Hour)))
	app.Exec(`INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at) SELECT id, 1, 'p' || id, 'u', 'x' FROM deals`)

	var mine, theirs topicBody
	ana.Do("POST", "/api/topics", map[string]any{"name": "PS5", "all": []string{"ps5"}}, 201, &mine)
	bia.Do("POST", "/api/topics", map[string]any{"name": "PS5", "all": []string{"ps5"}}, 201, &theirs)
	count := func(id int64) int {
		return apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE verdict = 'yes' AND topic_id = `+itoa(id))
	}
	if count(mine.ID) != 2 || count(theirs.ID) != 2 {
		t.Fatalf("matches before the minimum: %d and %d, want 2 and 2", count(mine.ID), count(theirs.ID))
	}

	ana.Do("PUT", "/api/topics/"+itoa(mine.ID), map[string]any{"name": "PS5", "min_price_cents": 200000, "all": []string{"ps5"}}, 200, nil)
	if n := count(mine.ID); n != 1 {
		t.Errorf("%d yes matches after the minimum, want 1 (the console)", n)
	}
	if n := count(theirs.ID); n != 2 {
		t.Errorf("%d yes matches for the other person, want 2", n)
	}
}
