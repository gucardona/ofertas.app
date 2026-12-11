package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	_ "time/tzdata"

	"ofertas/internal/api"
	"ofertas/internal/config"
	"ofertas/internal/db"
	"ofertas/internal/events"
	"ofertas/internal/testutil"
)

// probe pins what one route answers to each kind of caller: the status and the JSON error code.
// guard is the route's wrapper: "public" or "user".
type probe struct {
	method, path string
	guard        string
	anon, user   int
	codes        [2]string // error code per caller, same order; "" when the body is not an error
}

// routeTable has one row per route registered by Routes, plus /healthz and the SPA fallback.
var routeTable = []probe{
	{"GET", "/api/auth/registration", "public", 200, 200, [2]string{"", ""}},
	{"POST", "/api/auth/register", "public", 403, 403, [2]string{"forbidden", "forbidden"}},
	{"POST", "/api/auth/login", "public", 401, 401, [2]string{"unauthenticated", "unauthenticated"}},
	{"POST", "/api/auth/logout", "user", 401, 204, [2]string{"unauthenticated", ""}},
	{"GET", "/api/me", "user", 401, 200, [2]string{"unauthenticated", ""}},
	{"GET", "/api/events", "user", 401, 200, [2]string{"", ""}},
	{"PATCH", "/api/me", "user", 401, 400, [2]string{"unauthenticated", "validation"}},
	{"PUT", "/api/me/password", "user", 401, 400, [2]string{"unauthenticated", "validation"}},
	{"GET", "/api/deals", "user", 401, 200, [2]string{"unauthenticated", ""}},
	{"POST", "/api/matches/hide", "user", 401, 400, [2]string{"unauthenticated", "validation"}},
	{"POST", "/api/matches/unhide", "user", 401, 400, [2]string{"unauthenticated", "validation"}},
	{"GET", "/api/topics", "user", 401, 200, [2]string{"unauthenticated", ""}},
	{"POST", "/api/topics", "user", 401, 400, [2]string{"unauthenticated", "validation"}},
	{"PUT", "/api/topics/1", "user", 401, 400, [2]string{"unauthenticated", "validation"}},
	{"DELETE", "/api/topics/1", "user", 401, 404, [2]string{"unauthenticated", "not_found"}},
	{"GET", "/api/sources", "user", 401, 200, [2]string{"unauthenticated", ""}},
	{"POST", "/api/sources", "user", 401, 400, [2]string{"unauthenticated", "validation"}},
	{"PUT", "/api/sources/1", "user", 401, 400, [2]string{"unauthenticated", "validation"}},
	{"DELETE", "/api/sources/1", "user", 401, 204, [2]string{"unauthenticated", ""}},
	{"GET", "/api/settings", "user", 401, 200, [2]string{"unauthenticated", ""}},
	{"PUT", "/api/settings", "user", 401, 200, [2]string{"unauthenticated", ""}},
	{"POST", "/api/settings/ntfy-test", "user", 401, 409, [2]string{"unauthenticated", "conflict"}},
	{"POST", "/api/settings/digest-test", "user", 401, 409, [2]string{"unauthenticated", "conflict"}},
	{"POST", "/api/settings/push-topic/rotate", "user", 401, 200, [2]string{"unauthenticated", ""}},
	{"GET", "/api/collect", "user", 401, 200, [2]string{"unauthenticated", ""}},
	{"GET", "/api/review", "user", 401, 200, [2]string{"unauthenticated", ""}},
	{"POST", "/api/matches/decide", "user", 401, 400, [2]string{"unauthenticated", "validation"}},
	{"POST", "/api/matches/undecide", "user", 401, 400, [2]string{"unauthenticated", "validation"}},
	{"POST", "/api/collect/run", "user", 401, 409, [2]string{"unauthenticated", "conflict"}},
	{"PUT", "/api/collect/config", "user", 401, 200, [2]string{"unauthenticated", ""}},
	{"GET", "/api/users", "user", 401, 200, [2]string{"unauthenticated", ""}},
	{"DELETE", "/api/users/1", "user", 401, 409, [2]string{"unauthenticated", "conflict"}},
	{"GET", "/healthz", "public", 200, 200, [2]string{"", ""}},
	{"GET", "/api/nope", "public", 404, 404, [2]string{"not_found", "not_found"}},
	{"GET", "/", "public", 200, 200, [2]string{"", ""}},
}

