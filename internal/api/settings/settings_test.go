package settings_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"ofertas/internal/api/apitest"
	"ofertas/internal/config"
)

// now is the frozen clock of the tests.
var now = time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)

// settingsBody is the body of GET and PUT /api/settings.
type settingsBody struct {
	DigestEnabled    bool `json:"digest_enabled"`
	DigestHour       int  `json:"digest_hour"`
	ReviewCallsToday int  `json:"review_calls_today"`
	ReviewDailyCap   int  `json:"review_daily_cap"`
	NtfyConfigured   bool `json:"ntfy_configured"`
	DigestConfigured bool `json:"digest_configured"`
}

// errorBody is the error format of every API failure.
type errorBody struct {
	Error struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Fields  map[string]string `json:"fields"`
	} `json:"error"`
}

func newApp(t *testing.T, tweak func(*config.Config)) (*apitest.App, *apitest.Client) {
	t.Helper()
	app := apitest.NewWith(t, tweak)
	app.SetNow(func() time.Time { return now })
	return app, app.Register("Ana", "ana@example.com")
}

func TestDefaults(t *testing.T) {
	_, ana := newApp(t, nil)
	var out settingsBody
	ana.Do("GET", "/api/settings", nil, 200, &out)
	want := settingsBody{DigestEnabled: true, DigestHour: 20, ReviewCallsToday: 0, ReviewDailyCap: 60, NtfyConfigured: true}
	if out != want {
		t.Fatalf("settings = %+v, want %+v", out, want)
	}
}

func TestUpdate(t *testing.T) {
	_, ana := newApp(t, nil)
	stream := apitest.OpenStream(t, ana)

	var out settingsBody
	ana.Do("PUT", "/api/settings", map[string]any{"digest_enabled": false, "digest_hour": 7}, 200, &out)
	if out.DigestEnabled || out.DigestHour != 7 {
		t.Fatalf("after update: %+v", out)
	}
	select {
	case <-stream:
	case <-time.After(2 * time.Second):
		t.Fatal("saving did not tell the open tabs")
	}

	// a field left out is kept
	ana.Do("PUT", "/api/settings", map[string]any{"digest_enabled": true}, 200, &out)
	if !out.DigestEnabled || out.DigestHour != 7 {
		t.Fatalf("partial update: %+v", out)
	}
	ana.Do("GET", "/api/settings", nil, 200, &out)
	if !out.DigestEnabled || out.DigestHour != 7 {
		t.Fatalf("stored: %+v", out)
	}
}

func TestUpdateValidation(t *testing.T) {
	_, ana := newApp(t, nil)
	for _, hour := range []int{-1, 24} {
		var out errorBody
		if got := ana.DoRaw("PUT", "/api/settings", map[string]any{"digest_hour": hour}, &out); got != 400 {
			t.Fatalf("hour %d: status %d, want 400", hour, got)
		}
		if out.Error.Fields["digest_hour"] != "Escolha uma hora entre 0 e 23." {
			t.Errorf("hour %d: error = %+v", hour, out.Error)
		}
	}
	if got := ana.Status("PUT", "/api/settings", map[string]any{"review_daily_cap": 5}); got != 400 {
		t.Errorf("unknown field: status %d, want 400", got)
	}
}

func TestCallsTodayUsesTheLocalDay(t *testing.T) {
	app, ana := newApp(t, nil)
	// 01:00 UTC on Dec 1 is 22:00 on Nov 30 in São Paulo
	app.SetNow(func() time.Time { return time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC) })
	app.Exec(`INSERT INTO review_calls (day, calls) VALUES ('2026-11-30', 12), ('2026-12-01', 99)`)
	var out settingsBody
	ana.Do("GET", "/api/settings", nil, 200, &out)
	if out.ReviewCallsToday != 12 {
		t.Fatalf("review_calls_today = %d, want 12 (the local day is Nov 30)", out.ReviewCallsToday)
	}
}

func TestNtfyTest(t *testing.T) {
	app, ana := newApp(t, nil)
	var out map[string]bool
	ana.Do("POST", "/api/settings/ntfy-test", nil, 200, &out)
	pushes := app.Pushes().All()
	if !out["ok"] || len(pushes) != 1 || pushes[0].Title != "Teste do ofertas.app" {
		t.Fatalf("out = %v, pushes = %+v", out, pushes)
	}

	app.Pushes().Fail(errors.New("ntfy down"))
	var bad errorBody
	if got := ana.DoRaw("POST", "/api/settings/ntfy-test", nil, &bad); got != 502 {
		t.Fatalf("failing push: status %d, want 502", got)
	}
	if bad.Error.Message != "Não foi possível enviar a notificação de teste." {
		t.Errorf("message = %q", bad.Error.Message)
	}
}

