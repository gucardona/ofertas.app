package source_test

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"ofertas/internal/api/apitest"
	"ofertas/internal/api/httpx"
)

// now is the frozen clock of the tests.
var now = time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)

// The messages of the design table "What can be added", word for word.
const (
	msgNotFound = "Canal não encontrado ou sem prévia pública. Só canais públicos funcionam."
	msgInvite   = "Links de convite são de grupos privados. Só canais públicos com prévia na web funcionam."
	msgWhatsApp = "O WhatsApp não é suportado. Procure o mesmo canal no Telegram."
	msgHandle   = "Informe o nome de um canal público do Telegram, como @nomedocanal."
	msgAlready  = "Você já segue este canal."
	// msgTooMany, msgCatalogFull and msgRateLimited are the messages of the three limits.
	msgTooMany     = "Você já segue 15 canais. Deixe de seguir algum para adicionar outro."
	msgCatalogFull = "O app já chegou ao limite de canais. Tente outro canal que já esteja na lista."
	msgRateLimited = "Muitas tentativas, aguarde alguns minutos"
)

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

// handles returns the handles of the list, in order.
func handles(l listBody) []string {
	out := []string{}
	for _, s := range l.Sources {
		out = append(out, s.Handle)
	}
	return out
}

func TestListWithThirtyDayCounts(t *testing.T) {
	app, ana := newApp(t)
	at := func(ago time.Duration) string { return httpx.Stamp(now.Add(-ago)) }
	app.Exec(`INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES
		(1, 'a', 'one', 'https://a.example/1', ?), (2, 'b', 'two', 'https://a.example/2', ?), (3, 'c', 'old', 'https://a.example/3', ?),
		(4, 'd', 'four', 'https://a.example/4', ?)`,
		at(time.Hour), at(time.Hour), at(40*24*time.Hour), at(time.Hour))
	// deal 1 was posted by sources 1 and 2, deal 2 only by source 1, deal 3 only by source 1 but 40 days ago, deal 4 by
	// sources 1 and 3, a source Ana does not follow
	app.Exec(`INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at, seen_at) VALUES
		(1, 1, 'p1', 'u', ?, ?), (1, 2, 'p2', 'u', ?, ?), (2, 1, 'p3', 'u', ?, ?), (3, 1, 'p4', 'u', ?, ?),
		(4, 1, 'p5', 'u', ?, ?), (4, 3, 'p6', 'u', ?, ?)`,
		at(time.Hour), at(time.Hour), at(time.Hour), at(time.Hour), at(time.Hour), at(time.Hour),
		at(40*24*time.Hour), at(40*24*time.Hour), at(time.Hour), at(time.Hour), at(time.Hour), at(time.Hour))
	app.Exec(`DELETE FROM user_sources WHERE user_id = ? AND source_id = 3`, ana.User.ID)
	app.Exec(`UPDATE sources SET last_fetch_at = ?, last_error = 'status 500' WHERE id = 2`, at(time.Minute))

	var out listBody
	ana.Do("GET", "/api/sources", nil, 200, &out)
	if len(out.Sources) != 4 {
		t.Fatalf("%d sources, want the 5 seeded minus the one unfollowed: %v", len(out.Sources), handles(out))
	}
	first, second, last := out.Sources[0], out.Sources[1], out.Sources[3]
	if first.Kind != "telegram" || first.Handle != "vrlofertas" || !first.Enabled || first.LastFetchAt != nil {
		t.Errorf("first = %+v", first)
	}
	if first.Deals30d != 3 || first.Exclusive30d != 2 {
		t.Errorf("source 1: deals_30d=%d exclusive_30d=%d, want 3 and 2 (deal 4 is exclusive among the sources she follows)",
			first.Deals30d, first.Exclusive30d)
	}
	if second.Deals30d != 1 || second.Exclusive30d != 0 || second.LastError != "status 500" || second.LastFetchAt == nil {
		t.Errorf("second = %+v", second)
	}
	if last.Kind != "promobit" || last.Deals30d != 0 {
		t.Errorf("last = %+v", last)
	}
}

