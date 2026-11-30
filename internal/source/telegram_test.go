package source_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ofertas/internal/source"
)

// fixture reads a saved page from testdata.
func fixture(t testing.TB, name string) []byte {
	t.Helper()

	b, err := os.ReadFile(filepath.Join("testdata", name)) //nolint:gosec // test fixture names are literals
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return b
}

// channelServer serves the newest page of vrlofertas, and the older one when
// the request has ?before=73642. It records every request URI.
func channelServer(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()

	var mu sync.Mutex
	var uris []string
	newest, older := fixture(t, "telegram_vrlofertas.html"), fixture(t, "telegram_vrlofertas_before.html")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		uris = append(uris, r.URL.RequestURI())
		mu.Unlock()
		if r.Header.Get("User-Agent") != "ofertas.app" {
			http.Error(w, "bad user agent", http.StatusForbidden)
			return
		}
		if r.URL.Path != "/s/vrlofertas" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("before") {
		case "":
			_, _ = w.Write(newest)
		case "73642":
			_, _ = w.Write(older)
		default:
			_, _ = w.Write(newest) // a server that does not go back in time
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &uris
}

func ids(posts []source.Post) []string {
	out := make([]string, len(posts))
	for i, p := range posts {
		out[i] = p.PostID
	}
	return out
}

func TestTelegramFetchPaging(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		giveLast  string
		wantCount int
		wantFirst string
		wantLast  string
		wantURIs  []string
	}{
		{
			name: "first fetch reads one page", giveLast: "",
			wantCount: 20, wantFirst: "73642", wantLast: "73661",
			wantURIs: []string{"/s/vrlofertas"},
		},
		{
			name: "caught up after one page", giveLast: "73655",
			wantCount: 6, wantFirst: "73656", wantLast: "73661",
			wantURIs: []string{"/s/vrlofertas"},
		},
		{
			name: "nothing new", giveLast: "73661",
			wantCount: 0,
			wantURIs:  []string{"/s/vrlofertas"},
		},
		{
			name: "gap goes back one page", giveLast: "73630",
			wantCount: 30, wantFirst: "73631", wantLast: "73661",
			wantURIs: []string{"/s/vrlofertas", "/s/vrlofertas?before=73642"},
		},
		{
			name: "stops when ids stop going down", giveLast: "1",
			wantCount: 40, wantFirst: "73621", wantLast: "73661",
			wantURIs: []string{"/s/vrlofertas", "/s/vrlofertas?before=73642", "/s/vrlofertas?before=73621"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv, uris := channelServer(t)
			tg := &source.Telegram{Handle: "vrlofertas", BaseURL: srv.URL, Client: srv.Client()}

			got, err := tg.Fetch(context.Background(), tt.giveLast)
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			if len(got) != tt.wantCount {
				t.Fatalf("got %d posts (%v), want %d", len(got), ids(got), tt.wantCount)
			}
			if tt.wantCount > 0 && (got[0].PostID != tt.wantFirst || got[len(got)-1].PostID != tt.wantLast) {
				t.Errorf("range = %s..%s, want %s..%s", got[0].PostID, got[len(got)-1].PostID, tt.wantFirst, tt.wantLast)
			}
			for i := 1; i < len(got); i++ {
				a, _ := strconv.Atoi(got[i-1].PostID)
				b, _ := strconv.Atoi(got[i].PostID)
				if a >= b {
					t.Fatalf("posts not strictly oldest first: %s then %s", got[i-1].PostID, got[i].PostID)
				}
			}
			if strings.Join(*uris, " ") != strings.Join(tt.wantURIs, " ") {
				t.Errorf("requests = %v, want %v", *uris, tt.wantURIs)
			}
		})
	}
}

