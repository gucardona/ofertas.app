package source_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ofertas/internal/source"
)

// promobitServer serves body for every request.
func promobitServer(t *testing.T, body []byte) *source.Promobit {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "ofertas.app" {
			http.Error(w, "bad user agent", http.StatusForbidden)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return &source.Promobit{URL: srv.URL, Client: srv.Client()}
}

func TestPromobitFetchFixture(t *testing.T) {
	t.Parallel()

	p := promobitServer(t, fixture(t, "promobit_recentes.html"))
	got, err := p.Fetch(context.Background(), "")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(got) != 12 {
		t.Fatalf("got %d posts (%v), want 12", len(got), ids(got))
	}
	for i := 1; i < len(got); i++ {
		if got[i-1].PostID >= got[i].PostID {
			t.Fatalf("posts not oldest first: %s then %s", got[i-1].PostID, got[i].PostID)
		}
	}

	byID := make(map[string]source.Post)
	for _, post := range got {
		byID[post.PostID] = post
	}
	tests := []struct {
		name   string
		giveID string
		want   source.Post
	}{
		{
			name: "normal offer with old price", giveID: "3280282",
			want: source.Post{
				PostID: "3280282", Title: "Mattel Brick Shop Elite Carrinha Chevy de 1962 Personalizada",
				Price: 24200, OldPrice: 49999, Store: "Amazon",
				URL:      "https://www.promobit.com.br/oferta/mattel-brick-shop-elite-carrinha-chevy-de-1962-personalizada-3280282/",
				PostedAt: time.Date(2026, 11, 30, 15, 20, 44, 0, time.UTC),
			},
		},
		{
			name: "offer with coupon", giveID: "3279985",
			want: source.Post{
				PostID: "3279985", Title: "6 Unidades Desodorante Nivea Man Stick Derma Control Defende 54g",
				Price: 7600, OldPrice: 16494, Coupon: "25OFFNIVEA", Store: "Amazon",
				URL:      "https://www.promobit.com.br/oferta/6-unidades-desodorante-nivea-man-stick-derma-control-defende-54g-3279985/",
				PostedAt: time.Date(2026, 11, 30, 15, 20, 21, 0, time.UTC),
			},
		},
		{
			name: "coupon price type has no real price", giveID: "3280286",
			want: source.Post{
				PostID: "3280286", Title: "10% OFF no MacBook Neo Apple 13 usando o cupom MACNEO10 aproveite o desconto especial na KaBuM!",
				Coupon: "MACNEO10", Store: "KaBuM!",
				URL:      "https://www.promobit.com.br/oferta/10-off-no-macbook-neo-apple-13-usando-o-cupom-macneo10-aproveite-o-desconto-especial-na-kabum-3280286/",
				PostedAt: time.Date(2026, 11, 30, 15, 21, 19, 0, time.UTC),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gotPost, ok := byID[tt.giveID]
			if !ok {
				t.Fatalf("offer %s missing", tt.giveID)
			}
			want := tt.want
			want.Text, want.Image = gotPost.Text, gotPost.Image // images: TestPromobitPostImage
			if gotPost != want {
				t.Errorf("post = %+v\nwant   %+v", gotPost, want)
			}
			if !strings.Contains(gotPost.Text, gotPost.Title) {
				t.Errorf("Text %q does not contain the title", gotPost.Text)
			}
		})
	}
}

func TestPromobitFetchLastPostID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		giveLast  string
		wantCount int
		wantErr   bool
	}{
		{name: "empty returns all", giveLast: "", wantCount: 12},
		{name: "newer only", giveLast: "3280282", wantCount: 1},
		{name: "compares as integer, not text", giveLast: "999999", wantCount: 12},
		{name: "caught up", giveLast: "3280286", wantCount: 0},
		{name: "not a number", giveLast: "abc", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := promobitServer(t, fixture(t, "promobit_recentes.html"))
			got, err := p.Fetch(context.Background(), tt.giveLast)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Fetch error = %v, wantErr %v", err, tt.wantErr)
			}
			if len(got) != tt.wantCount {
				t.Errorf("got %d posts, want %d", len(got), tt.wantCount)
			}
		})
	}
}

func TestPromobitFetchErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{name: "non 200", handler: func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }},
		{name: "no next data", handler: func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html></html>")) }},
		{
			name: "bad json",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`<script id="__NEXT_DATA__" type="application/json">{nope</script>`))
			},
		},
		{
			name: "missing offers",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`<script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{}}}</script>`))
			},
		},
		{
			name: "body over 5 MB",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(strings.Repeat("a", 5<<20+1)))
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(tt.handler)
			t.Cleanup(srv.Close)

			p := &source.Promobit{URL: srv.URL, Client: srv.Client()}
			if got, err := p.Fetch(context.Background(), ""); err == nil {
				t.Errorf("Fetch = %v, nil; want an error", got)
			}
		})
	}
}