func TestListShowsMySwitch(t *testing.T) {
	app, ana := newApp(t)
	app.Exec(`UPDATE user_sources SET enabled = 0 WHERE user_id = ? AND source_id = 2`, ana.User.ID)
	var out listBody
	ana.Do("GET", "/api/sources", nil, 200, &out)
	if out.Sources[1].Handle != "escolhasegura" || out.Sources[1].Enabled {
		t.Errorf("second = %+v, want escolhasegura switched off", out.Sources[1])
	}
}

func TestAddChannel(t *testing.T) {
	app, ana := newApp(t)
	app.AddChannel("achadinhos_br")
	bia := app.SecondUser()
	stream := apitest.OpenStream(t, bia)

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
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sources WHERE handle = 'achadinhos_br' AND is_default = 0`); n != 1 {
		t.Error("the added channel must be in the catalog and not a default")
	}
	var biaList listBody
	bia.Do("GET", "/api/sources", nil, 200, &biaList)
	if len(biaList.Sources) != 5 {
		t.Errorf("Bia sees %d sources, want her 5: %v", len(biaList.Sources), handles(biaList))
	}
}

func TestAddChannelFormats(t *testing.T) {
	for _, give := range []string{
		"achadinhos_br", "@achadinhos_br", "  @Achadinhos_BR ", "t.me/achadinhos_br", "https://t.me/achadinhos_br",
		"https://t.me/s/achadinhos_br", "http://t.me/achadinhos_br", "https://t.me/s/achadinhos_br/",
	} {
		t.Run(give, func(t *testing.T) {
			app, ana := newApp(t)
			app.AddChannel("achadinhos_br")
			var out sourceBody
			ana.Do("POST", "/api/sources", map[string]string{"handle": give}, 201, &out)
			if out.Handle != "achadinhos_br" {
				t.Errorf("handle = %q", out.Handle)
			}
		})
	}
}

// TestAddChannelHandleLength checks the edges of the length of a channel name: 5 to 32 characters.
func TestAddChannelHandleLength(t *testing.T) {
	tests := []struct {
		give string
		want int
	}{
		{"abcd", 400}, {"abcde", 201}, {"a2345678901234567890123456789012", 201}, {"a23456789012345678901234567890123", 400},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%d characters", len(tt.give)), func(t *testing.T) {
			app, ana := newApp(t)
			app.AddChannel(tt.give)
			if got := ana.Status("POST", "/api/sources", map[string]string{"handle": tt.give}); got != tt.want {
				t.Errorf("status %d, want %d", got, tt.want)
			}
		})
	}
}

func TestAddChannelRejections(t *testing.T) {
	tests := []struct {
		name   string
		handle string
		want   string
	}{
		{"not found", "canalquenaoexiste", msgNotFound},
		{"a group or a person has no preview", "https://t.me/s/umgrupo", msgNotFound},
		{"invite link", "https://t.me/+AbCdEfGh123", msgInvite},
		{"old invite link", "t.me/joinchat/AbCdEfGh123", msgInvite},
		{"whatsapp link", "https://wa.me/5511999999999", msgWhatsApp},
		{"whatsapp group", "chat.whatsapp.com/AbCdEfGh123", msgWhatsApp},
		{"whatsapp channel", "https://whatsapp.com/channel/0029Va", msgWhatsApp},
		{"too short", "abc", msgHandle},
		{"4 characters is still too short", "abcd", msgHandle},
		{"33 characters", "a23456789012345678901234567890123", msgHandle},
		{"a query string on a channel link", "t.me/canal_legal?start=x", msgHandle},
		{"an invite behind the preview path", "t.me/s/+abcdefgh", msgHandle},
		{"an invite link in capitals", "T.ME/+abcdefgh", msgInvite},
		{"the Kelvin sign is not a k", "\u212Aanal_legal", msgHandle},
		{"whitespace inside", "canal legal", msgHandle},
		{"a tab inside", "canal\tlegal", msgHandle},
		{"too long", "a23456789012345678901234567890123", msgHandle},
		{"bad characters", "canal-com-hifen", msgHandle},
		{"empty", "", msgHandle},
		{"a bot", "@ofertas_bot", msgHandle},
		{"another site", "https://example.com/canal_legal", msgHandle},
		{"a link to a post", "https://t.me/canal_legal/123", msgHandle},
		{"a site with the handle in it", "https://evil.example/t.me/canal_legal", msgHandle},
		{"an address", "http://169.254.169.254/latest", msgHandle},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, ana := newApp(t)
			var out errorBody
			if got := ana.DoRaw("POST", "/api/sources", map[string]string{"handle": tt.handle}, &out); got != 400 {
				t.Fatalf("status %d, want 400", got)
			}
			if out.Error.Message != tt.want || out.Error.Fields["handle"] != tt.want {
				t.Fatalf("error = %+v, want %q", out.Error, tt.want)
			}
			if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sources`); n != 5 {
				t.Fatalf("%d sources, want the 5 seeded", n)
			}
			if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM user_sources`); n != 5 {
				t.Fatalf("%d follows, want Ana's 5", n)
			}
		})
	}
}

func TestAddChannelAlreadyFollowed(t *testing.T) {
	app, ana := newApp(t)
	app.AddChannel("achadinhos_br")
	ana.Do("POST", "/api/sources", map[string]string{"handle": "achadinhos_br"}, 201, nil)
	for _, give := range []string{"https://t.me/achadinhos_br", "vrlofertas"} {
		var out errorBody
		if got := ana.DoRaw("POST", "/api/sources", map[string]string{"handle": give}, &out); got != 409 {
			t.Fatalf("%s: status %d, want 409", give, got)
		}
		if out.Error.Message != msgAlready {
			t.Errorf("%s: message = %q", give, out.Error.Message)
		}
	}
	if n := app.ChannelChecks("achadinhos_br"); n != 1 {
		t.Errorf("the channel was read %d times, want once", n)
	}
}

func TestAChannelInTheCatalogIsReadOnlyOnce(t *testing.T) {
	app, ana := newApp(t)
	app.AddChannel("achadinhos_br")
	bia := app.SecondUser()
	ana.Do("POST", "/api/sources", map[string]string{"handle": "achadinhos_br"}, 201, nil)
	var out sourceBody
	bia.Do("POST", "/api/sources", map[string]string{"handle": "achadinhos_br"}, 201, &out)
	if out.Handle != "achadinhos_br" || !out.Enabled {
		t.Errorf("Bia followed %+v", out)
	}
	if n := app.ChannelChecks("achadinhos_br"); n != 1 {
		t.Errorf("the channel was read %d times, want once", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sources WHERE handle = 'achadinhos_br'`); n != 1 {
		t.Errorf("%d catalog rows for the channel, want 1", n)
	}
}

