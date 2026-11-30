package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRunReview(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"pairs":[],"calls_today":0,"daily_cap":60}`))
	}))
	defer srv.Close()

	tokenHome := t.TempDir()
	path := filepath.Join(tokenHome, ".config", "ofertas", "token")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("file-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		args     []string
		env      map[string]string
		home     string
		wantErr  bool
		wantAuth string
	}{
		{name: "token from file", env: map[string]string{"OFERTAS_INTERNAL_URL": srv.URL}, home: tokenHome, wantAuth: "Bearer file-token"},
		{name: "token from env", env: map[string]string{"OFERTAS_INTERNAL_URL": srv.URL, "OFERTAS_INTERNAL_TOKEN": "env-token"}, home: t.TempDir(), wantAuth: "Bearer env-token"},
		{name: "no token", env: map[string]string{"OFERTAS_INTERNAL_URL": srv.URL}, home: t.TempDir(), wantErr: true},
		{name: "extra argument", args: []string{"x"}, env: map[string]string{"OFERTAS_INTERNAL_TOKEN": "t"}, home: t.TempDir(), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotAuth = ""
			err := runReview(context.Background(), tt.args, func(k string) string { return tt.env[k] }, tt.home, nil)
			if (err != nil) != tt.wantErr {
				t.Fatalf("runReview error = %v, wantErr %v", err, tt.wantErr)
			}
			if gotAuth != tt.wantAuth {
				t.Errorf("Authorization = %q, want %q", gotAuth, tt.wantAuth)
			}
		})
	}
}