func TestTelegramFetchPageLimit(t *testing.T) {
	t.Parallel()

	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := requests.Add(1)
		top := 100000 - int(n-1)*2
		_, _ = fmt.Fprintf(w, `<div class="tgme_widget_message_wrap"><div class="tgme_widget_message" data-post="vrlofertas/%d">`+
			`<div class="tgme_widget_message_text js-message_text">Oferta %d Por R$ 10</div></div></div>`+
			`<div class="tgme_widget_message_wrap"><div class="tgme_widget_message" data-post="vrlofertas/%d">`+
			`<div class="tgme_widget_message_text js-message_text">Oferta %d Por R$ 10</div></div></div>`,
			top-1, top-1, top, top)
	}))
	t.Cleanup(srv.Close)

	tg := &source.Telegram{Handle: "vrlofertas", BaseURL: srv.URL, Client: srv.Client()}
	got, err := tg.Fetch(context.Background(), "1")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if requests.Load() != 10 || len(got) != 20 {
		t.Errorf("requests = %d, posts = %d, want 10 and 20", requests.Load(), len(got))
	}
}

func TestTelegramFetchErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		giveH    string
		giveLast string
		handler  http.HandlerFunc
	}{
		{
			name: "not found", giveH: "vrlofertas",
			handler: func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) },
		},
		{
			name: "server error", giveH: "vrlofertas",
			handler: func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		},
		{
			name: "body over 5 MB", giveH: "vrlofertas",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(strings.Repeat("a", 5<<20+1)))
			},
		},
		{
			name: "invalid handle", giveH: "../x",
			handler: func(http.ResponseWriter, *http.Request) {},
		},
		{
			name: "invalid last id", giveH: "vrlofertas", giveLast: "abc",
			handler: func(http.ResponseWriter, *http.Request) {},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(tt.handler)
			t.Cleanup(srv.Close)

			tg := &source.Telegram{Handle: tt.giveH, BaseURL: srv.URL, Client: srv.Client()}
			if got, err := tg.Fetch(context.Background(), tt.giveLast); err == nil {
				t.Errorf("Fetch = %v, nil; want an error", got)
			}
		})
	}
}

func TestTelegramFetchCanceled(t *testing.T) {
	t.Parallel()

	srv, _ := channelServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	tg := &source.Telegram{Handle: "vrlofertas", BaseURL: srv.URL, Client: srv.Client()}
	if _, err := tg.Fetch(ctx, ""); err == nil {
		t.Error("Fetch on a canceled context returned nil error")
	}
}

