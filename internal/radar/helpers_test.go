package radar

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"sort"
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
	// calls counts the fetches.
	calls int
}

// Fetch records lastPostID and returns the canned answer.
func (f *fakeSource) Fetch(_ context.Context, lastPostID string) ([]source.Post, error) {
	f.got = lastPostID
	f.calls++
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

// fakePusher records the pushes it receives and the topic each one went to.
type fakePusher struct {
	mu     sync.Mutex
	pushes []notify.Push
	topics []string
	err    error
	// failTopics makes the sends to these topics fail with err, or with a generic error when err is nil.
	failTopics map[string]bool
}

// Send records p and its topic, or fails when err is set or the topic is in failTopics.
func (f *fakePusher) Send(_ context.Context, topic string, p notify.Push) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	if f.failTopics[topic] {
		return errors.New("push refused")
	}
	f.pushes = append(f.pushes, p)
	f.topics = append(f.topics, topic)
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
	tos      []string
	subjects []string
	html     []string
	text     []string
	err      error
	// rejectTo makes the sends to these recipients fail.
	rejectTo map[string]bool
}

// Send records the message and its recipient, or fails when err is set or to is in rejectTo.
func (f *fakeMailer) Send(to, subject, htmlBody, textBody string) error {
	f.attempts++
	if f.err != nil {
		return f.err
	}
	if f.rejectTo[to] {
		return errors.New("recipient rejected: " + to)
	}
	f.tos = append(f.tos, to)
	f.subjects = append(f.subjects, subject)
	f.html = append(f.html, htmlBody)
	f.text = append(f.text, textBody)
	return nil
}

// env is a Radar over a real database where nobody follows any source until a test says so.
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
	exec(t, d, `INSERT INTO users (id, name, email, password_hash, push_topic) VALUES (1, 'Ana', 'ana@example.com', 'x', 'topic-ana')`)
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

// addSource gives the seeded source with the given handle fake posts and makes every account that exists now
// follow it with the switch on. A test that wants one account out follows with setFollow.
func (e *env) addSource(t *testing.T, handle string, posts ...source.Post) *fakeSource {
	t.Helper()
	exec(t, e.db, `INSERT OR REPLACE INTO user_sources (user_id, source_id, enabled)
		SELECT u.id, s.id, 1 FROM users u, sources s WHERE s.handle = ?`, handle)
	f := &fakeSource{posts: posts}
	e.sources[handle] = f
	return f
}

// setFollow makes the account follow the source with the switch on (1) or off (0), or unfollow it (-1).
func (e *env) setFollow(t *testing.T, user int64, handle string, enabled int) {
	t.Helper()
	exec(t, e.db, `DELETE FROM user_sources WHERE user_id = ? AND source_id = (SELECT id FROM sources WHERE handle = ?)`, user, handle)
	if enabled < 0 {
		return
	}
	exec(t, e.db, `INSERT INTO user_sources (user_id, source_id, enabled) SELECT ?, id, ? FROM sources WHERE handle = ?`,
		user, enabled, handle)
}

// addDeal inserts a deal first seen at seen and a post of it from the source with the given handle.
func (e *env) addDeal(t *testing.T, key, title, handle, seen string) {
	t.Helper()
	exec(t, e.db, `INSERT INTO deals (product_key, title, url, price_cents, first_seen_at) VALUES (?, ?, 'https://x/', 700000, ?)`,
		key, title, seen)
	exec(t, e.db, `INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at, seen_at)
		VALUES ((SELECT id FROM deals WHERE product_key = ?), (SELECT id FROM sources WHERE handle = ?), ?, 'https://x/', ?, ?)`,
		key, handle, key, seen, seen)
}

// addTopic inserts a topic with an "all" term list and returns its id.
func (e *env) addTopic(t *testing.T, name string, urgent, paused bool, maxPrice int64, all ...string) int64 {
	t.Helper()
	return e.addTopicFor(t, e.userID, name, urgent, paused, maxPrice, all...)
}

// addUser inserts another account that follows every source added so far; pushTopic "" means no push topic. It
// returns the account id.
func (e *env) addUser(t *testing.T, name, email, pushTopic string) int64 {
	t.Helper()
	var topic any
	if pushTopic != "" {
		topic = pushTopic
	}
	res, err := e.db.Exec(`INSERT INTO users (name, email, password_hash, push_topic) VALUES (?, ?, 'x', ?)`, name, email, topic)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	handles := make([]string, 0, len(e.sources))
	for handle := range e.sources {
		handles = append(handles, handle)
	}
	sort.Strings(handles) // a stable order, so a failing run can be repeated
	for _, handle := range handles {
		e.setFollow(t, id, handle, 1)
	}
	return id
}

// addTopicFor is addTopic for the given owner; owner 0 leaves user_id NULL.
func (e *env) addTopicFor(t *testing.T, owner int64, name string, urgent, paused bool, maxPrice int64, all ...string) int64 {
	t.Helper()
	var user any
	if owner != 0 {
		user = owner
	}
	var ceiling any
	if maxPrice > 0 {
		ceiling = maxPrice
	}
	res, err := e.db.Exec(`INSERT INTO topics (name, max_price_cents, urgent, paused, user_id) VALUES (?, ?, ?, ?, ?)`,
		name, ceiling, urgent, paused, user)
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