func TestFollowingAChannelRematchesMyTopics(t *testing.T) {
	app, ana := newApp(t)
	app.AddChannel("achadinhos_br")
	bia := app.SecondUser()
	ana.Do("POST", "/api/sources", map[string]string{"handle": "achadinhos_br"}, 201, nil)
	app.Exec(`INSERT INTO deals (id, product_key, title, url, price_cents, first_seen_at) VALUES (1, 'a', 'TV LG OLED C6', 'https://a.example/1', 500000, ?)`,
		httpx.Stamp(now.Add(-time.Hour)))
	app.Exec(`INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at) VALUES (1, 6, 'p1', 'u', 'x')`)
	var topic struct {
		ID int64 `json:"id"`
	}
	bia.Do("POST", "/api/topics", map[string]any{"name": "TV", "all": []string{"oled"}}, 201, &topic)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches`); n != 0 {
		t.Fatalf("%d matches before Bia follows the channel, want 0", n)
	}
	bia.Do("POST", "/api/sources", map[string]string{"handle": "achadinhos_br"}, 201, nil)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE topic_id = `+strconv.FormatInt(topic.ID, 10)); n != 1 {
		t.Errorf("%d matches after following, want 1", n)
	}
}

// followAll makes filler accounts follow the sources with ids from..to, 15 each, so they all count as followed.
func followAll(app *apitest.App, from, to int) {
	app.Exec(`WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < 20)
		INSERT INTO users (id, name, email, password_hash) SELECT 1000 + i, 'filler' || i, 'filler' || i || '@example.com', 'x' FROM n`)
	app.Exec(`INSERT INTO user_sources (user_id, source_id) SELECT 1000 + (id - ?1) / 15, id FROM sources WHERE id BETWEEN ?1 AND ?2`, from, to)
}

