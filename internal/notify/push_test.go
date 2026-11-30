package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFormatBRL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		give int64
		want string
	}{
		{0, "R$ 0,00"},
		{5, "R$ 0,05"},
		{99990, "R$ 999,90"},
		{114900, "R$ 1.149,00"},
		{123456789, "R$ 1.234.567,89"},
		{-250, "-R$ 2,50"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			if got := FormatBRL(tt.give); got != tt.want {
				t.Errorf("FormatBRL(%d) = %q, want %q", tt.give, got, tt.want)
			}
		})
	}
}

func TestPushFor(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("a", 100)
	tests := []struct {
		name        string
		deal        Deal
		topic       Topic
		wantTitle   string
		wantMessage string
	}{
		{
			name:        "below the ceiling with coupon",
			deal:        Deal{Title: "TV LG C6", Store: "Amazon", URL: "https://x.test/d", PriceCents: 630000, Coupon: "OFERTABF20"},
			topic:       Topic{Name: "TV LG C6", MaxPriceCents: 700000},
			wantTitle:   "TV LG C6 · R$ 6.300,00",
			wantMessage: "Amazon · R$ 700 abaixo do teto de TV LG C6\nCupom OFERTABF20",
		},
		{
			name:        "fractional difference keeps cents",
			deal:        Deal{Title: "Fone", Store: "Kabum", PriceCents: 19950, URL: "https://x.test"},
			topic:       Topic{Name: "Fones", MaxPriceCents: 20000},
			wantTitle:   "Fone · R$ 199,50",
			wantMessage: "Kabum · R$ 0,50 abaixo do teto de Fones",
		},
		{
			name:        "no max price",
			deal:        Deal{Title: "Fone", Store: "Kabum", PriceCents: 19950, URL: "https://x.test"},
			topic:       Topic{Name: "Fones"},
			wantTitle:   "Fone · R$ 199,50",
			wantMessage: "Kabum · no tópico Fones",
		},
		{
			name:        "no price",
			deal:        Deal{Title: "Fone", Store: "Kabum", URL: "https://x.test"},
			topic:       Topic{Name: "Fones", MaxPriceCents: 20000},
			wantTitle:   "Fone · Sem preço",
			wantMessage: "Kabum · no tópico Fones",
		},
		{
			name:        "no store",
			deal:        Deal{Title: "Fone", PriceCents: 100},
			topic:       Topic{Name: "Fones"},
			wantTitle:   "Fone · R$ 1,00",
			wantMessage: "no tópico Fones",
		},
		{
			name:        "long title is cut",
			deal:        Deal{Title: long, PriceCents: 100},
			topic:       Topic{Name: "T"},
			wantTitle:   strings.Repeat("a", 79) + "… · R$ 1,00",
			wantMessage: "no tópico T",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := PushFor(tt.deal, tt.topic, "https://app.test/")
			if got.Title != tt.wantTitle {
				t.Errorf("Title = %q, want %q", got.Title, tt.wantTitle)
			}
			if got.Message != tt.wantMessage {
				t.Errorf("Message = %q, want %q", got.Message, tt.wantMessage)
			}
			if got.Click != tt.deal.URL || got.AppURL != "https://app.test/" {
				t.Errorf("Click/AppURL = %q/%q", got.Click, got.AppURL)
			}
		})
	}
}

func TestNtfySend(t *testing.T) {
	t.Parallel()

	const secret = "topic-secret-0123456789-0123456789-xyz"

	t.Run("publishes JSON to the root", func(t *testing.T) {
		t.Parallel()
		var got map[string]any
		var method, path, ctype string
		srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			method, path, ctype = r.Method, r.URL.Path, r.Header.Get("Content-Type")
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &got)
		}))
		defer srv.Close()

		n := Ntfy{Server: srv.URL, Topic: secret, Client: srv.Client()}
		err := n.Send(context.Background(), Push{
			Title: "T", Message: "M", Click: "https://store.test/d", AppURL: "https://app.test/",
		})
		if err != nil {
			t.Fatal(err)
		}
		if method != http.MethodPost || path != "/" || !strings.HasPrefix(ctype, "application/json") {
			t.Errorf("request = %s %s %s", method, path, ctype)
		}
		if got["topic"] != secret || got["title"] != "T" || got["message"] != "M" || got["click"] != "https://store.test/d" {
			t.Errorf("payload = %v", got)
		}
		actions, _ := got["actions"].([]any)
		if len(actions) != 1 {
			t.Fatalf("actions = %v", got["actions"])
		}
		a, _ := actions[0].(map[string]any)
		if a["action"] != "view" || a["label"] != "Abrir no app" || a["url"] != "https://app.test/" {
			t.Errorf("action = %v", a)
		}
	})

	t.Run("drops non http links", func(t *testing.T) {
		t.Parallel()
		var got map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &got)
		}))
		defer srv.Close()

		n := Ntfy{Server: srv.URL, Topic: secret, Client: srv.Client()}
		if err := n.Send(context.Background(), Push{Title: "T", Message: "M", Click: "javascript:alert(1)", AppURL: "ftp://x"}); err != nil {
			t.Fatal(err)
		}
		if _, ok := got["click"]; ok {
			t.Errorf("click present: %v", got)
		}
		if _, ok := got["actions"]; ok {
			t.Errorf("actions present: %v", got)
		}
	})

	t.Run("error never carries the topic", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "bad topic "+secret, http.StatusForbidden)
		}))
		defer srv.Close()

		n := Ntfy{Server: srv.URL, Topic: secret, Client: srv.Client()}
		err := n.Send(context.Background(), Push{Title: "T", Message: "M"})
		if err == nil {
			t.Fatal("want error")
		}
		if strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "403") {
			t.Errorf("error = %q", err)
		}
	})

	t.Run("transport error never carries the topic", func(t *testing.T) {
		t.Parallel()
		n := Ntfy{Server: "http://127.0.0.1:1", Topic: secret}
		err := n.Send(context.Background(), Push{Title: "T"})
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("error = %v", err)
		}
	})
}

func TestNtfyDefaultClientHasATimeout(t *testing.T) {
	t.Parallel()
	if got := (Ntfy{}).client().Timeout; got != 10*time.Second {
		t.Errorf("default client timeout = %v, want 10s", got)
	}
	custom := &http.Client{Timeout: time.Second}
	if got := (Ntfy{Client: custom}).client(); got != custom {
		t.Error("a configured client must be used as is")
	}
}