func TestNtfyTestWithoutNtfy(t *testing.T) {
	_, ana := newApp(t, func(c *config.Config) { c.NtfyTopic = "" })
	var cfg settingsBody
	ana.Do("GET", "/api/settings", nil, 200, &cfg)
	if cfg.NtfyConfigured {
		t.Error("ntfy_configured = true without a topic")
	}
	var out errorBody
	if got := ana.DoRaw("POST", "/api/settings/ntfy-test", nil, &out); got != 409 {
		t.Fatalf("status %d, want 409", got)
	}
	if out.Error.Message != "As notificações não estão configuradas neste servidor." {
		t.Errorf("message = %q", out.Error.Message)
	}
}

func TestNeedsLogin(t *testing.T) {
	anon := apitest.New(t).Anon()
	for _, r := range [][2]string{{"GET", "/api/settings"}, {"PUT", "/api/settings"}, {"POST", "/api/settings/ntfy-test"}} {
		if got := anon.Status(r[0], r[1], nil); got != 401 {
			t.Errorf("%s %s: status %d, want 401", r[0], r[1], got)
		}
	}
}

func TestReviewState(t *testing.T) {
	type body struct {
		State      string  `json:"state"`
		ResumesAt  *string `json:"resumes_at"`
		CallsToday int     `json:"calls_today"`
		DailyCap   int     `json:"daily_cap"`
	}
	str := func(s string) *string { return &s }
	tests := []struct {
		name  string
		setup []string
		want  body
	}{
		{name: "working", want: body{State: "ok", DailyCap: 60}},
		{
			name:  "daily cap used up: back at the next local midnight",
			setup: []string{`INSERT INTO review_calls (day, calls) VALUES ('2026-11-30', 60)`},
			want:  body{State: "cap", ResumesAt: str("2026-12-01T03:00:00Z"), CallsToday: 60, DailyCap: 60},
		},
		{
			name: "plan limit with a reset time",
			setup: []string{`INSERT INTO settings (key, value) VALUES ('review_paused_until', '2026-11-30T18:40:00Z'),
				('review_paused_at', '2026-11-30T14:00:00Z')`},
			want: body{State: "plan_limit", ResumesAt: str("2026-11-30T18:40:00Z"), DailyCap: 60},
		},
		{
			name:  "plan limit without a reset time",
			setup: []string{`INSERT INTO settings (key, value) VALUES ('review_paused_until', ''), ('review_paused_at', '2026-11-30T14:00:00Z')`},
			want:  body{State: "plan_limit", DailyCap: 60},
		},
		{
			name: "a reset time that already passed is not a pause any more",
			setup: []string{`INSERT INTO settings (key, value) VALUES ('review_paused_until', '2026-11-30T14:30:00Z'),
				('review_paused_at', '2026-11-30T12:00:00Z')`},
			want: body{State: "ok", DailyCap: 60},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, ana := newApp(t, nil)
			for _, q := range tt.setup {
				app.Exec(q)
			}
			var got body
			ana.Do("GET", "/api/review", nil, 200, &got)
			if got.State != tt.want.State || got.CallsToday != tt.want.CallsToday || got.DailyCap != tt.want.DailyCap ||
				(got.ResumesAt == nil) != (tt.want.ResumesAt == nil) ||
				(got.ResumesAt != nil && *got.ResumesAt != *tt.want.ResumesAt) {
				t.Errorf("review = %+v (resumes %v), want %+v (resumes %v)", got, deref(got.ResumesAt), tt.want, deref(tt.want.ResumesAt))
			}
		})
	}
}

// deref shows a *string in a failure message.
func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

// withDigest turns the digest on in a test app.
func withDigest(c *config.Config) {
	c.SMTPAddr, c.SMTPUser, c.SMTPPassword, c.DigestTo, c.DigestFrom = "smtp.example:587", "resend", "k", "eu@example.com", "Ofertas <ofertas@example.com>"
}

func TestDigestTest(t *testing.T) {
	app, ana := newApp(t, withDigest)
	var out map[string]bool
	ana.Do("POST", "/api/settings/digest-test", nil, 200, &out)
	subjects := app.Mails().Subjects()
	if !out["ok"] || len(subjects) != 1 || !strings.HasPrefix(subjects[0], "[Teste] Ofertas de hoje") {
		t.Fatalf("out = %v, subjects = %q", out, subjects)
	}

	app.Mails().Fail(errors.New("smtp down"))
	var bad errorBody
	if got := ana.DoRaw("POST", "/api/settings/digest-test", nil, &bad); got != 502 {
		t.Fatalf("failing send: status %d, want 502", got)
	}
	if bad.Error.Message != "Não foi possível enviar o resumo de teste." {
		t.Errorf("message = %q", bad.Error.Message)
	}
}

func TestDigestTestWithoutDigest(t *testing.T) {
	_, ana := newApp(t, nil)
	var out errorBody
	if got := ana.DoRaw("POST", "/api/settings/digest-test", nil, &out); got != 409 {
		t.Fatalf("status %d, want 409", got)
	}
	if out.Error.Message != "O resumo por e-mail não está configurado neste servidor." {
		t.Errorf("message = %q", out.Error.Message)
	}
}