func TestAddLimits(t *testing.T) {
	t.Run("15 followed channels per person", func(t *testing.T) {
		app, ana := newApp(t)
		app.AddChannel("canal_extra")
		app.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 10)
			INSERT INTO sources (kind, name, handle) SELECT 'telegram', 'c' || i, 'canal_' || i || '_x' FROM n`)
		app.Exec(`INSERT INTO user_sources (user_id, source_id) SELECT ?, id FROM sources WHERE id > 5`, ana.User.ID)
		var out errorBody
		if got := ana.DoRaw("POST", "/api/sources", map[string]string{"handle": "canal_extra"}, &out); got != 409 {
			t.Fatalf("status %d, want 409", got)
		}
		if out.Error.Message != msgTooMany {
			t.Errorf("message = %q, want %q", out.Error.Message, msgTooMany)
		}
		if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM user_sources WHERE user_id = `+strconv.FormatInt(ana.User.ID, 10)); n != 15 {
			t.Errorf("%d follows, want 15", n)
		}
		if n := app.ChannelChecks("canal_extra"); n != 0 {
			t.Errorf("the channel was read %d times although the person is at the limit", n)
		}
		ana.Do("DELETE", "/api/sources/6", nil, 204, nil)
		ana.Do("POST", "/api/sources", map[string]string{"handle": "canal_extra"}, 201, nil)
	})
	t.Run("200 channels in the catalog", func(t *testing.T) {
		app, ana := newApp(t)
		app.AddChannel("canal_extra")
		app.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 195)
			INSERT INTO sources (kind, name, handle) SELECT 'telegram', 'c' || i, 'canal_' || i || '_x' FROM n`)
		if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sources`); n != 200 {
			t.Fatalf("%d catalog rows, want 200", n)
		}
		followAll(app, 6, 200) // 13 other people follow the 195 added channels, 15 each
		var out errorBody
		if got := ana.DoRaw("POST", "/api/sources", map[string]string{"handle": "canal_extra"}, &out); got != 409 {
			t.Fatalf("status %d, want 409", got)
		}
		if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sources`); n != 200 {
			t.Errorf("%d catalog rows, want still 200", n)
		}
		if out.Error.Message != msgCatalogFull {
			t.Errorf("message = %q, want %q", out.Error.Message, msgCatalogFull)
		}
		// a channel already in the catalog can still be followed
		ana.Do("DELETE", "/api/sources/1", nil, 204, nil)
		ana.Do("POST", "/api/sources", map[string]string{"handle": "vrlofertas"}, 201, nil)
	})
	t.Run("channels nobody follows do not fill the catalog", func(t *testing.T) {
		app, ana := newApp(t)
		app.AddChannel("canal_extra")
		app.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 195)
			INSERT INTO sources (kind, name, handle) SELECT 'telegram', 'c' || i, 'canal_' || i || '_x' FROM n`)
		followAll(app, 6, 200)
		app.Exec(`DELETE FROM user_sources WHERE source_id > 105`) // the people unfollow 95 of the 195 channels
		var added sourceBody
		ana.Do("POST", "/api/sources", map[string]string{"handle": "canal_extra"}, 201, &added)
		ana.Do("DELETE", "/api/sources/"+strconv.FormatInt(added.ID, 10), nil, 204, nil)
		app.Exec(`DELETE FROM user_sources WHERE source_id > 6`) // and the rest: 200 rows, only the shipped ones followed
		for i := 1; i <= 8; i++ {                                // adding and unfollowing in a loop cannot fill it either
			app.AddChannel(fmt.Sprintf("loop_%02d", i))
			ana.Do("POST", "/api/sources", map[string]string{"handle": fmt.Sprintf("loop_%02d", i)}, 201, &added)
			ana.Do("DELETE", "/api/sources/"+strconv.FormatInt(added.ID, 10), nil, 204, nil)
		}
		if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sources`); n < 200 {
			t.Fatalf("%d catalog rows, the test needs 200 or more", n)
		}
		app.AddChannel("one_more")
		ana.Do("POST", "/api/sources", map[string]string{"handle": "one_more"}, 201, nil)
	})
	t.Run("a failed check still uses one of the 10 adds", func(t *testing.T) {
		app, ana := newApp(t)
		app.AddChannel("canal_ok")
		for i := 1; i <= 10; i++ { // none of these channels has a public preview
			ana.Do("POST", "/api/sources", map[string]string{"handle": fmt.Sprintf("sem_previa_%02d", i)}, 400, nil)
		}
		if got := ana.Status("POST", "/api/sources", map[string]string{"handle": "canal_ok"}); got != 429 {
			t.Errorf("add after 10 failed checks: status %d, want 429", got)
		}
	})
	t.Run("10 adds an hour per person", func(t *testing.T) {
		app, ana := newApp(t)
		bia := app.SecondUser()
		for i := 1; i <= 11; i++ {
			app.AddChannel(fmt.Sprintf("canal_%02d", i))
		}
		for i := 1; i <= 10; i++ {
			var added sourceBody
			ana.Do("POST", "/api/sources", map[string]string{"handle": fmt.Sprintf("canal_%02d", i)}, 201, &added)
			ana.Do("DELETE", "/api/sources/"+strconv.FormatInt(added.ID, 10), nil, 204, nil) // keeps her under 15 followed
		}
		var out errorBody
		if got := ana.DoRaw("POST", "/api/sources", map[string]string{"handle": "canal_11"}, &out); got != 429 {
			t.Fatalf("11th add: status %d, want 429", got)
		}
		if out.Error.Message != msgRateLimited {
			t.Errorf("message = %q, want %q", out.Error.Message, msgRateLimited)
		}
		if n := app.ChannelChecks("canal_11"); n != 0 {
			t.Errorf("the 11th channel was read %d times, want 0", n)
		}
		bia.Do("POST", "/api/sources", map[string]string{"handle": "canal_11"}, 201, nil) // the limit is per person
	})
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

func TestSwitchingOnRematchesMyTopics(t *testing.T) {
	app, ana := newApp(t)
	var topic struct {
		ID int64 `json:"id"`
	}
	ana.Do("POST", "/api/topics", map[string]any{"name": "TV", "all": []string{"oled"}}, 201, &topic)
	ana.Do("PUT", "/api/sources/1", map[string]bool{"enabled": false}, 200, nil)
	app.Exec(`INSERT INTO deals (id, product_key, title, url, price_cents, first_seen_at) VALUES (1, 'a', 'TV LG OLED C6', 'https://a.example/1', 500000, ?)`,
		httpx.Stamp(now.Add(-time.Hour)))
	app.Exec(`INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at) VALUES (1, 1, 'p1', 'u', 'x')`)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches`); n != 0 {
		t.Fatalf("%d matches while the source is off, want 0", n)
	}
	ana.Do("PUT", "/api/sources/1", map[string]bool{"enabled": true}, 200, nil)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE topic_id = `+strconv.FormatInt(topic.ID, 10)); n != 1 {
		t.Errorf("%d matches after switching on, want 1", n)
	}
	ana.Do("PUT", "/api/sources/1", map[string]bool{"enabled": false}, 200, nil)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches`); n != 1 {
		t.Errorf("%d matches after switching off, want the old one kept", n)
	}
}

