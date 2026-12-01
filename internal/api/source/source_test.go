package source_test

import (
	"strconv"
	"testing"
	"time"

	"ofertas/internal/api/apitest"
	"ofertas/internal/api/httpx"
)

// now is the frozen clock of the tests.
var now = time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)

// sourceBody is a source as the API returns it.
type sourceBody struct {
	ID           int64   `json:"id"`
	Kind         string  `json:"kind"`
	Name         string  `json:"name"`
	Handle       string  `json:"handle"`
	Enabled      bool    `json:"enabled"`
	LastFetchAt  *string `json:"last_fetch_at"`
	LastError    string  `json:"last_error"`
	Deals30d     int     `json:"deals_30d"`
	Exclusive30d int     `json:"exclusive_30d"`
}

// listBody is the body of GET /api/sources.
type listBody struct {
	Sources []sourceBody `json:"sources"`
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

func TestListWithThirtyDayCounts(t *testing.T) {
	app, ana := newApp(t)
	at := func(ago time.Duration) string { return httpx.Stamp(now.Add(-ago)) }
	app.Exec(`INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES
		(1, 'a', 'one', 'https://a.example/1', ?), (2, 'b', 'two', 'https://a.example/2', ?), (3, 'c', 'old', 'https://a.example/3', ?)`,
		at(time.Hour), at(time.Hour), at(40*24*time.Hour))
	// deal 1 was posted by sources 1 and 2, deal 2 only by source 1, deal 3 only by source 1 but 40 days ago
	app.Exec(`INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at, seen_at) VALUES
		(1, 1, 'p1', 'u', ?, ?), (1, 2, 'p2', 'u', ?, ?), (2, 1, 'p3', 'u', ?, ?), (3, 1, 'p4', 'u', ?, ?)`,
		at(time.Hour), at(time.Hour), at(time.Hour), at(time.Hour), at(time.Hour), at(time.Hour),
		at(40*24*time.Hour), at(40*24*time.Hour))
	app.Exec(`UPDATE sources SET last_fetch_at = ?, last_error = 'status 500' WHERE id = 2`, at(time.Minute))

	var out listBody
	ana.Do("GET", "/api/sources", nil, 200, &out)
	if len(out.Sources) != 5 {
		t.Fatalf("%d sources, want the 5 seeded", len(out.Sources))
	}
	first, second, last := out.Sources[0], out.Sources[1], out.Sources[4]
	if first.Kind != "telegram" || first.Handle != "vrlofertas" || !first.Enabled || first.LastFetchAt != nil {
		t.Errorf("first = %+v", first)
	}
	if first.Deals30d != 2 || first.Exclusive30d != 1 {
		t.Errorf("source 1: deals_30d=%d exclusive_30d=%d, want 2 and 1", first.Deals30d, first.Exclusive30d)
	}
	if second.Deals30d != 1 || second.Exclusive30d != 0 || second.LastError != "status 500" || second.LastFetchAt == nil {
		t.Errorf("second = %+v", second)
	}
	if last.Kind != "promobit" || last.Deals30d != 0 {
		t.Errorf("last = %+v", last)
	}
}

func TestAddChannel(t *testing.T) {
	app, ana := newApp(t)
	app.AddChannel("achadinhos_br")
	stream := apitest.OpenStream(t, ana)

	var out sourceBody
	ana.Do("POST", "/api/sources", map[string]string{"handle": "  @Achadinhos_BR "}, 201, &out)
	if out.Kind != "telegram" || out.Handle != "achadinhos_br" || out.Name != "@achadinhos_br" || !out.Enabled {
		t.Fatalf("added = %+v", out)
	}
	select {
	case <-stream:
	case <-time.After(2 * time.Second):
		t.Fatal("adding did not tell the open tabs")
	}
	var list listBody
	ana.Do("GET", "/api/sources", nil, 200, &list)
	if len(list.Sources) != 6 {
		t.Fatalf("%d sources, want 6", len(list.Sources))
	}

	var dup errorBody
	if got := ana.DoRaw("POST", "/api/sources", map[string]string{"handle": "https://t.me/achadinhos_br"}, &dup); got != 409 {
		t.Fatalf("duplicate: status %d, want 409", got)
	}
	if dup.Error.Message != "Esse canal já está na lista." {
		t.Errorf("duplicate message = %q", dup.Error.Message)
	}
}

func TestAddChannelErrors(t *testing.T) {
	tests := []struct {
		name   string
		handle string
		want   string
	}{
		{"too short", "abc", "Use só letras, números e _ (de 5 a 32 caracteres)."},
		{"bad characters", "canal-com-hifen", "Use só letras, números e _ (de 5 a 32 caracteres)."},
		{"empty", "", "Use só letras, números e _ (de 5 a 32 caracteres)."},
		{"not found", "canalquenaoexiste", "Canal não encontrado ou sem prévia pública."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, ana := newApp(t)
			var out errorBody
			if got := ana.DoRaw("POST", "/api/sources", map[string]string{"handle": tt.handle}, &out); got != 400 {
				t.Fatalf("status %d, want 400", got)
			}
			if out.Error.Fields["handle"] != tt.want {
				t.Fatalf("error = %+v, want handle: %q", out.Error, tt.want)
			}
			if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sources`); n != 5 {
				t.Fatalf("%d sources, want the 5 seeded", n)
			}
		})
	}
}

func TestTurnOffAndOn(t *testing.T) {
	_, ana := newApp(t)
	var out sourceBody
	ana.Do("PUT", "/api/sources/5", map[string]bool{"enabled": false}, 200, &out)
	if out.Handle != "promobit" || out.Enabled {
		t.Fatalf("after off: %+v", out)
	}
	ana.Do("PUT", "/api/sources/5", map[string]bool{"enabled": true}, 200, &out)
	if !out.Enabled {
		t.Fatalf("after on: %+v", out)
	}
	if got := ana.Status("PUT", "/api/sources/5", map[string]any{}); got != 400 {
		t.Errorf("missing enabled: status %d, want 400", got)
	}
	if got := ana.Status("PUT", "/api/sources/99", map[string]bool{"enabled": true}); got != 404 {
		t.Errorf("unknown source: status %d, want 404", got)
	}
}

func TestDelete(t *testing.T) {
	app, ana := newApp(t)
	app.Exec(`INSERT INTO deals (id, product_key, title, url) VALUES (1, 'a', 'one', 'https://a.example/1')`)
	app.Exec(`INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at) VALUES (1, 1, 'p1', 'u', 'x')`)

	ana.Do("DELETE", "/api/sources/1", nil, 204, nil)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sources WHERE id = 1`); n != 0 {
		t.Fatal("source not deleted")
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM deals`); n != 1 {
		t.Fatal("deleting a source must keep its deals")
	}
	var out errorBody
	if got := ana.DoRaw("DELETE", "/api/sources/5", nil, &out); got != 409 {
		t.Fatalf("delete promobit: status %d, want 409", got)
	}
	if out.Error.Message != "Esta fonte não pode ser excluída, só desligada." {
		t.Errorf("message = %q", out.Error.Message)
	}
	if got := ana.Status("DELETE", "/api/sources/"+strconv.Itoa(99), nil); got != 404 {
		t.Errorf("unknown source: status %d, want 404", got)
	}
}

func TestNeedsLogin(t *testing.T) {
	anon := apitest.New(t).Anon()
	for _, r := range [][2]string{{"GET", "/api/sources"}, {"POST", "/api/sources"}, {"PUT", "/api/sources/1"}, {"DELETE", "/api/sources/1"}} {
		if got := anon.Status(r[0], r[1], nil); got != 401 {
			t.Errorf("%s %s: status %d, want 401", r[0], r[1], got)
		}
	}
}

func TestOnlyTheAdministratorChangesSources(t *testing.T) {
	app, ana := newApp(t)
	app.AddChannel("achadinhos_br")
	bia := app.SecondUser()
	const msg = "Só o administrador gerencia as fontes por enquanto."

	var before listBody
	bia.Do("GET", "/api/sources", nil, 200, &before) // reading stays open to everyone
	if len(before.Sources) != 5 {
		t.Fatalf("%d sources, want the 5 seeded", len(before.Sources))
	}
	for _, r := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/sources", map[string]string{"handle": "achadinhos_br"}},
		{"PUT", "/api/sources/1", map[string]bool{"enabled": false}},
		{"DELETE", "/api/sources/1", nil},
	} {
		var out errorBody
		if got := bia.DoRaw(r.method, r.path, r.body, &out); got != 403 {
			t.Errorf("%s %s by a non-administrator: status %d, want 403", r.method, r.path, got)
		}
		if out.Error.Message != msg {
			t.Errorf("%s %s: message %q", r.method, r.path, out.Error.Message)
		}
	}
	var after listBody
	ana.Do("GET", "/api/sources", nil, 200, &after)
	if len(after.Sources) != 5 || !after.Sources[0].Enabled {
		t.Fatalf("a refused change touched the sources: %+v", after.Sources)
	}
	ana.Do("PUT", "/api/sources/1", map[string]bool{"enabled": false}, 200, nil)
	ana.Do("POST", "/api/sources", map[string]string{"handle": "achadinhos_br"}, 201, nil)
	ana.Do("DELETE", "/api/sources/1", nil, 204, nil)
}