// callers are the kinds of probed callers, in the order the table lists them.
var callers = [2]string{"anon", "user"}

// routeEnv starts a fresh server and returns one HTTP client per caller plus the server's URL.
func routeEnv(t *testing.T) (map[string]*http.Client, string) {
	t.Helper()
	d, err := db.Open(filepath.Join(testutil.TempDir(t), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	cfg := config.Config{Location: loc, BackupDir: filepath.Join(testutil.TempDir(t), "backups"), BackupKeep: 3}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := api.New(d, cfg, events.New(), log)
	var spa fs.FS = fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>spa</title>")}}
	srv := httptest.NewServer(s.Routes(spa))
	t.Cleanup(func() { srv.Close(); _ = d.Close() })

	jar, _ := cookiejar.New(nil)
	user := &http.Client{Jar: jar}
	status, _ := send(t, user, srv.URL, "POST", "/api/auth/register",
		map[string]string{"name": "user", "email": "user@example.com", "password": "senha-segura"})
	if status != 201 {
		t.Fatalf("register: status %d", status)
	}
	return map[string]*http.Client{"anon": {}, "user": user}, srv.URL
}

// send makes one request, with a JSON body when body is not nil, and returns the status and the raw body.
func send(t *testing.T, c *http.Client, base, method, path string, body any) (int, []byte) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	// The SSE route never ends: stop waiting for the body once the status is known.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, method, base+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = res.Body.Close() }()
	if path == "/api/events" {
		return res.StatusCode, nil
	}
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

// errCode returns the "error.code" field of a JSON error body, or "" when there is none.
func errCode(raw []byte) string {
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return ""
	}
	return e.Error.Code
}

// probeAll calls one route as every caller and returns the statuses and codes.
func probeAll(t *testing.T, method, path string) ([2]int, [2]string) {
	clients, base := routeEnv(t)
	var body any
	if method == "POST" || method == "PUT" || method == "PATCH" {
		body = map[string]string{}
	}
	var statuses [2]int
	var codes [2]string
	for i, who := range callers {
		var raw []byte
		statuses[i], raw = send(t, clients[who], base, method, path, body)
		codes[i] = errCode(raw)
	}
	return statuses, codes
}

// TestRouteTable pins the status and error code of every route for every kind of caller.
func TestRouteTable(t *testing.T) {
	t.Parallel()
	for _, tt := range routeTable {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			t.Parallel()
			got, codes := probeAll(t, tt.method, tt.path)
			if want := [2]int{tt.anon, tt.user}; got != want {
				t.Errorf("statuses %v, want %v", got, want)
			}
			if codes != tt.codes {
				t.Errorf("codes %q, want %q", codes, tt.codes)
			}
			if tt.guard != "public" && got[0] != 401 {
				t.Errorf("anon: status %d, want 401", got[0])
			}
		})
	}
}

// TestMiddleware pins the security headers on API responses and the cross-site write barrier.
func TestMiddleware(t *testing.T) {
	t.Parallel()
	clients, base := routeEnv(t)
	c := clients["user"]

	res, err := c.Get(base + "/api/me")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	for k, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "same-origin",
		"X-Frame-Options":        "DENY",
		"Cache-Control":          "no-store",
	} {
		if got := res.Header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	csp := res.Header.Get("Content-Security-Policy")
	for _, part := range []string{"default-src 'self'", "script-src 'self'", "frame-ancestors 'none'", "connect-src 'self'"} {
		if !strings.Contains(csp, part) {
			t.Errorf("CSP %q lacks %q", csp, part)
		}
	}

	req, _ := http.NewRequest("POST", base+"/api/auth/logout", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 403 || errCode(raw) != "forbidden" {
		t.Errorf("cross-site POST: %d %q, want 403 forbidden", res.StatusCode, errCode(raw))
	}
}
