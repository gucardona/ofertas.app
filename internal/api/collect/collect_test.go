package collect

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ofertas/internal/api/httpx"
	"ofertas/internal/radar"
)

// fakeCollector answers Status and RunNow with canned values and counts the RunNow calls.
type fakeCollector struct {
	status  radar.Status
	looping bool
	runErr  error
	runs    int
	// cfg is the canned fetch configuration, cfgErr the error Config returns.
	cfg    radar.CollectConfig
	cfgErr error
	wakes  int
}

// Status returns the canned status.
func (f *fakeCollector) Status() (radar.Status, bool) { return f.status, f.looping }

// RunNow counts the call and returns the canned error.
func (f *fakeCollector) RunNow() error { f.runs++; return f.runErr }

// Config returns the canned configuration.
func (f *fakeCollector) Config(context.Context) (radar.CollectConfig, error) { return f.cfg, f.cfgErr }

// Wake counts the call.
func (f *fakeCollector) Wake() { f.wakes++ }

// serve runs one request through the handler h of a Handler over c.
func serve(t *testing.T, c Collector, method string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	h := New(&httpx.Env{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}, c)
	fn := h.get
	if method == http.MethodPost {
		fn = h.run
	}
	rec := httptest.NewRecorder()
	h.Handle(fn).ServeHTTP(rec, httptest.NewRequest(method, "/api/collect", nil))
	var body map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("body %q: %v", rec.Body.String(), err)
		}
	}
	return rec, body
}

func TestGet(t *testing.T) {
	t.Parallel()
	last := time.Date(2026, 11, 30, 17, 40, 0, 0, time.UTC)
	tests := []struct {
		name string
		give *fakeCollector
		want map[string]any
	}{
		{
			name: "idle",
			give: &fakeCollector{looping: true, status: radar.Status{LastRunAt: last, NextRunAt: last.Add(5 * time.Minute)}},
			want: map[string]any{"enabled": true, "running": false, "last_run_at": "2026-11-30T17:40:00Z", "next_run_at": "2026-11-30T17:45:00Z"},
		},
		{
			name: "first round running",
			give: &fakeCollector{looping: true, status: radar.Status{Running: true}},
			want: map[string]any{"enabled": true, "running": true, "last_run_at": nil, "next_run_at": nil},
		},
		{
			name: "collection off",
			give: &fakeCollector{},
			want: map[string]any{"enabled": false, "running": false, "last_run_at": nil, "next_run_at": nil},
		},
		{
			name: "paused, every 90 seconds rounds up",
			give: &fakeCollector{looping: true, cfg: radar.CollectConfig{Paused: true, Interval: 90 * time.Second}},
			want: map[string]any{"enabled": true, "paused": true, "interval_minutes": float64(2)},
		},
		{
			name: "every 30 minutes",
			give: &fakeCollector{looping: true, cfg: radar.CollectConfig{Interval: 30 * time.Minute}},
			want: map[string]any{"paused": false, "interval_minutes": float64(30)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec, body := serve(t, tt.give, http.MethodGet)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			for k, v := range tt.want {
				if body[k] != v {
					t.Errorf("%s = %v, want %v", k, body[k], v)
				}
			}
		})
	}
}

func TestRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		give        error
		wantStatus  int
		wantMessage string
	}{
		{name: "started", wantStatus: http.StatusAccepted},
		{name: "too soon", give: radar.ErrTooSoon, wantStatus: http.StatusTooManyRequests, wantMessage: "Aguarde um minuto para buscar de novo."},
		{name: "collection off", give: radar.ErrNotRunning, wantStatus: http.StatusConflict, wantMessage: "A busca automática está desligada neste servidor."},
		{name: "paused", give: radar.ErrPaused, wantStatus: http.StatusConflict, wantMessage: "As buscas estão pausadas."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := &fakeCollector{looping: true, runErr: tt.give}
			rec, body := serve(t, c, http.MethodPost)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if c.runs != 1 {
				t.Errorf("RunNow calls = %d, want 1", c.runs)
			}
			if tt.wantMessage != "" {
				msg, _ := body["error"].(map[string]any)["message"].(string)
				if msg != tt.wantMessage {
					t.Errorf("message = %q, want %q", msg, tt.wantMessage)
				}
			}
		})
	}
}
