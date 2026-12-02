package people_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"testing"
	"time"

	"ofertas/internal/api/apitest"
	"ofertas/internal/api/httpx"
)

// world is an app with the administrator (Ana) and two invited people (Bia and Caio), each with topics, matches,
// followed sources and a second session, plus a channel only Bia follows.
type world struct {
	app            *apitest.App
	ana, bia, caio *apitest.Client
}

// newWorld starts the app of world. The clock is frozen so the snapshots do not move.
func newWorld(t *testing.T) world {
	t.Helper()
	app := apitest.New(t)
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	app.SetNow(func() time.Time { return now })
	w := world{app: app}
	w.ana = app.Register("Ana", "ana@example.com")
	w.bia = app.Register("Bia", "bia@example.com")
	w.caio = app.Register("Caio", "caio@example.com")
	at := httpx.Stamp(now.Add(-time.Hour))
	app.Exec(`UPDATE users SET push_topic = 'bia-secret-push-code', digest_to = 'bia@outro.example' WHERE id = ?`, w.bia.User.ID)
	app.Exec(`INSERT INTO sources (id, kind, name, handle) VALUES (900, 'telegram', 'Canal da Bia', 'canaldabia')`)
	app.Exec(`INSERT INTO user_sources (user_id, source_id) VALUES (?, 900)`, w.bia.User.ID)
	app.Exec(`INSERT INTO topics (id, name, user_id) VALUES (1, 'TV', ?), (2, 'Geladeira', ?), (3, 'Notebook', ?)`,
		w.bia.User.ID, w.bia.User.ID, w.caio.User.ID)
	app.Exec(`INSERT INTO topic_terms (topic_id, kind, term) VALUES (1, 'all', 'tv'), (2, 'all', 'geladeira'), (3, 'all', 'notebook')`)
	app.Exec(`INSERT INTO deals (id, product_key, title, store, url, price_cents, first_seen_at) VALUES
		(1, 'a', 'TV 55', 'Amazon', 'https://a.example/1', 500000, ?), (2, 'b', 'Notebook', 'KaBuM', 'https://a.example/2', 600000, ?)`, at, at)
	app.Exec(`INSERT INTO matches (deal_id, topic_id, verdict, decided_by) VALUES (1, 1, 'yes', 'rules'), (1, 2, 'maybe', 'rules'),
		(2, 1, 'no', 'rules'), (2, 3, 'yes', 'rules')`)
	// a second session each, as after signing in on a phone
	for _, p := range []struct{ email string }{{"bia@example.com"}, {"caio@example.com"}} {
		app.Anon().Do("POST", "/api/auth/login", map[string]string{"email": p.email, "password": "senha-segura"}, 200, nil)
	}
	return w
}

// snapshot returns every row of every table, as one sorted string per row.
func snapshot(t *testing.T, app *apitest.App) map[string][]string {
	t.Helper()
	d := app.Server().DB
	tables, err := d.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for tables.Next() {
		var n string
		if err := tables.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	if err := tables.Close(); err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, n := range names {
		rows, err := d.Query(`SELECT * FROM ` + n) //nolint:gosec // n comes from sqlite_master
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		out[n] = []string{}
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			out[n] = append(out[n], fmt.Sprintf("%q", vals))
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
		sort.Strings(out[n])
	}
	return out
}

// foreignKeys returns, for every table that references parent, the columns that do.
func foreignKeys(t *testing.T, app *apitest.App, parent string) map[string][]string {
	t.Helper()
	d := app.Server().DB
	rows, err := d.Query(`SELECT m.name, f."from" FROM sqlite_master m, pragma_foreign_key_list(m.name) f
		WHERE m.type = 'table' AND f."table" = ?`, parent)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close() //nolint:errcheck // test
	out := map[string][]string{}
	for rows.Next() {
		var table, col string
		if err := rows.Scan(&table, &col); err != nil {
			t.Fatal(err)
		}
		out[table] = append(out[table], col)
	}
	return out
}

// TestForeignKeysAreAllCovered fails when a table starts referencing users or topics, so that removing a person
// is reviewed again instead of leaving rows behind.
func TestForeignKeysAreAllCovered(t *testing.T) {
	t.Parallel()
	app := apitest.New(t)
	for parent, want := range map[string]map[string][]string{
		"users":  {"sessions": {"user_id"}, "invite_codes": {"used_by"}, "topics": {"user_id"}, "user_sources": {"user_id"}},
		"topics": {"topic_terms": {"topic_id"}, "matches": {"topic_id"}},
	} {
		got := foreignKeys(t, app, parent)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("tables referencing %s = %v, want %v", parent, got, want)
		}
	}
}

// TestAdminOnly checks that an invited person gets 403 on both routes, and that nothing changes.
func TestAdminOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	before := snapshot(t, w.app)
	for _, tt := range []struct{ method, path string }{
		{"GET", "/api/users"},
		{"DELETE", fmt.Sprintf("/api/users/%d", w.caio.User.ID)},
		{"DELETE", "/api/users/99999"},
	} {
		if got := w.bia.Status(tt.method, tt.path, nil); got != 403 {
			t.Errorf("%s %s as invited person = %d, want 403", tt.method, tt.path, got)
		}
		if got := w.app.Anon().Status(tt.method, tt.path, nil); got != 401 {
			t.Errorf("%s %s signed out = %d, want 401", tt.method, tt.path, got)
		}
	}
	if after := snapshot(t, w.app); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Error("the database changed after refused requests")
	}
}