// TestTelegramFixtures checks that posts from each saved channel parse into
// sensible titles, prices, coupons and links.
func TestTelegramFixtures(t *testing.T) {
	t.Parallel()

	const kabumURL = "https://www.kabum.com.br/produto/156100?utm_source=SOCIAL&utm_medium=TELEGRAM&utm_campaign=TELEGRAM_TELEGRAM_GUS12"
	tests := []struct {
		name   string
		giveF  string
		giveH  string
		wantID string
		want   source.Post
	}{
		{
			name: "vrlofertas multi-size TV", giveF: "telegram_vrlofertas.html", giveH: "vrlofertas", wantID: "73642",
			want: source.Post{
				Title: "Smart Tv Samsung OLED 4K 120Hz S85H (Lançamento 2026)", Price: 498606,
				Coupon: "BF2026", URL: "https://cutt.ly/eyFO8jpm",
				PostedAt: time.Date(2026, 11, 29, 21, 31, 3, 0, time.UTC),
			},
		},
		{
			name: "vrlofertas de por", giveF: "telegram_vrlofertas.html", giveH: "vrlofertas", wantID: "73643",
			want: source.Post{
				Title: "Antena Starlink Mini X com Roteador", Price: 34910, OldPrice: 70000,
				Coupon: "ANTENA100", URL: "https://cutt.ly/yyFO7IJU",
				PostedAt: time.Date(2026, 11, 29, 21, 39, 36, 0, time.UTC),
			},
		},
		{
			name: "achados old price on its own line", giveF: "telegram_achadosdotb.html", giveH: "achadosdotb", wantID: "12974",
			want: source.Post{
				Title: "Headset Gamer HyperX Cloud Jet - Dual Wireless", Price: 28350, OldPrice: 46190,
				URL:      "https://tecno.click/4jn",
				PostedAt: time.Date(2026, 11, 30, 13, 54, 39, 0, time.UTC),
			},
		},
		{
			name: "achados coupon", giveF: "telegram_achadosdotb.html", giveH: "achadosdotb", wantID: "12977",
			want: source.Post{
				Title: "Galaxy S25 Snapdragon 8 Elite 256 GB 12 GB RAM", Price: 329900, OldPrice: 749900,
				Coupon: "SAMSUNG200", URL: "https://tecno.click/vlh",
				PostedAt: time.Date(2026, 11, 30, 14, 8, 45, 0, time.UTC),
			},
		},
		{
			name: "escolhasegura skips the footer link", giveF: "telegram_escolhasegura.html", giveH: "escolhasegura", wantID: "26202",
			want: source.Post{
				Title: "Micro-ondas Britânia 33L Pintura Limpa Fácil", Price: 46900,
				Coupon: "DOMINGO30", URL: "https://link.amazon/B0in2oXjG",
				PostedAt: time.Date(2026, 11, 29, 21, 53, 0, 0, time.UTC),
			},
		},
		{
			name: "kabum hidden link", giveF: "telegram_ofertaskabum.html", giveH: "ofertaskabum", wantID: "9199",
			want: source.Post{
				Title: `Monitor Gamer LG UltraGear 27", FHD, 240Hz, 1ms, IPS, FreeSync Premium, G-Sync, HDR10, Altura Ajustável - 27GN750-B.AWZ`,
				Price: 141679, OldPrice: 199999,
				Coupon: "GUS12", URL: kabumURL,
				PostedAt: time.Date(2026, 11, 28, 22, 5, 19, 0, time.UTC),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := fixture(t, tt.giveF)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
			t.Cleanup(srv.Close)

			tg := &source.Telegram{Handle: tt.giveH, BaseURL: srv.URL, Client: srv.Client()}
			posts, err := tg.Fetch(context.Background(), "")
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			var got *source.Post
			for i := range posts {
				if posts[i].PostID == tt.wantID {
					got = &posts[i]
				}
			}
			if got == nil {
				t.Fatalf("post %s not found in %v", tt.wantID, ids(posts))
			}
			want := tt.want
			want.PostID, want.Text, want.Store, want.Image = got.PostID, got.Text, "", got.Image // images: TestTelegramPostImage
			if *got != want {
				t.Errorf("post = %+v\nwant   %+v", *got, want)
			}
			if got.Text == "" || strings.Contains(got.Text, "<") {
				t.Errorf("Text = %q, want plain non-empty text", got.Text)
			}
		})
	}
}

// TestTelegramFixturesSane checks every post of every fixture for the basics.
func TestTelegramFixturesSane(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ give, handle string }{
		{"telegram_vrlofertas.html", "vrlofertas"},
		{"telegram_vrlofertas_before.html", "vrlofertas"},
		{"telegram_achadosdotb.html", "achadosdotb"},
		{"telegram_escolhasegura.html", "escolhasegura"},
		{"telegram_ofertaskabum.html", "ofertaskabum"},
	} {
		t.Run(tt.give, func(t *testing.T) {
			t.Parallel()

			body := fixture(t, tt.give)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
			t.Cleanup(srv.Close)

			posts, err := (&source.Telegram{Handle: tt.handle, BaseURL: srv.URL, Client: srv.Client()}).Fetch(context.Background(), "")
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			if len(posts) == 0 {
				t.Fatal("no posts parsed")
			}
			for _, p := range posts {
				if p.Title == "" || p.PostedAt.IsZero() {
					t.Errorf("post %s: title %q, posted %v", p.PostID, p.Title, p.PostedAt)
				}
				if p.URL != "" && !strings.HasPrefix(p.URL, "http") {
					t.Errorf("post %s: URL %q is not http(s)", p.PostID, p.URL)
				}
				if strings.Contains(p.URL, "t.me") || strings.Contains(p.URL, "escolha.cc") {
					t.Errorf("post %s: URL %q is a channel link", p.PostID, p.URL)
				}
			}
		})
	}
}
