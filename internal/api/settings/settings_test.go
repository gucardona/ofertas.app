package settings_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"ofertas/internal/api/apitest"
	"ofertas/internal/config"
)

// now is the frozen clock of the tests.
var now = time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)

// settingsBody is the body of GET and PUT /api/settings.
type settingsBody struct {
	DigestEnabled    bool    `json:"digest_enabled"`
	DigestHour       int     `json:"digest_hour"`
	DigestTo         string  `json:"digest_to"`
	AccountEmail     string  `json:"account_email"`
	PushTopic        *string `json:"push_topic"`
	NtfyServer       string  `json:"ntfy_server"`
	ReviewCallsToday int     `json:"review_calls_today"`
	ReviewDailyCap   int     `json:"review_daily_cap"`
	DigestConfigured bool    `json:"digest_configured"`
	EndedTTLDays     int     `json:"ended_ttl_days"`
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
	if out.PushTopic == nil || len(*out.PushTopic) != 43 {
		t.Fatalf("push_topic = %v, want the code made at sign-up (32 bytes in base64)", out.PushTopic)
	}
	out.PushTopic = nil
	want := settingsBody{DigestEnabled: true, DigestHour: 20, AccountEmail: "ana@example.com", NtfyServer: "https://ntfy.test",
		ReviewDailyCap: 60, EndedTTLDays: 3}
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

// TestEndedTTLDays checks the ended-deal limit: 3 days by default, saved with the other settings, 0 allowed (never
// hide), a field left out keeps it, and it belongs to each person.
func TestEndedTTLDays(t *testing.T) {
	app, ana := newApp(t, nil)
	bia := app.SecondUser()
	var out settingsBody
	ana.Do("PUT", "/api/settings", map[string]any{"ended_ttl_days": 15}, 200, &out)
	if out.EndedTTLDays != 15 {
		t.Fatalf("after update: ended_ttl_days = %d, want 15", out.EndedTTLDays)
	}
	ana.Do("PUT", "/api/settings", map[string]any{"digest_hour": 9}, 200, &out)
	if out.EndedTTLDays != 15 {
		t.Errorf("a field left out changed the limit to %d", out.EndedTTLDays)
	}
	ana.Do("PUT", "/api/settings", map[string]any{"ended_ttl_days": 0}, 200, &out)
	ana.Do("GET", "/api/settings", nil, 200, &out)
	if out.EndedTTLDays != 0 {
		t.Errorf("stored limit = %d, want 0 (never hide)", out.EndedTTLDays)
	}
	bia.Do("GET", "/api/settings", nil, 200, &out)
	if out.EndedTTLDays != 3 {
		t.Errorf("Bia's limit = %d, want her own default 3", out.EndedTTLDays)
	}
}

// TestEndedTTLDaysAcceptsTheEdges checks that 0 and 30, the ends of the range, are saved through PUT.
func TestEndedTTLDaysAcceptsTheEdges(t *testing.T) {
	_, ana := newApp(t, nil)
	for _, days := range []int{30, 0} {
		var out settingsBody
		ana.Do("PUT", "/api/settings", map[string]any{"ended_ttl_days": days}, 200, &out)
		if out.EndedTTLDays != days {
			t.Errorf("PUT %d: answered %d", days, out.EndedTTLDays)
		}
		ana.Do("GET", "/api/settings", nil, 200, &out)
		if out.EndedTTLDays != days {
			t.Errorf("PUT %d: stored %d", days, out.EndedTTLDays)
		}
	}
}

// TestEndedTTLDaysValidation checks that a limit outside 0 to 30 is a field error and changes nothing.
func TestEndedTTLDaysValidation(t *testing.T) {
	_, ana := newApp(t, nil)
	for _, days := range []int{-1, 31} {
		var out errorBody
		if got := ana.DoRaw("PUT", "/api/settings", map[string]any{"ended_ttl_days": days}, &out); got != 400 {
			t.Fatalf("days %d: status %d, want 400", days, got)
		}
		if out.Error.Fields["ended_ttl_days"] != "Escolha entre 0 e 30 dias." {
			t.Errorf("days %d: error = %+v", days, out.Error)
		}
	}
	var got settingsBody
	ana.Do("GET", "/api/settings", nil, 200, &got)
	if got.EndedTTLDays != 3 {
		t.Errorf("limit = %d after refused updates, want 3", got.EndedTTLDays)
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
	var mine settingsBody
	ana.Do("GET", "/api/settings", nil, 200, &mine)
	if got := app.Pushes().Topics(); len(got) != 1 || mine.PushTopic == nil || got[0] != *mine.PushTopic {
		t.Fatalf("test push went to %q, want the caller's own push code", got)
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
	_, ana := newApp(t, func(c *config.Config) { c.NtfyServer = "" })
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
	for _, r := range [][2]string{{"GET", "/api/settings"}, {"PUT", "/api/settings"}, {"POST", "/api/settings/ntfy-test"},
		{"POST", "/api/settings/digest-test"}, {"POST", "/api/settings/push-topic/rotate"}} {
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
	if got := app.Mails().Recipients(); len(got) != 1 || got[0] != "ana@example.com" {
		t.Fatalf("test digest went to %q, want the account e-mail", got)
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

func TestUpdateDigestTo(t *testing.T) {
	tests := []struct {
		name, give, want string
		wantStatus       int
	}{
		{"plain address", "compras@example.com", "compras@example.com", 200},
		{"display name is dropped", "Ana Souza <compras@example.com>", "compras@example.com", 200},
		{"empty clears", "", "", 200},
		{"not an address", "compras", "", 400},
		{"two addresses", "a@example.com, b@example.com", "", 400},
		{"line break", "a@example.com\r\nBcc: x@example.com", "", 400},
		{"too long", strings.Repeat("a", 250) + "@example.com", "", 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ana := newApp(t, nil)
			var out errorBody
			var ok settingsBody
			status := ana.DoRaw("PUT", "/api/settings", map[string]any{"digest_to": "antes@example.com"}, &ok)
			if status != 200 {
				t.Fatalf("setup: status %d", status)
			}
			var raw map[string]any
			status = ana.DoRaw("PUT", "/api/settings", map[string]any{"digest_to": tt.give}, &raw)
			if status != tt.wantStatus {
				t.Fatalf("status %d, want %d; body %v", status, tt.wantStatus, raw)
			}
			ana.Do("GET", "/api/settings", nil, 200, &ok)
			if tt.wantStatus == 200 {
				if ok.DigestTo != tt.want {
					t.Errorf("digest_to = %q, want %q", ok.DigestTo, tt.want)
				}
				return
			}
			_ = ana.DoRaw("PUT", "/api/settings", map[string]any{"digest_to": tt.give}, &out)
			if out.Error.Fields["digest_to"] != "Informe um e-mail válido." {
				t.Errorf("error = %+v", out.Error)
			}
			if ok.DigestTo != "antes@example.com" {
				t.Errorf("digest_to = %q after a rejected value, want it kept", ok.DigestTo)
			}
		})
	}
}

// pushTopicOf returns the caller's push code from GET /api/settings, "" when null.
func pushTopicOf(t *testing.T, c *apitest.Client) string {
	t.Helper()
	var out settingsBody
	c.Do("GET", "/api/settings", nil, 200, &out)
	if out.PushTopic == nil {
		return ""
	}
	return *out.PushTopic
}

func TestSettingsArePerUser(t *testing.T) {
	app, ana := newApp(t, nil)
	bia := app.SecondUser()
	anaTopic, biaTopic := pushTopicOf(t, ana), pushTopicOf(t, bia)
	if anaTopic == "" || biaTopic == "" || anaTopic == biaTopic {
		t.Fatalf("push codes: %q and %q, want two different ones", anaTopic, biaTopic)
	}

	bia.Do("PUT", "/api/settings", map[string]any{"digest_enabled": false, "digest_hour": 6, "digest_to": "bia@trabalho.example"}, 200, nil)
	var a, b settingsBody
	ana.Do("GET", "/api/settings", nil, 200, &a)
	bia.Do("GET", "/api/settings", nil, 200, &b)
	if !a.DigestEnabled || a.DigestHour != 20 || a.DigestTo != "" {
		t.Errorf("Ana's settings changed by Bia's update: %+v", a)
	}
	if b.DigestEnabled || b.DigestHour != 6 || b.DigestTo != "bia@trabalho.example" || b.AccountEmail != "segunda@example.com" {
		t.Errorf("Bia's settings = %+v", b)
	}

	var rot map[string]string
	bia.Do("POST", "/api/settings/push-topic/rotate", nil, 200, &rot)
	if rot["push_topic"] == "" || rot["push_topic"] == biaTopic || len(rot["push_topic"]) != 43 {
		t.Errorf("rotate returned %q", rot["push_topic"])
	}
	if got := pushTopicOf(t, bia); got != rot["push_topic"] {
		t.Errorf("Bia's stored code = %q, want the rotated one", got)
	}
	if got := pushTopicOf(t, ana); got != anaTopic {
		t.Errorf("Ana's code changed by Bia's rotate: %q", got)
	}

	// the code of one person never shows up in the answers to the other
	var raw map[string]any
	ana.Do("GET", "/api/settings", nil, 200, &raw)
	if strings.Contains(fmt.Sprint(raw), biaTopic) || strings.Contains(fmt.Sprint(raw), rot["push_topic"]) {
		t.Error("Ana's settings show Bia's push code")
	}
}

func TestRotateCreatesACodeWhenThereIsNone(t *testing.T) {
	app, ana := newApp(t, nil)
	app.Exec(`UPDATE users SET push_topic = NULL`)
	if got := pushTopicOf(t, ana); got != "" {
		t.Fatalf("push_topic = %q, want null", got)
	}
	var rot map[string]string
	ana.Do("POST", "/api/settings/push-topic/rotate", nil, 200, &rot)
	if len(rot["push_topic"]) != 43 || pushTopicOf(t, ana) != rot["push_topic"] {
		t.Errorf("rotate = %v", rot)
	}
}

func TestNtfyTestWithoutACode(t *testing.T) {
	app, ana := newApp(t, nil)
	app.Exec(`UPDATE users SET push_topic = NULL`)
	var out errorBody
	if got := ana.DoRaw("POST", "/api/settings/ntfy-test", nil, &out); got != 409 {
		t.Fatalf("status %d, want 409", got)
	}
	if out.Error.Message != "Você ainda não tem um código de notificação." {
		t.Errorf("message = %q", out.Error.Message)
	}
	if n := len(app.Pushes().All()); n != 0 {
		t.Errorf("pushes = %d, want 0", n)
	}
}

func TestTestSendsGoToTheCaller(t *testing.T) {
	app, ana := newApp(t, withDigest)
	bia := app.SecondUser()
	bia.Do("PUT", "/api/settings", map[string]any{"digest_to": "bia@trabalho.example"}, 200, nil)
	bia.Do("POST", "/api/settings/ntfy-test", nil, 200, nil)
	bia.Do("POST", "/api/settings/digest-test", nil, 200, nil)
	if got := app.Pushes().Topics(); len(got) != 1 || got[0] != pushTopicOf(t, bia) {
		t.Errorf("push topics = %q, want Bia's code only", got)
	}
	if got := app.Mails().Recipients(); len(got) != 1 || got[0] != "bia@trabalho.example" {
		t.Errorf("recipients = %q, want Bia's digest_to", got)
	}
	ana.Do("POST", "/api/settings/digest-test", nil, 200, nil)
	if got := app.Mails().Recipients(); len(got) != 2 || got[1] != "ana@example.com" {
		t.Errorf("recipients = %q, want Ana's account e-mail second", got)
	}
}

func TestTestSendsAreLimitedPerUser(t *testing.T) {
	for _, route := range []string{"/api/settings/ntfy-test", "/api/settings/digest-test", "/api/settings/push-topic/rotate"} {
		t.Run(route, func(t *testing.T) {
			app, ana := newApp(t, withDigest)
			bia := app.SecondUser()
			for i := 0; i < 3; i++ {
				ana.Do("POST", route, nil, 200, nil)
			}
			var out errorBody
			if got := ana.DoRaw("POST", route, nil, &out); got != 429 {
				t.Fatalf("4th call: status %d, want 429", got)
			}
			if out.Error.Code != "rate_limited" || out.Error.Message != "Muitas tentativas. Tente de novo em uma hora." {
				t.Errorf("error = %+v", out.Error)
			}
			bia.Do("POST", route, nil, 200, nil) // Bia has her own count
			app.SetNow(func() time.Time { return now.Add(61 * time.Minute) })
			ana.Do("POST", route, nil, 200, nil) // an hour later Ana can go on
		})
	}
}

func TestTestSendLimitsArePerAction(t *testing.T) {
	_, ana := newApp(t, withDigest)
	for i := 0; i < 3; i++ {
		ana.Do("POST", "/api/settings/ntfy-test", nil, 200, nil)
	}
	var out errorBody
	if got := ana.DoRaw("POST", "/api/settings/ntfy-test", nil, &out); got != 429 {
		t.Fatalf("4th ntfy-test: status %d, want 429", got)
	}
	// the used-up action must not block the others
	ana.Do("POST", "/api/settings/digest-test", nil, 200, nil)
	ana.Do("POST", "/api/settings/push-topic/rotate", nil, 200, nil)
}

func TestConcurrentRotateLeavesOneOfTheReturnedCodes(t *testing.T) {
	_, ana := newApp(t, nil)
	codes := make([]string, 2)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out struct {
				PushTopic string `json:"push_topic"`
			}
			if got := ana.DoRaw("POST", "/api/settings/push-topic/rotate", nil, &out); got != 200 {
				t.Errorf("rotate %d: status %d, want 200", i, got)
			}
			codes[i] = out.PushTopic
		}()
	}
	wg.Wait()
	var s settingsBody
	ana.Do("GET", "/api/settings", nil, 200, &s)
	if codes[0] == codes[1] || codes[0] == "" || s.PushTopic == nil || (*s.PushTopic != codes[0] && *s.PushTopic != codes[1]) {
		t.Fatalf("stored %v, returned %q: the stored code must be one of the two returned", s.PushTopic, codes)
	}
}