// TestAdminIsReadFromTheDatabase checks that taking is_admin away takes effect on the next request.
func TestAdminIsReadFromTheDatabase(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.ana.Do("GET", "/api/users", nil, 200, nil)
	w.app.Exec(`UPDATE users SET is_admin = 0 WHERE id = ?`, w.ana.User.ID)
	if got := w.ana.Status("GET", "/api/users", nil); got != 403 {
		t.Errorf("after losing is_admin, GET /api/users = %d, want 403", got)
	}
	w.app.Exec(`UPDATE users SET is_admin = 1 WHERE id = ?`, w.bia.User.ID)
	w.bia.Do("GET", "/api/users", nil, 200, nil)
}

// TestList checks the people listed, oldest first, with only the fields the design names.
func TestList(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var raw json.RawMessage
	w.ana.Do("GET", "/api/users", nil, 200, &raw)
	var got struct {
		Users []map[string]any `json:"users"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Users) != 3 {
		t.Fatalf("users = %d, want 3: %s", len(got.Users), raw)
	}
	for i, want := range []struct {
		name, email string
		admin       bool
	}{{"Ana", "ana@example.com", true}, {"Bia", "bia@example.com", false}, {"Caio", "caio@example.com", false}} {
		u := got.Users[i]
		if u["name"] != want.name || u["email"] != want.email || u["is_admin"] != want.admin {
			t.Errorf("user %d = %v, want %+v", i, u, want)
		}
		keys := make([]string, 0, len(u))
		for k := range u {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		if fmt.Sprint(keys) != "[created_at email id is_admin name]" {
			t.Errorf("user %d has fields %v, want only id, name, email, is_admin, created_at", i, keys)
		}
	}
}

// TestRemove checks that removing Bia deletes every row of hers and changes nothing else.
func TestRemove(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	bia := w.bia.User.ID
	before := snapshot(t, w.app)
	w.ana.Do("DELETE", fmt.Sprintf("/api/users/%d", bia), nil, 204, nil)
	after := snapshot(t, w.app)

	wantGone := map[string]int{"users": 1, "sessions": 2, "topics": 2, "topic_terms": 2, "matches": 3, "user_sources": 6, "invite_codes": 1}
	for table, rows := range before {
		var gone int
		for _, r := range rows {
			if !slices.Contains(after[table], r) {
				gone++
			}
		}
		if gone != wantGone[table] {
			t.Errorf("%s: %d rows removed, want %d", table, gone, wantGone[table])
		}
		for _, r := range after[table] {
			if !slices.Contains(rows, r) {
				t.Errorf("%s: row %s is new or changed", table, r)
			}
		}
	}
	// no row of any table still points at her, by any foreign key
	for _, parent := range []string{"users", "topics"} {
		for table, cols := range foreignKeys(t, w.app, parent) {
			for _, col := range cols {
				q := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE %s = %d`, table, col, bia)
				if parent == "topics" {
					q = fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE %s IN (1, 2)`, table, col)
				}
				if n := apitest.CountRows(t, w.app, q); n != 0 {
					t.Errorf("%s.%s still has %d rows of the removed person", table, col, n)
				}
			}
		}
	}
	// the catalog stays, including the channel only she followed
	if n := apitest.CountRows(t, w.app, `SELECT COUNT(*) FROM sources WHERE id = 900`); n != 1 {
		t.Error("the catalog source of the removed person was deleted")
	}
	// the others still work
	w.caio.Do("GET", "/api/topics", nil, 200, nil)
}

// TestRemovedPersonIsOut checks that the cookie of the removed person stops working and that they cannot sign in.
func TestRemovedPersonIsOut(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.bia.Do("GET", "/api/me", nil, 200, nil)
	w.ana.Do("DELETE", fmt.Sprintf("/api/users/%d", w.bia.User.ID), nil, 204, nil)
	if got := w.bia.Status("GET", "/api/me", nil); got != 401 {
		t.Errorf("cookie of the removed person: GET /api/me = %d, want 401", got)
	}
	var e struct {
		Error struct{ Message string } `json:"error"`
	}
	got := w.app.Anon().DoRaw("POST", "/api/auth/login", map[string]string{"email": "bia@example.com", "password": "senha-segura"}, &e)
	if got != 401 || e.Error.Message != "E-mail ou senha incorretos" {
		t.Errorf("login = %d %q, want 401 and the generic message", got, e.Error.Message)
	}
	// the e-mail is free again, and the invite that created the account does not work twice
	if n := apitest.CountRows(t, w.app, `SELECT COUNT(*) FROM users WHERE email = 'bia@example.com'`); n != 0 {
		t.Error("the e-mail is still taken")
	}
}

// TestInviteOfARemovedPersonIsSpent checks that the invite a person signed up with does not work a second time
// after their removal, and that the same e-mail can sign up again with a new invite and gets a clean account:
// none of the old topics, matches or followed channels.
func TestInviteOfARemovedPersonIsSpent(t *testing.T) {
	t.Parallel()
	app := apitest.New(t)
	ana := app.Register("Ana", "ana@example.com")
	code := app.NewInvite()
	body := func(code string) map[string]string {
		return map[string]string{"name": "Bia", "email": "bia@example.com", "password": "senha-segura", "inviteCode": code}
	}
	bia := app.Anon()
	bia.Do("POST", "/api/auth/register", body(code), 201, &bia.User)
	app.Exec(`INSERT INTO sources (id, kind, name, handle) VALUES (900, 'telegram', 'Canal da Bia', 'canaldabia')`)
	app.Exec(`INSERT INTO user_sources (user_id, source_id) VALUES (?, 900)`, bia.User.ID)
	app.Exec(`INSERT INTO topics (id, name, user_id) VALUES (1, 'TV', ?)`, bia.User.ID)
	app.Exec(`INSERT INTO deals (id, product_key, title, url) VALUES (1, 'a', 'TV 55', 'https://a.example/1')`)
	app.Exec(`INSERT INTO matches (deal_id, topic_id, verdict, decided_by) VALUES (1, 1, 'yes', 'rules')`)

	ana.Do("DELETE", fmt.Sprintf("/api/users/%d", bia.User.ID), nil, 204, nil)

	if got := app.Anon().Status("POST", "/api/auth/register", body(code)); got != 403 {
		t.Errorf("sign-up with the spent invite = %d, want 403", got)
	}
	again := app.Anon()
	again.Do("POST", "/api/auth/register", body(app.NewInvite()), 201, &again.User)
	var topics struct {
		Topics []json.RawMessage `json:"topics"`
	}
	again.Do("GET", "/api/topics", nil, 200, &topics)
	if len(topics.Topics) != 0 {
		t.Errorf("the new account sees %d topics, want 0", len(topics.Topics))
	}
	if n := apitest.CountRows(t, app, fmt.Sprintf(`SELECT COUNT(*) FROM matches WHERE topic_id IN (SELECT id FROM topics WHERE user_id = %d)`, again.User.ID)); n != 0 {
		t.Errorf("the new account has %d matches, want 0", n)
	}
	if n := apitest.CountRows(t, app, fmt.Sprintf(`SELECT COUNT(*) FROM user_sources WHERE user_id = %d AND source_id = 900`, again.User.ID)); n != 0 {
		t.Error("the new account follows the channel of the removed one")
	}
	if n := apitest.CountRows(t, app, fmt.Sprintf(`SELECT COUNT(*) FROM user_sources WHERE user_id = %d`, again.User.ID)); n != 5 {
		t.Errorf("the new account follows %d channels, want the 5 that ship", n)
	}
}

// TestRemoveRefusals checks the 404 and the two 409 answers, with the exact messages.
func TestRemoveRefusals(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.app.Exec(`UPDATE users SET is_admin = 1 WHERE id = ?`, w.caio.User.ID)
	before := snapshot(t, w.app)
	for _, tt := range []struct {
		name string
		path string
		want int
		msg  string
	}{
		{"unknown id", "/api/users/99999", 404, ""},
		{"not a number", "/api/users/abc", 404, ""},
		{"myself", fmt.Sprintf("/api/users/%d", w.ana.User.ID), 409, "Você não pode remover a si mesmo."},
		{"another administrator", fmt.Sprintf("/api/users/%d", w.caio.User.ID), 409, "Não dá para remover um administrador."},
	} {
		var e struct {
			Error struct{ Message string } `json:"error"`
		}
		if got := w.ana.DoRaw("DELETE", tt.path, nil, &e); got != tt.want {
			t.Errorf("%s: status %d, want %d", tt.name, got, tt.want)
		}
		if tt.msg != "" && e.Error.Message != tt.msg {
			t.Errorf("%s: message %q, want %q", tt.name, e.Error.Message, tt.msg)
		}
	}
	if after := snapshot(t, w.app); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Error("the database changed after refused removals")
	}
}

// changedLine is the SSE line the server sends when something the person can see changed.
const changedLine = `data: {"type":"changed"}`

// TestRemoveNotifiesEveryone checks that the open tabs of the others, and of the removed person, are told to
// reload: the removed person's tab then gets a 401 and returns to the login.
func TestRemoveNotifiesEveryone(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	streams := map[string]<-chan string{"Caio": apitest.OpenStream(t, w.caio), "Bia": apitest.OpenStream(t, w.bia)}
	w.ana.Do("DELETE", fmt.Sprintf("/api/users/%d", w.bia.User.ID), nil, 204, nil)
	for who, stream := range streams {
		deadline := time.After(2 * time.Second)
	wait:
		for {
			select {
			case l := <-stream:
				if l == changedLine {
					break wait
				}
			case <-deadline:
				t.Errorf("%s was not notified", who)
				break wait
			}
		}
	}
}
