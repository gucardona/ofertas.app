// Package apitest is the HTTP test harness shared by the tests of every area: a real server on httptest,
// a client with a cookie jar and the helpers that more than one area uses.
package apitest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
	_ "time/tzdata" //nolint:revive // moved unchanged, see docs/security.md

	"golang.org/x/crypto/bcrypt"

	"ofertas/internal/api"
	"ofertas/internal/api/auth"
	"ofertas/internal/config"
	"ofertas/internal/db"
	"ofertas/internal/events"
	"ofertas/internal/notify"
	"ofertas/internal/radar"
	"ofertas/internal/testutil"
)

// InternalToken is the token of the internal listener every test app is configured with.
const InternalToken = "test-internal-token-0123456789abcdef"

// ntfyServer is the ntfy server every test app is configured with; nothing is sent to it, Pushes stands in.
const ntfyServer = "https://ntfy.test"

// init lowers the bcrypt cost so sign-ups in tests are fast.
func init() { auth.BcryptCost = bcrypt.MinCost }

// App is a running server on httptest with its own database.
type App struct {
	t        *testing.T
	srv      *httptest.Server
	internal *httptest.Server
	s        *api.Server
	pushes   *Pushes
	mails    *Mails
	channels *channels
	radar    *radar.Radar
}

// Mails is the e-mail stand-in of a test app: it records every message, or fails when told to.
type Mails struct {
	mu      sync.Mutex
	to      []string
	subject []string
	html    []string
	err     error
}

// Send records the message and its recipient, or returns the error set with Fail.
func (m *Mails) Send(to, subject, htmlBody, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	m.to = append(m.to, to)
	m.subject = append(m.subject, subject)
	m.html = append(m.html, htmlBody)
	return nil
}

// Subjects returns the subjects of the messages recorded so far.
func (m *Mails) Subjects() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.subject...)
}

// Recipients returns the addresses of the messages recorded so far, in the order of Subjects.
func (m *Mails) Recipients() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.to...)
}

// Fail makes every later send fail with err; nil makes them work again.
func (m *Mails) Fail(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.err = err
}

// Pushes is the ntfy stand-in of a test app: it records every push, or fails when told to.
type Pushes struct {
	mu     sync.Mutex
	list   []notify.Push
	topics []string
	err    error
}

// Send records p and the topic it went to, or returns the error set with Fail.
func (p *Pushes) Send(_ context.Context, topic string, push notify.Push) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return p.err
	}
	p.list = append(p.list, push)
	p.topics = append(p.topics, topic)
	return nil
}

// Topics returns the ntfy topics of the pushes recorded so far, in the order of All.
func (p *Pushes) Topics() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.topics...)
}

// All returns the pushes recorded so far.
func (p *Pushes) All() []notify.Push {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]notify.Push(nil), p.list...)
}

// Fail makes every later push fail with err; nil makes them work again.
func (p *Pushes) Fail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err = err
}

// channels is the set of Telegram handles the fake channel check accepts.
type channels struct {
	mu    sync.Mutex
	known map[string]bool
	calls map[string]int
}

// check accepts only the handles added with AddChannel, so no test reaches t.me. It counts the calls per handle.
func (c *channels) check(_ context.Context, handle string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls[handle]++
	if !c.known[handle] {
		return errors.New("no public preview")
	}
	return nil
}

// New starts an App with the default configuration.
func New(t *testing.T) *App { return NewWith(t, nil) }

