package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRunReview(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"pairs":[],"calls_today":0,"daily_cap":60}`))
	}))
	defer srv.Close()

	tests := []struct {
		name     string
		args     []string
		env      map[string]string
		wantErr  bool
		wantAuth string
	}{
		{name: "token from env", env: map[string]string{"OFERTAS_INTERNAL_URL": srv.URL, "OFERTAS_INTERNAL_TOKEN": "env-token"}, wantAuth: "Bearer env-token"},
		{name: "no token", env: map[string]string{"OFERTAS_INTERNAL_URL": srv.URL}, wantErr: true},
		{name: "extra argument", args: []string{"x"}, env: map[string]string{"OFERTAS_INTERNAL_TOKEN": "t"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotAuth = ""
			err := runReview(context.Background(), tt.args, func(k string) string { return tt.env[k] }, nil)
			if (err != nil) != tt.wantErr {
				t.Fatalf("runReview error = %v, wantErr %v", err, tt.wantErr)
			}
			if gotAuth != tt.wantAuth {
				t.Errorf("Authorization = %q, want %q", gotAuth, tt.wantAuth)
			}
		})
	}
}