func TestUnfollow(t *testing.T) {
	app, ana := newApp(t)
	app.Exec(`INSERT INTO deals (id, product_key, title, url) VALUES (1, 'a', 'one', 'https://a.example/1')`)
	app.Exec(`INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at) VALUES (1, 1, 'p1', 'u', 'x')`)

	ana.Do("DELETE", "/api/sources/1", nil, 204, nil)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM user_sources WHERE user_id = `+strconv.FormatInt(ana.User.ID, 10)+` AND source_id = 1`); n != 0 {
		t.Fatal("source not unfollowed")
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sources WHERE id = 1`); n != 1 {
		t.Fatal("unfollowing must keep the catalog row")
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM deals`); n != 1 {
		t.Fatal("unfollowing a source must keep its deals")
	}
	var out errorBody
	if got := ana.DoRaw("DELETE", "/api/sources/5", nil, &out); got != 409 {
		t.Fatalf("unfollow promobit: status %d, want 409", got)
	}
	if out.Error.Message != "Esta fonte não pode ser excluída, só desligada." {
		t.Errorf("message = %q", out.Error.Message)
	}
	if got := ana.Status("DELETE", "/api/sources/99", nil); got != 404 {
		t.Errorf("unknown source: status %d, want 404", got)
	}
	if got := ana.Status("DELETE", "/api/sources/1", nil); got != 404 {
		t.Errorf("a source already unfollowed: status %d, want 404", got)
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

// TestSourcesAreEachPersonsOwn runs list, follow, switch and unfollow as Bia, aimed at what Ana follows. Bia never sees
// Ana's channel, gets a 404 for her row, and Ana's rows are the same afterwards. The same request by Ana works.
func TestSourcesAreEachPersonsOwn(t *testing.T) {
	tests := []struct {
		name         string
		method, path string
		body         any
		// want is Bia's status; owner is Ana's for the same request.
		want, owner int
	}{
		{"switch Ana's channel", "PUT", "/api/sources/6", map[string]bool{"enabled": false}, 404, 200},
		{"unfollow Ana's channel", "DELETE", "/api/sources/6", nil, 404, 204},
		{"switch a channel nobody follows", "PUT", "/api/sources/7", map[string]bool{"enabled": false}, 404, 404},
		{"unfollow a channel nobody follows", "DELETE", "/api/sources/7", nil, 404, 404},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, ana := newApp(t)
			app.AddChannel("canal_da_ana")
			bia := app.SecondUser()
			ana.Do("POST", "/api/sources", map[string]string{"handle": "canal_da_ana"}, 201, nil)
			app.Exec(`INSERT INTO sources (kind, name, handle) VALUES ('telegram', '@canal_orfao', 'canal_orfao')`)

			snapshot := func() string {
				return fmt.Sprint(rows(t, app, `SELECT user_id, source_id, enabled FROM user_sources ORDER BY user_id, source_id`))
			}
			before := snapshot()

			var list listBody
			bia.Do("GET", "/api/sources", nil, 200, &list)
			for _, s := range list.Sources {
				if s.Handle == "canal_da_ana" || s.Handle == "canal_orfao" {
					t.Errorf("Bia sees %q", s.Handle)
				}
			}
			if len(list.Sources) != 5 {
				t.Errorf("Bia sees %d sources, want her 5", len(list.Sources))
			}
			if got := bia.Status(tt.method, tt.path, tt.body); got != tt.want {
				t.Errorf("%s %s by Bia: status %d, want %d", tt.method, tt.path, got, tt.want)
			}
			if after := snapshot(); after != before {
				t.Errorf("Bia changed rows:\nbefore %s\nafter  %s", before, after)
			}
			if got := ana.Status(tt.method, tt.path, tt.body); got != tt.owner {
				t.Errorf("%s %s by Ana: status %d, want %d", tt.method, tt.path, got, tt.owner)
			}
		})
	}
	t.Run("follow changes only the caller", func(t *testing.T) {
		app, ana := newApp(t)
		app.AddChannel("canal_da_ana")
		bia := app.SecondUser()
		ana.Do("POST", "/api/sources", map[string]string{"handle": "canal_da_ana"}, 201, nil)
		bia.Do("PUT", "/api/sources/1", map[string]bool{"enabled": false}, 200, nil)
		bia.Do("DELETE", "/api/sources/2", nil, 204, nil)
		var list listBody
		ana.Do("GET", "/api/sources", nil, 200, &list)
		if len(list.Sources) != 6 || !list.Sources[0].Enabled {
			t.Errorf("Ana's list changed by Bia's switch and unfollow: %+v", list.Sources)
		}
		bia.Do("GET", "/api/sources", nil, 200, &list)
		if len(list.Sources) != 4 || list.Sources[0].Enabled {
			t.Errorf("Bia's list = %+v, want 4 with the first off", list.Sources)
		}
	})
}

// rows runs a query of three integers and returns the rows.
func rows(t *testing.T, app *apitest.App, q string) [][3]int64 {
	t.Helper()
	r, err := app.Server().DB.Query(q)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	var out [][3]int64
	for r.Next() {
		var v [3]int64
		if err := r.Scan(&v[0], &v[1], &v[2]); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	return out
}

// TestAnInvitedAccountManagesItsOwnSources replaces the stage 1 rule: nobody needs to be the administrator to follow,
// switch or unfollow a channel.
func TestAnInvitedAccountManagesItsOwnSources(t *testing.T) {
	app, _ := newApp(t)
	app.AddChannel("achadinhos_br")
	bia := app.SecondUser()
	bia.Do("POST", "/api/sources", map[string]string{"handle": "achadinhos_br"}, 201, nil)
	bia.Do("PUT", "/api/sources/1", map[string]bool{"enabled": false}, 200, nil)
	bia.Do("DELETE", "/api/sources/1", nil, 204, nil)
}

// TestThirtyDayCountsAreEachPersons checks that what one person follows changes only their own "só desta fonte"
// count, and the 30-day edge: a post seen exactly 30 days ago counts, one second older does not.
func TestThirtyDayCountsAreEachPersons(t *testing.T) {
	app, ana := newApp(t)
	bia := app.SecondUser()
	at := func(ago time.Duration) string { return httpx.Stamp(now.Add(-ago)) }
	app.Exec(`INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES
		(1, 'a', 'one', 'https://a.example/1', ?), (2, 'b', 'edge', 'https://a.example/2', ?), (3, 'c', 'out', 'https://a.example/3', ?)`,
		at(time.Hour), at(30*24*time.Hour), at(30*24*time.Hour+time.Second))
	// deal 1: sources 1 and 3; deal 2: source 1 exactly 30 days ago; deal 3: source 1 one second too old
	app.Exec(`INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at, seen_at) VALUES
		(1, 1, 'p1', 'u', ?, ?), (1, 3, 'p2', 'u', ?, ?), (2, 1, 'p3', 'u', ?, ?), (3, 1, 'p4', 'u', ?, ?)`,
		at(time.Hour), at(time.Hour), at(time.Hour), at(time.Hour),
		at(30*24*time.Hour), at(30*24*time.Hour), at(30*24*time.Hour+time.Second), at(30*24*time.Hour+time.Second))
	app.Exec(`DELETE FROM user_sources WHERE user_id = ? AND source_id = 3`, bia.User.ID)

	exclusive := func(c *apitest.Client) int {
		var out listBody
		c.Do("GET", "/api/sources", nil, 200, &out)
		first := out.Sources[0]
		if first.Handle != "vrlofertas" {
			t.Fatalf("first source = %s", first.Handle)
		}
		if first.Deals30d != 2 {
			t.Errorf("deals_30d = %d, want 2: deal 3 is one second out of the window", first.Deals30d)
		}
		return first.Exclusive30d
	}
	if got := exclusive(ana); got != 1 { // both followers of source 3 and 1: deal 1 is shared, the edge deal is hers alone
		t.Errorf("Ana exclusive = %d, want 1", got)
	}
	if got := exclusive(bia); got != 2 { // she does not follow source 3, so deal 1 is exclusive too
		t.Errorf("Bia exclusive = %d, want 2", got)
	}
	app.Exec(`INSERT INTO user_sources (user_id, source_id) VALUES (?, 3)`, bia.User.ID)
	if got := exclusive(bia); got != 1 {
		t.Errorf("Bia exclusive after following source 3 = %d, want 1", got)
	}
	if got := exclusive(ana); got != 1 {
		t.Errorf("Ana exclusive changed to %d when Bia followed another source, want 1", got)
	}
}