// NewWith lets a test tweak the configuration (dev mode, backup directory...) before the server starts.
func NewWith(t *testing.T, tweak func(*config.Config)) *App {
	t.Helper()
	d, err := db.Open(filepath.Join(testutil.TempDir(t), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	cfg := config.Config{Location: loc, CookieSecure: false, BackupDir: filepath.Join(testutil.TempDir(t), "backups"), BackupKeep: 3,
		InternalToken: InternalToken, NtfyServer: ntfyServer, ReviewDailyCap: 60}
	if tweak != nil {
		tweak(&cfg)
	}
	bus := events.New()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &App{t: t, pushes: &Pushes{}, mails: &Mails{}, channels: &channels{known: map[string]bool{}, calls: map[string]int{}}}
	r := &radar.Radar{DB: d, Cfg: cfg, Log: log, Now: func() time.Time { return a.s.Now() }}
	if cfg.NtfyServer != "" { // like main: no server, no pushes
		r.Ntfy = a.pushes
	}
	if cfg.DigestEnabled() { // like main: no SMTP settings, no digest
		r.Mailer = a.mails
	}
	a.radar = r
	a.s = api.New(d, cfg, bus, log, api.WithRadar(r), api.WithChannelCheck(a.channels.check))
	spa := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>spa</title>")}}
	a.srv = httptest.NewServer(a.s.Routes(spa))
	a.internal = httptest.NewServer(a.s.InternalRoutes())
	t.Cleanup(func() { a.srv.Close(); a.internal.Close(); d.Close() }) //nolint:errcheck,gosec // moved unchanged, see docs/security.md
	return a
}

// Mails returns the e-mails the app sent.
func (a *App) Mails() *Mails { return a.mails }

// Radar returns the app's radar, so a test can run a fetch round by hand.
func (a *App) Radar() *radar.Radar { return a.radar }

// Pushes returns the recorder that stands in for ntfy.
func (a *App) Pushes() *Pushes { return a.pushes }

// AddChannel makes the fake channel check accept the Telegram handle.
func (a *App) AddChannel(handle string) {
	a.channels.mu.Lock()
	defer a.channels.mu.Unlock()
	a.channels.known[handle] = true
}

// ChannelChecks returns how many times the app asked the fake channel check about the Telegram handle.
func (a *App) ChannelChecks(handle string) int {
	a.channels.mu.Lock()
	defer a.channels.mu.Unlock()
	return a.channels.calls[handle]
}

// Exec runs a statement on the app's database, for the rows a test needs to start from.
func (a *App) Exec(query string, args ...any) {
	a.t.Helper()
	if _, err := a.s.DB.Exec(query, args...); err != nil {
		a.t.Fatalf("exec %q: %v", query, err)
	}
}

// Internal makes a request to the internal listener with the bearer token ("" sends no Authorization header) and
// returns the status; out (if not nil) receives the JSON body.
func (a *App) Internal(token, method, path string, body any, out any) int {
	a.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, a.internal.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck,gosec // test helper
	raw, _ := io.ReadAll(res.Body)
	if out != nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, out)
	}
	return res.StatusCode
}

// Client is an HTTP client with its own cookie jar, signed in as one user.
type Client struct {
	app  *App
	http *http.Client
	User struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Email string `json:"email"`
	}
}

// Anon returns a client with no session.
func (a *App) Anon() *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{app: a, http: &http.Client{Jar: serverClockJar{jar}}}
}

// serverClockJar keeps cookies without their expiry date. Tests freeze the server clock (Env.Now) in the past,
// so the session cookie's Expires is computed from that frozen date, while the standard jar compares it with
// the real clock and silently drops it once it is more than 30 days old. The server still checks the session
// against its own clock. Deletions (logout: an empty value or an expiry in the past) still go through.
type serverClockJar struct{ http.CookieJar }

// SetCookies stores the cookies, except a session cookie that has already expired by the real clock.
func (j serverClockJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	for _, c := range cookies {
		if c.Value != "" && c.MaxAge >= 0 {
			c.Expires = time.Time{}
		}
	}
	j.CookieJar.SetCookies(u, cookies)
}

// NewInvite stores a single-use invite code valid for an hour and returns it.
func (a *App) NewInvite() string {
	a.t.Helper()
	code, _, err := auth.CreateInvite(context.Background(), a.s.DB, a.s.Now(), time.Hour)
	if err != nil {
		a.t.Fatal(err)
	}
	return code
}

