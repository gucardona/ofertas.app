package source_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"ofertas/internal/source"
)

func TestTelegramPostImage(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile("testdata/telegram_vrlofertas.html")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	t.Cleanup(srv.Close)
	src := &source.Telegram{Handle: "vrlofertas", BaseURL: srv.URL, Client: srv.Client()}
	posts, err := src.Fetch(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range posts {
		if p.PostID == "73643" {
			if !strings.HasPrefix(p.Image, "https://cdn1.telesco.pe/file/NwZuZIXL1LZDfV7yZ8wFHLQ5b7mPt36W8HOf86w52GyD5C4dFCOnmI31QEMNHXd84DcHV88pgqrqrukO") {
				t.Errorf("image of 73643 = %q", p.Image)
			}
			return
		}
	}
	t.Fatal("post 73643 not found")
}

func TestPromobitPostImage(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile("testdata/promobit_recentes.html")
	if err != nil {
		t.Fatal(err)
	}
	posts, err := promobitServer(t, body).Fetch(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	want := "https://i.promobit.com.br/180/438867950517960521307846277258.jpg"
	for _, p := range posts {
		if p.Image == want {
			return
		}
	}
	t.Errorf("no post has the image %s", want)
}

func TestImageURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		give string
		want string
	}{
		{"https://cdn1.telesco.pe/file/abc.jpg", "https://cdn1.telesco.pe/file/abc.jpg"},
		{"https://cdn4.cdn-telegram.org/file/abc.jpg", "https://cdn4.cdn-telegram.org/file/abc.jpg"},
		{"https://i.promobit.com.br/180/123.jpg", "https://i.promobit.com.br/180/123.jpg"},
		{"http://cdn1.telesco.pe/file/abc.jpg", ""},   // not https
		{"https://evil.example/pixel.gif", ""},        // not a source's image host
		{"https://telesco.pe.evil.example/x.jpg", ""}, // look-alike host
		{"javascript:alert(1)", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := source.ImageURL(tt.give); got != tt.want {
			t.Errorf("ImageURL(%q) = %q, want %q", tt.give, got, tt.want)
		}
	}
}
