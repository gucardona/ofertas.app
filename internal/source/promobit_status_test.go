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

func TestPromobitOfferStatus(t *testing.T) {
	t.Parallel()
	finished, err := os.ReadFile("testdata/promobit_offer_finished.html")
	if err != nil {
		t.Fatal(err)
	}
	approved := []byte(strings.Replace(string(finished), `"offerStatusName":"FINISHED"`, `"offerStatusName":"APPROVED"`, 1))
	if string(approved) == string(finished) {
		t.Fatal("fixture has no FINISHED offer status to replace")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oferta/ended/":
			_, _ = w.Write(finished)
		case "/oferta/running/":
			_, _ = w.Write(approved)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	p := &source.Promobit{OfferBase: srv.URL + "/oferta/", Client: srv.Client()}

	tests := []struct {
		name    string
		give    string
		want    string
		wantErr bool
	}{
		{name: "ended", give: srv.URL + "/oferta/ended/", want: "FINISHED"},
		{name: "running", give: srv.URL + "/oferta/running/", want: "APPROVED"},
		{name: "missing page", give: srv.URL + "/oferta/gone/", wantErr: true},
		{name: "not a promobit offer", give: "https://evil.example/oferta/ended/", wantErr: true},
		{name: "outside the offer path", give: srv.URL + "/admin", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := p.OfferStatus(context.Background(), tt.give)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("OfferStatus(%q) = %q, %v; want %q, err %v", tt.give, got, err, tt.want, tt.wantErr)
			}
		})
	}
}
