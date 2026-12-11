package collect_test

import (
	"testing"
	"time"

	"ofertas/internal/api/apitest"
	"ofertas/internal/config"
)

// collectConfig is the body of GET /api/collect, as far as the configuration goes.
type collectConfig struct {
	Paused          bool `json:"paused"`
	IntervalMinutes int  `json:"interval_minutes"`
}

// errBody is the error body of the API.
type errBody struct {
	Error struct {
		Message string            `json:"message"`
		Fields  map[string]string `json:"fields"`
	} `json:"error"`
}

// newApp starts an app with a five minute default interval, the administrator Ana and the invited Bia.
func newApp(t *testing.T) (app *apitest.App, ana, bia *apitest.Client) {
	t.Helper()
	app = apitest.NewWith(t, func(c *config.Config) { c.PollInterval = 5 * time.Minute })
	ana = app.Register("Ana", "ana@example.com")
	bia = app.Register("Bia", "bia@example.com")
	return app, ana, bia
}

// TestConfigAdminOnly checks that only the administrator changes the configuration, that the invited person sees
// it, and that nothing changes after a refusal.
func TestConfigAdminOnly(t *testing.T) {
	t.Parallel()
	app, ana, bia := newApp(t)

	var got collectConfig
	bia.Do("GET", "/api/collect", nil, 200, &got)
	if got.Paused || got.IntervalMinutes != 5 {
		t.Fatalf("GET before = %+v, want running every 5 minutes", got)
	}
	if status := bia.Status("PUT", "/api/collect/config", map[string]any{"paused": true}); status != 403 {
		t.Fatalf("PUT by an invited person = %d, want 403", status)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM settings WHERE key IN ('collect_paused', 'poll_interval_minutes')`); n != 0 {
		t.Fatalf("a refused PUT stored %d settings", n)
	}

	ana.Do("PUT", "/api/collect/config", map[string]any{"paused": true, "interval_minutes": 30}, 200, nil)
	bia.Do("GET", "/api/collect", nil, 200, &got)
	if !got.Paused || got.IntervalMinutes != 30 {
		t.Errorf("GET after = %+v, want paused every 30 minutes", got)
	}
}

// TestConfigAdminFromTheDatabase checks that the role is read on every request: a person who is no longer
// the administrator is refused at once.
func TestConfigAdminFromTheDatabase(t *testing.T) {
	t.Parallel()
	app, ana, _ := newApp(t)
	app.Exec(`UPDATE users SET is_admin = 0 WHERE id = ?`, ana.User.ID)
	if status := ana.Status("PUT", "/api/collect/config", map[string]any{"paused": true}); status != 403 {
		t.Errorf("PUT after losing the role = %d, want 403", status)
	}
}

// TestConfigPartial checks that a field left out keeps its value.
func TestConfigPartial(t *testing.T) {
	t.Parallel()
	_, ana, _ := newApp(t)
	var got collectConfig
	ana.Do("PUT", "/api/collect/config", map[string]any{"interval_minutes": 15}, 200, &got)
	if got.Paused || got.IntervalMinutes != 15 {
		t.Fatalf("after the interval = %+v", got)
	}
	ana.Do("PUT", "/api/collect/config", map[string]any{"paused": true}, 200, &got)
	if !got.Paused || got.IntervalMinutes != 15 {
		t.Fatalf("after the pause = %+v, want the interval kept", got)
	}
	ana.Do("PUT", "/api/collect/config", map[string]any{}, 200, &got)
	if !got.Paused || got.IntervalMinutes != 15 {
		t.Errorf("after an empty body = %+v, want nothing changed", got)
	}
}

// TestConfigValidation checks the interval range and the refusal of unknown fields.
func TestConfigValidation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		give map[string]any
		want int
		// wantField is whether the answer names interval_minutes.
		wantField bool
	}{
		{"one minute", map[string]any{"interval_minutes": 1}, 200, false},
		{"a day", map[string]any{"interval_minutes": 1440}, 200, false},
		{"zero", map[string]any{"interval_minutes": 0}, 400, true},
		{"negative", map[string]any{"interval_minutes": -5}, 400, true},
		{"over a day", map[string]any{"interval_minutes": 1441}, 400, true},
		{"not a number", map[string]any{"interval_minutes": "5"}, 400, false},
		{"unknown field", map[string]any{"mode": "fast"}, 400, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			app, ana, _ := newApp(t)
			var e errBody
			if status := ana.DoRaw("PUT", "/api/collect/config", tt.give, &e); status != tt.want {
				t.Fatalf("status = %d, want %d", status, tt.want)
			}
			if tt.wantField {
				if got := e.Error.Fields["interval_minutes"]; got != "Escolha entre 1 e 1440 minutos." {
					t.Errorf("field error = %q", got)
				}
			}
			if tt.want == 400 {
				if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM settings WHERE key = 'poll_interval_minutes'`); n != 0 {
					t.Errorf("a refused PUT stored the interval")
				}
			}
		})
	}
}

// TestConfigInvalidKeepsPause checks that a refused request changes none of its fields.
func TestConfigInvalidKeepsPause(t *testing.T) {
	t.Parallel()
	_, ana, _ := newApp(t)
	if status := ana.Status("PUT", "/api/collect/config", map[string]any{"paused": true, "interval_minutes": 0}); status != 400 {
		t.Fatalf("status = %d, want 400", status)
	}
	var got collectConfig
	ana.Do("GET", "/api/collect", nil, 200, &got)
	if got.Paused {
		t.Error("the pause was stored although the request was refused")
	}
}

// TestConfigNotifiesEveryone checks that a change reaches the open tabs of the other people.
func TestConfigNotifiesEveryone(t *testing.T) {
	t.Parallel()
	_, ana, bia := newApp(t)
	lines := apitest.OpenStream(t, bia)
	ana.Do("PUT", "/api/collect/config", map[string]any{"paused": true}, 200, nil)
	select {
	case l := <-lines:
		if l != `data: {"type":"changed"}` {
			t.Errorf("first line = %q, want the change notice", l)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the other person's tab was not told")
	}
}
