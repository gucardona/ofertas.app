package api_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ofertas/internal/api/apitest"
	"ofertas/internal/config"
)

// ---- /healthz: the deploy decides on rollback based on it ----

func TestHealthzOK(t *testing.T) {
	app := apitest.New(t)
	res, err := http.Get(app.URL() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != 200 {
		t.Fatalf("status %d, want 200", res.StatusCode)
	}
}

func TestHealthzFailsWhenDatabaseIsGone(t *testing.T) {
	app := apitest.New(t)
	//nolint:errcheck,gosec // moved unchanged, see docs/security.md
	_ = app.Server().DB.Close()
	res, err := http.Get(app.URL() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", res.StatusCode)
	}
}

// ---- Housekeeping: session cleanup and daily backup ----

func TestHousekeepingRemovesExpiredSessionsOnly(t *testing.T) {
	app := apitest.New(t)
	ana := app.Register("Ana", "ana@example.com")
	if _, err := app.Server().DB.Exec(`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (x'01', ?, '2000-01-01T00:00:00Z')`, ana.User.ID); err != nil {
		t.Fatal(err)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sessions`); n != 2 {
		t.Fatalf("%d sessions before, want 2", n)
	}
	apitest.RunHousekeeping(t, app, func() bool { return apitest.CountRows(t, app, `SELECT COUNT(*) FROM sessions`) == 1 })
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sessions`); n != 1 {
		t.Fatalf("%d sessions after, want 1 (the valid one stays)", n)
	}
	ana.Do("GET", "/api/me", nil, 200, nil) // the active session keeps working
}

func TestHousekeepingPrunesOldDealsAndShortLinks(t *testing.T) {
	app := apitest.New(t)
	db := app.Server().DB
	stamp := func(d time.Duration) string { return time.Now().UTC().Add(-d).Format("2006-01-02T15:04:05Z") }
	day := 24 * time.Hour
	for _, q := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES (1, 'a', 'old, no match', 'https://x/', ?)`, []any{stamp(31 * day)}},
		{`INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES (2, 'b', 'old, yes', 'https://x/', ?)`, []any{stamp(31 * day)}},
		{`INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES (3, 'c', 'old, maybe only', 'https://x/', ?)`, []any{stamp(31 * day)}},
		{`INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES (4, 'd', 'recent', 'https://x/', ?)`, []any{stamp(29 * day)}},
		{`INSERT INTO users (id, name, email, password_hash) VALUES (1, 'Ana', 'ana@example.com', 'x')`, nil},
		{`INSERT INTO topics (id, name, user_id) VALUES (1, 'T', 1)`, nil},
		{`INSERT INTO matches (deal_id, topic_id, verdict, decided_by) VALUES (2, 1, 'yes', 'rules'), (3, 1, 'maybe', 'rules')`, nil},
		{`INSERT INTO short_links (short_url, final_url, resolved_at) VALUES ('https://s/old', 'https://x/', ?), ('https://s/new', 'https://x/', ?)`, []any{stamp(8 * day), stamp(6 * day)}},
	} {
		if _, err := db.Exec(q.query, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	apitest.RunHousekeeping(t, app, func() bool {
		return apitest.CountRows(t, app, `SELECT COUNT(*) FROM short_links`) == 1
	})
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM deals WHERE id IN (2, 4)`); n != 2 {
		t.Errorf("the deal with a yes match and the recent one must stay, %d of 2 left", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM deals WHERE id IN (1, 3)`); n != 0 {
		t.Errorf("old deals without a yes match must go, %d left", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches`); n != 1 {
		t.Errorf("matches of deleted deals must cascade, %d left, want 1", n)
	}
}

// TestHousekeepingPrunesDealsEndedMoreThan30DaysAgo checks that an ended deal goes 30 days after it ended whatever its
// verdict, with its matches and posts, while a running "yes" deal and a recently ended one stay.
func TestHousekeepingPrunesDealsEndedMoreThan30DaysAgo(t *testing.T) {
	app := apitest.New(t)
	db := app.Server().DB
	stamp := func(d time.Duration) string { return time.Now().UTC().Add(-d).Format("2006-01-02T15:04:05Z") }
	day := 24 * time.Hour
	for _, q := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO deals (id, product_key, title, url, first_seen_at, ended_at) VALUES (1, 'a', 'ended long ago, yes', 'https://x/', ?, ?)`, []any{stamp(29 * day), stamp(31 * day)}},
		{`INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES (2, 'b', 'running, yes', 'https://x/', ?)`, []any{stamp(29 * day)}},
		{`INSERT INTO deals (id, product_key, title, url, first_seen_at, ended_at) VALUES (3, 'c', 'ended recently, yes', 'https://x/', ?, ?)`, []any{stamp(29 * day), stamp(5 * day)}},
		{`INSERT INTO users (id, name, email, password_hash) VALUES (1, 'Ana', 'ana@example.com', 'x')`, nil},
		{`INSERT INTO topics (id, name, user_id) VALUES (1, 'T', 1)`, nil},
		{`INSERT INTO matches (deal_id, topic_id, verdict, decided_by) VALUES (1, 1, 'yes', 'rules'), (2, 1, 'yes', 'rules'), (3, 1, 'yes', 'rules')`, nil},
		{`INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at, seen_at) VALUES (1, 1, 'p1', 'https://x/', ?, ?), (2, 1, 'p2', 'https://x/', ?, ?)`,
			[]any{stamp(day), stamp(day), stamp(day), stamp(day)}},
	} {
		if _, err := db.Exec(q.query, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	apitest.RunHousekeeping(t, app, func() bool {
		return apitest.CountRows(t, app, `SELECT COUNT(*) FROM deals`) == 2
	})
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM deals WHERE id IN (2, 3)`); n != 2 {
		t.Errorf("the running and the recently ended deal must stay, %d of 2 left", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM matches WHERE deal_id = 1`); n != 0 {
		t.Errorf("%d matches of the removed deal left, want 0", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM deal_posts WHERE deal_id = 1`); n != 0 {
		t.Errorf("%d posts of the removed deal left, want 0", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM deal_posts WHERE deal_id = 2`); n != 1 {
		t.Errorf("the running deal lost its post, %d left, want 1", n)
	}
}

// TestHousekeepingBoundaryAtExactly30Days checks the edge with a fixed clock: a deal that ended exactly 30 days ago, and
// a non-yes deal first seen exactly 30 days ago, are kept (the cut is strictly older than 30 days); one second older
// goes.
func TestHousekeepingBoundaryAtExactly30Days(t *testing.T) {
	app := apitest.New(t)
	fixed := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	app.SetNow(func() time.Time { return fixed })
	db := app.Server().DB
	layout := "2006-01-02T15:04:05Z"
	edge := fixed.AddDate(0, 0, -30).Format(layout)
	over := fixed.AddDate(0, 0, -30).Add(-time.Second).Format(layout)
	recent := fixed.Add(-time.Hour).Format(layout)
	for _, q := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO deals (id, product_key, title, url, first_seen_at, ended_at) VALUES (1, 'a', 'ended at the edge', 'https://x/', ?, ?)`, []any{recent, edge}},
		{`INSERT INTO deals (id, product_key, title, url, first_seen_at, ended_at) VALUES (2, 'b', 'ended one second over', 'https://x/', ?, ?)`, []any{recent, over}},
		{`INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES (3, 'c', 'no match, seen at the edge', 'https://x/', ?)`, []any{edge}},
		{`INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES (4, 'd', 'no match, one second over', 'https://x/', ?)`, []any{over}},
		{`INSERT INTO short_links (short_url, final_url, resolved_at) VALUES ('https://s/old', 'https://x/', ?)`, []any{fixed.AddDate(0, 0, -8).Format(layout)}},
	} {
		if _, err := db.Exec(q.query, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	apitest.RunHousekeeping(t, app, func() bool {
		return apitest.CountRows(t, app, `SELECT COUNT(*) FROM short_links`) == 0
	})
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM deals WHERE id IN (1, 3)`); n != 2 {
		t.Errorf("deals exactly 30 days old must be kept, %d of 2 left", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM deals WHERE id IN (2, 4)`); n != 0 {
		t.Errorf("deals one second past 30 days must go, %d left", n)
	}
}

func TestHousekeepingMakesBackupOnlyWhenTheLastIsOld(t *testing.T) {
	app := apitest.New(t)
	if len(apitest.Backups(app)) != 0 {
		t.Fatal("there should be no backup before")
	}
	apitest.HousekeepOnce(app)
	if n := len(apitest.Backups(app)); n != 1 {
		t.Fatalf("%d backups after the first round, want 1", n)
	}

	// with a recent backup, another round does not create another; the round has run to completion when it returns
	apitest.HousekeepOnce(app)
	if n := len(apitest.Backups(app)); n != 1 {
		t.Fatalf("%d backups after the second round, want 1", n)
	}
}

func TestHousekeepingRotatesOldBackups(t *testing.T) {
	app := apitest.NewWith(t, func(c *config.Config) { c.BackupKeep = 2 })
	dir := app.Server().Cfg.BackupDir
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	for _, name := range []string{"ofertas-20200101-000000.db", "ofertas-20200102-000000.db"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	apitest.RunHousekeeping(t, app, func() bool {
		return len(apitest.Backups(app)) == 2 && !exists(filepath.Join(dir, "ofertas-20200101-000000.db"))
	})
	if len(apitest.Backups(app)) != 2 || exists(filepath.Join(dir, "ofertas-20200101-000000.db")) {
		t.Fatalf("expected to keep the 2 newest, have %v", apitest.Backups(app))
	}
}

// exists reports whether the file p exists.
func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// ---- CORS in dev mode ----

func TestDevCORS(t *testing.T) {
	dev := apitest.NewWith(t, func(c *config.Config) { c.Dev = true })
	prod := apitest.New(t)

	do := func(app *apitest.App, method, origin string) *http.Response {
		req, _ := http.NewRequest(method, app.URL()+"/api/me", nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res
	}

	res := do(dev, "GET", "http://localhost:5173")
	if res.Header.Get("Access-Control-Allow-Origin") != "http://localhost:5173" || res.Header.Get("Access-Control-Allow-Credentials") != "true" {
		t.Errorf("dev + Vite origin: headers %v", res.Header)
	}
	if res := do(dev, "OPTIONS", "http://localhost:5173"); res.StatusCode != http.StatusNoContent {
		t.Errorf("preflight: status %d, want 204", res.StatusCode)
	}
	if res := do(dev, "GET", "https://evil.example"); res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("an unknown origin must not get CORS, not even in dev")
	}
	if res := do(prod, "GET", "http://localhost:5173"); res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("nobody gets CORS in production")
	}
}