// Register creates a user and keeps the session cookie. The first user signs up with no code and becomes the
// administrator; every later one gets a fresh single-use invite, as in production.
func (a *App) Register(name, email string) *Client {
	a.t.Helper()
	body := map[string]string{"name": name, "email": email, "password": "senha-segura"}
	if CountRows(a.t, a, `SELECT COUNT(*) FROM users`) > 0 {
		body["inviteCode"] = a.NewInvite()
	}
	c := a.Anon()
	c.Do("POST", "/api/auth/register", body, 201, &c.User)
	return c
}

// SecondUser registers another account through a single-use invite and returns its client. Call it after the
// first account exists, so the second one is a plain, invited user and not the administrator.
func (a *App) SecondUser() *Client {
	a.t.Helper()
	return a.Register("Segunda Pessoa", "segunda@example.com")
}

// DoRaw makes the request and returns the status without asserting it; out (if not nil) receives the JSON body.
func (c *Client) DoRaw(method, path string, body any, out any) int {
	c.app.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.app.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.app.t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck,gosec // moved unchanged, see docs/security.md
	raw, _ := io.ReadAll(res.Body)
	if out != nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, out)
	}
	return res.StatusCode
}

// Do makes the request, checks the status and decodes the response into out (if not nil).
func (c *Client) Do(method, path string, body any, wantStatus int, out any) {
	c.app.t.Helper()
	var raw json.RawMessage
	status := c.DoRaw(method, path, body, &raw)
	if status != wantStatus {
		c.app.t.Fatalf("%s %s: status %d, want %d; body: %s", method, path, status, wantStatus, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			c.app.t.Fatalf("%s %s: decode: %v; body: %s", method, path, err, raw)
		}
	}
}

// Status makes a JSON request and returns only the status code.
func (c *Client) Status(method, path string, body any) int {
	c.app.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.app.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.app.t.Fatal(err)
	}
	res.Body.Close() //nolint:errcheck,gosec // moved unchanged, see docs/security.md
	return res.StatusCode
}

// Server returns the server under test; its Env field is the environment the handlers share.
func (a *App) Server() *api.Server { return a.s }

// SetNow replaces the server's clock.
func (a *App) SetNow(now func() time.Time) { a.s.Now = now }

// T returns the test the app belongs to.
func (a *App) T() *testing.T { return a.t }

// App returns the app the client talks to.
func (c *Client) App() *App { return c.app }

// OpenStream opens the user's SSE stream and delivers every line read on the channel.
// The server subscribes before sending the headers, so the stream is live once it returns.
func OpenStream(t *testing.T, c *Client) <-chan string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", c.app.srv.URL+"/api/events", nil)
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("status %d, content-type %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	lines := make(chan string, 16)
	go func() {
		defer res.Body.Close() //nolint:errcheck,gosec // moved unchanged, see docs/security.md
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	return lines
}

// URL returns the base URL of the test server.
func (a *App) URL() string { return a.srv.URL }

// HTTP returns the client's HTTP client, with its cookie jar, for requests the helpers do not cover (streams).
func (c *Client) HTTP() *http.Client { return c.http }

// RunHousekeeping runs the housekeeping job until the condition is true and then cancels it.
func RunHousekeeping(t *testing.T, app *App, until func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { app.s.Housekeeping(ctx, time.Hour); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for !until() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Housekeeping did not stop when the context was cancelled")
	}
}

// HousekeepOnce runs one round of the housekeeping job to completion, with no polling or timing involved.
func HousekeepOnce(app *App) { app.s.HousekeepOnce(context.Background()) }

// Backups lists the backup files the app has written.
func Backups(app *App) []string {
	files, _ := filepath.Glob(filepath.Join(app.s.Cfg.BackupDir, "ofertas-*.db"))
	return files
}

// CountRows runs a query that returns one integer, such as a COUNT, and returns it.
func CountRows(t *testing.T, app *App, query string) int {
	t.Helper()
	var n int
	if err := app.s.DB.QueryRow(query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
