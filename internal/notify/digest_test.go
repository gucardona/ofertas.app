package notify

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/smtp"
	"strings"
	"testing"
	"time"
)

func sampleDigest() DigestData {
	return DigestData{
		SettingsURL: "https://app.test/settings",
		Topics: []DigestTopic{
			{Name: "TV LG C6", Deals: []Deal{
				{Title: "TV <script>alert(1)</script> OLED", Store: "Amazon", URL: "https://store.test/a?x=1&y=2",
					PriceCents: 630000, OldPriceCents: 800000, Coupon: "OFERTABF20"},
				{Title: "TV sem link seguro", Store: "Loja", URL: "javascript:alert(1)", PriceCents: 1},
			}},
			{Name: "Fones", Deals: []Deal{
				{Title: "Fone", Store: "Kabum", URL: "http://store.test/f"},
			}},
		},
	}
}

func TestRenderSubject(t *testing.T) {
	t.Parallel()

	deal := Deal{Title: "x", URL: "https://x.test"}
	tests := []struct {
		name string
		give DigestData
		want string
	}{
		{"singular", DigestData{Topics: []DigestTopic{{Name: "A", Deals: []Deal{deal}}}}, "Ofertas de hoje: 1 oferta em 1 tópico"},
		{"plural", DigestData{Topics: []DigestTopic{
			{Name: "A", Deals: []Deal{deal, deal}},
			{Name: "B", Deals: []Deal{deal}},
		}}, "Ofertas de hoje: 3 ofertas em 2 tópicos"},
		{"empty topics are not counted", DigestData{Topics: []DigestTopic{
			{Name: "A", Deals: []Deal{deal, deal}},
			{Name: "B"},
		}}, "Ofertas de hoje: 2 ofertas em 1 tópico"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, _, _, err := Render(tt.give)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("subject = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRenderEmpty(t *testing.T) {
	t.Parallel()

	_, _, _, err := Render(DigestData{Topics: []DigestTopic{{Name: "A"}}})
	if !errors.Is(err, ErrNoDeals) {
		t.Errorf("err = %v, want ErrNoDeals", err)
	}
}

func TestRenderBodies(t *testing.T) {
	t.Parallel()

	_, htmlBody, textBody, err := Render(sampleDigest())
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		body string
		want []string
		deny []string
	}{
		{
			name: "html",
			body: htmlBody,
			want: []string{
				"TV LG C6", "Fones", "R$ 6.300,00", "R$ 8.000,00", "Amazon", "OFERTABF20",
				`href="https://store.test/a?x=1&amp;y=2"`, `href="http://store.test/f"`,
				`href="https://app.test/settings"`, "&lt;script&gt;",
			},
			deny: []string{"<script>", "javascript:", "ZgotmplZ"},
		},
		{
			name: "text",
			body: textBody,
			want: []string{
				"TV LG C6", "Fones", "R$ 6.300,00", "R$ 8.000,00", "Amazon", "Cupom OFERTABF20",
				"https://store.test/a?x=1&y=2", "http://store.test/f", "https://app.test/settings",
			},
			deny: []string{"javascript:", "&lt;", "<html"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for _, w := range tt.want {
				if !strings.Contains(tt.body, w) {
					t.Errorf("missing %q in:\n%s", w, tt.body)
				}
			}
			for _, d := range tt.deny {
				if strings.Contains(tt.body, d) {
					t.Errorf("unexpected %q in:\n%s", d, tt.body)
				}
			}
		})
	}
}

type sent struct {
	addr string
	auth smtp.Auth
	from string
	to   []string
	msg  []byte
}

func TestMailerSend(t *testing.T) {
	t.Parallel()

	var got sent
	m := Mailer{
		Addr: "smtp.test:587", User: "bot@test.dev", Password: "pw",
		From: "bot@test.dev",
		SendFunc: func(addr string, a smtp.Auth, from string, to []string, msg []byte) error {
			got = sent{addr, a, from, to, msg}
			return nil
		},
		Now: func() time.Time { return time.Date(2026, 11, 30, 20, 0, 0, 0, time.UTC) },
	}
	subject := "Ofertas de hoje: 2 ofertas em 1 tópico"
	if err := m.Send("gustavo@test.dev", subject, "<p>olá, ação</p>", "olá, ação"); err != nil {
		t.Fatal(err)
	}
	if got.addr != "smtp.test:587" || got.from != "bot@test.dev" || len(got.to) != 1 || got.to[0] != "gustavo@test.dev" || got.auth == nil {
		t.Errorf("envelope = %+v", got)
	}

	msg, err := mail.ReadMessage(strings.NewReader(string(got.msg)))
	if err != nil {
		t.Fatal(err)
	}
	dec := new(mime.WordDecoder)
	if s, err := dec.DecodeHeader(msg.Header.Get("Subject")); err != nil || s != subject {
		t.Errorf("subject = %q, %v", s, err)
	}
	if msg.Header.Get("To") == "" || msg.Header.Get("From") == "" {
		t.Errorf("headers = %v", msg.Header)
	}
	mt, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/alternative" {
		t.Fatalf("content type = %q, %v", mt, err)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	var types, bodies []string
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(quotedprintable.NewReader(p))
		if err != nil {
			t.Fatal(err)
		}
		pt, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		types = append(types, pt)
		bodies = append(bodies, string(b))
	}
	if len(types) != 2 || types[0] != "text/plain" || types[1] != "text/html" {
		t.Fatalf("parts = %v", types)
	}
	if bodies[0] != "olá, ação" || bodies[1] != "<p>olá, ação</p>" {
		t.Errorf("bodies = %q", bodies)
	}
}

func TestMailerSendRejects(t *testing.T) {
	t.Parallel()

	ok := func(string, smtp.Auth, string, []string, []byte) error { return nil }
	tests := []struct {
		name    string
		m       Mailer
		to      string
		subject string
	}{
		{"newline in subject", Mailer{From: "a@b.co", SendFunc: ok}, "c@d.co", "x\r\nBcc: e@f.co"},
		{"bad from", Mailer{From: "not an address", SendFunc: ok}, "c@d.co", "x"},
		{"line break in to", Mailer{From: "a@b.co", SendFunc: ok}, "c@d.co\r\nBcc: e@f.co", "x"},
		{"empty to", Mailer{From: "a@b.co", SendFunc: ok}, "", "x"},
		{"two addresses", Mailer{From: "a@b.co", SendFunc: ok}, "c@d.co, e@f.co", "x"},
		{"not an address", Mailer{From: "a@b.co", SendFunc: ok}, "nope", "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.m.Send(tt.to, tt.subject, "h", "t"); err == nil {
				t.Error("want error")
			}
		})
	}

	t.Run("send error is wrapped", func(t *testing.T) {
		t.Parallel()
		boom := errors.New("boom")
		m := Mailer{From: "a@b.co", SendFunc: func(string, smtp.Auth, string, []string, []byte) error { return boom }}
		if err := m.Send("c@d.co", "x", "h", "t"); !errors.Is(err, boom) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestRenderDesign(t *testing.T) {
	t.Parallel()
	d := DigestData{
		SettingsURL: "https://app.test/ajustes",
		Topics: []DigestTopic{{Name: "Geladeira", Deals: []Deal{
			{Title: "Geladeira Samsung Duplex RT42", Store: "Mercado Livre", URL: "https://store.test/g",
				PriceCents: 281519, OldPriceCents: 340000, Coupon: "GELA10", Source: "Promobit",
				ImageURL: "https://i.promobit.com.br/180/1.jpg"},
			{Title: "Sem foto segura", URL: "https://store.test/h", PriceCents: 1000,
				ImageURL: "http://i.promobit.com.br/180/2.jpg"},
		}}},
	}
	_, htmlBody, textBody, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{
		`src="https://i.promobit.com.br/180/1.jpg"`, // the photo
		"-17%",         // discount, rounded down: 2.815,19 of 3.400,00
		">Ver oferta<", // the button
		"Mercado Livre", "via Promobit",
		"GELA10",
		"#0E6577", // the app's accent color
		"Geladeira",
	} {
		if !strings.Contains(htmlBody, w) {
			t.Errorf("html lacks %q", w)
		}
	}
	if strings.Contains(htmlBody, "http://i.promobit.com.br/180/2.jpg") {
		t.Error("an http image was rendered")
	}
	if !strings.Contains(textBody, "-17%") {
		t.Error("text part lacks the discount")
	}
}

func TestDiscount(t *testing.T) {
	t.Parallel()
	tests := []struct {
		price, old int64
		want       int
	}{
		{281519, 340000, 17},
		{50000, 100000, 50},
		{99000, 100000, 1},
		{100000, 100000, 0}, // no discount
		{100000, 0, 0},      // old price unknown
		{0, 100000, 0},      // price unknown
		{99950, 100000, 0},  // under 1%
	}
	for _, tt := range tests {
		if got := discount(tt.price, tt.old); got != tt.want {
			t.Errorf("discount(%d, %d) = %d, want %d", tt.price, tt.old, got, tt.want)
		}
	}
}
