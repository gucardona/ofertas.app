package radar

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	_ "time/tzdata" // the tests do not depend on the zone database of the machine

	"ofertas/internal/config"
	"ofertas/internal/db"
	"ofertas/internal/notify"
	"ofertas/internal/source"
	"ofertas/internal/testutil"
)

// _now is the frozen clock of the tests: 2026-11-30 12:00 in São Paulo is 15:00 UTC.
var _now = time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)

// _brt is the location of the tests: São Paulo, three hours behind UTC.
var _brt = mustLocation("America/Sao_Paulo")

// mustLocation loads a time zone or panics.
func mustLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// fakeSource returns canned posts, or an error, for any lastPostID.
type fakeSource struct {
	posts []source.Post
	err   error
	got   string
}

// Fetch records lastPostID and returns the canned answer.
func (f *fakeSource) Fetch(_ context.Context, lastPostID string) ([]source.Post, error) {
	f.got = lastPostID
	return f.posts, f.err
}

// fakeResolver maps a short link to its final URL; links it does not know fail.
type fakeResolver map[string]string

// Resolve returns the final URL of rawURL or an error.
func (f fakeResolver) Resolve(_ context.Context, rawURL string) (string, error) {
	if u, ok := f[rawURL]; ok {
		return u, nil
	}
	return "", errors.New("unresolved")
}

// fakePusher records the pushes it receives.
type fakePusher struct {
	mu     sync.Mutex
	pushes []notify.Push
	err    error
}

// Send records p, or fails when err is set.
func (f *fakePusher) Send(_ context.Context, p notify.Push) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.pushes = append(f.pushes, p)
	return nil
}

// titles returns the title of every recorded push.
func (f *fakePusher) titles() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, p := range f.pushes {
		out = append(out, p.Title)
	}
	return out
}

// fakeMailer records the digests it receives.
type fakeMailer struct {
	attempts int
	subjects []string
	html     []string
	text     []string
	err      error
}

// Send records the message, or fails when err is set.
func (f *fakeMailer) Send(subject, htmlBody, textBody string) error {
	f.attempts++
	if f.err != nil {
		return f.err
	}
	f.subjects = append(f.subjects, subject)
	f.html = append(f.html, htmlBody)
	f.text = append(f.text, textBody)
	return nil
}

// env is a Radar over a real database with every seeded source disabled.
type env struct {
	*Radar
	db      *sql.DB
	sources map[string]*fakeSource
	push    *fakePusher
	mail    *fakeMailer
	userID  int64 // the account that owns every topic addTopic makes
}

// newEnv opens a fresh database and returns a Radar with fake collaborators and the frozen clock.
func newEnv(t *testing.T) *env {
	t.Helper()
	d, err := db.Open(filepath.Join(testutil.TempDir(t), "ofertas.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	e := &env{db: d, sources: map[string]*fakeSource{}, push: &fakePusher{}, mail: &fakeMailer{}}
	exec(t, d, `UPDATE sources SET enabled = 0`)
	exec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (1, 'Ana', 'ana@example.com', 'x')`)
	e.userID = 1
	e.Radar = &Radar{
		DB: d,
		NewSource: func(s SourceRow) source.Source {
			if f, ok := e.sources[s.Handle]; ok {
				return f
			}
			return &fakeSource{err: errors.New("unknown source")}
		},
		Resolver: fakeResolver{},
		Ntfy:     e.push,
		Mailer:   e.mail,
		Cfg:      config.Config{Location: _brt, PublicURL: "https://ofertas.example"},
		Now:      func() time.Time { return _now },
		Log:      slogDiscard(),
	}
	return e
}

// addSource enables the seeded source with the given handle and gives it fake posts.
func (e *env) addSource(t *testing.T, handle string, posts ...source.Post) *fakeSource {
	t.Helper()
	exec(t, e.db, `UPDATE sources SET enabled = 1 WHERE handle = ?`, handle)
	f := &fakeSource{posts: posts}
	e.sources[handle] = f
	return f
}

// addTopic inserts a topic with an "all" term list and returns its id.
func (e *env) addTopic(t *testing.T, name string, urgent, paused bool, maxPrice int64, all ...string) int64 {
	t.Helper()
	var ceiling any
	if maxPrice > 0 {
		ceiling = maxPrice
	}
	res, err := e.db.Exec(`INSERT INTO topics (name, max_price_cents, urgent, paused, user_id) VALUES (?, ?, ?, ?, ?)`,
		name, ceiling, urgent, paused, e.userID)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	for _, term := range all {
		exec(t, e.db, `INSERT INTO topic_terms (topic_id, kind, term) VALUES (?, 'all', ?)`, id, term)
	}
	return id
}

// exec runs a statement and fails the test on error.
func exec(t *testing.T, d *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := d.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// count runs a query that returns one integer.
func count(t *testing.T, d *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := d.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// str runs a query that returns one string, empty for NULL or no row.
func str(t *testing.T, d *sql.DB, q string, args ...any) string {
	t.Helper()
	var s sql.NullString
	if err := d.QueryRow(q, args...).Scan(&s); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("%s: %v", q, err)
	}
	return s.String
}

// run runs RunOnce and fails the test on error.
func (e *env) run(t *testing.T) {
	t.Helper()
	if err := e.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// post builds a post with a link and a price in cents.
func post(id, title string, price int64) source.Post {
	return source.Post{PostID: id, Title: title, Price: price, URL: "https://short.example/" + id, PostedAt: _now.Add(-time.Minute)}
}

// contains reports whether s has every part.
func contains(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

// slogDiscard returns a logger that drops everything.
func slogDiscard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
