package db

import (
	"context"
	"database/sql"
	"fmt"
	"ofertas/internal/testutil"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// openTemp opens a fresh database in a temporary directory and closes it when the test ends.
func openTemp(t *testing.T) *sql.DB {
	t.Helper()
	d, err := Open(filepath.Join(testutil.TempDir(t), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

// mustExec runs q and fails the test when it errors.
func mustExec(t *testing.T, d *sql.DB, q string) {
	t.Helper()
	if _, err := d.Exec(q); err != nil {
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

// swapMigrations replaces the migration list for one test and restores it afterwards. The tests that use it must not
// run in parallel.
func swapMigrations(t *testing.T, m []string) {
	t.Helper()
	old := _migrations
	_migrations = m
	t.Cleanup(func() { _migrations = old })
}

func TestPragmasOnEveryConnection(t *testing.T) {
	d := openTemp(t)
	ctx := context.Background()
	var conns []*sql.Conn
	for i := 0; i < 3; i++ {
		c, err := d.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	for i, c := range conns {
		var fk, timeout int
		if err := c.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil {
			t.Fatal(err)
		}
		if err := c.QueryRowContext(ctx, `PRAGMA busy_timeout`).Scan(&timeout); err != nil {
			t.Fatal(err)
		}
		if fk != 1 || timeout != 5000 {
			t.Errorf("conn %d: foreign_keys=%d busy_timeout=%d", i, fk, timeout)
		}
		_ = c.Close()
	}
}

func TestOpenFailsWhenParentIsAFile(t *testing.T) {
	file := filepath.Join(testutil.TempDir(t), "arquivo")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(filepath.Join(file, "sub", "g.db")); err == nil {
		t.Fatal("should fail when the parent directory is a file")
	}
}

func TestOpenFailsOnACorruptFile(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	if err := os.WriteFile(path, []byte("this is not a sqlite database, it is just text garbage with more than a hundred bytes to get past the header..........."), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("a corrupt file should fail on open")
	}
}

func TestOpenCreatesFullSchema(t *testing.T) {
	d := openTemp(t)
	for _, table := range []string{"users", "sessions", "invite_codes", "sources", "deals", "deal_posts", "short_links", "topics", "topic_terms", "matches", "settings", "review_calls"} {
		if n := count(t, d, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table); n != 1 {
			t.Errorf("table %s missing", table)
		}
	}
	for _, index := range []string{"deals_product_seen", "deals_seen", "deal_posts_source_seen", "deal_posts_deal"} {
		if n := count(t, d, `SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?`, index); n != 1 {
			t.Errorf("index %s missing", index)
		}
	}
	if v := count(t, d, `PRAGMA user_version`); v != latestVersion() || v != 8 {
		t.Errorf("user_version = %d, want latest %d (8)", v, latestVersion())
	}
	if n := count(t, d, `SELECT COUNT(*) FROM pragma_table_info('deals') WHERE name = 'image_url'`); n != 1 {
		t.Error("deals.image_url missing on a new database")
	}
	if n := count(t, d, `SELECT COUNT(*) FROM pragma_table_info('matches') WHERE name = 'manual_at'`); n != 1 {
		t.Error("matches.manual_at missing on a new database")
	}
	if n := count(t, d, `SELECT COUNT(*) FROM pragma_table_info('deals') WHERE name = 'ended_at'`); n != 1 {
		t.Error("deals.ended_at missing on a new database")
	}
}

func TestSeedSourcesAndSettings(t *testing.T) {
	d := openTemp(t)
	rows, err := d.Query(`SELECT kind, handle, enabled FROM sources ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var kind, handle string
		var enabled int
		if err := rows.Scan(&kind, &handle, &enabled); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s:%s:%d", kind, handle, enabled))
	}
	want := "telegram:vrlofertas:1 telegram:escolhasegura:1 telegram:ofertaskabum:1 telegram:achadosdotb:1 promobit:promobit:1"
	if strings.Join(got, " ") != want {
		t.Errorf("sources = %v, want %s", got, want)
	}
	settings := map[string]string{}
	srows, err := d.Query(`SELECT key, value FROM settings`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srows.Close() }()
	for srows.Next() {
		var k, v string
		if err := srows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		settings[k] = v
	}
	if len(settings) != 0 { // migration 0005 moved the digest settings to the users columns
		t.Errorf("settings = %v, want none on a new database", settings)
	}
}

func TestOpenRefusesOtherSchemaVersions(t *testing.T) {
	for _, other := range []int{latestVersion() + 1, latestVersion() + 7} {
		path := filepath.Join(testutil.TempDir(t), "t.db")
		raw, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		mustExec(t, raw, `CREATE TABLE marker (x INTEGER)`)
		mustExec(t, raw, fmt.Sprintf(`PRAGMA user_version = %d`, other))
		_ = raw.Close()

		_, err = Open(path)
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("database is at schema version %d, this binary knows versions 1 to %d", other, latestVersion())) {
			t.Fatalf("v%d: want a schema version error, got %v", other, err)
		}
		raw, err = sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		v := count(t, raw, `PRAGMA user_version`)
		n := count(t, raw, `SELECT COUNT(*) FROM sqlite_master WHERE name <> 'marker'`)
		_ = raw.Close()
		if v != other || n != 0 {
			t.Errorf("v%d database was modified: version %d, extra objects %d", other, v, n)
		}
	}
}

func TestOpenIsIdempotent(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (1, 'A', 'a@x', 'h')`)
	_ = d.Close()
	d, err = Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = d.Close() }()
	if n := count(t, d, `SELECT COUNT(*) FROM users`); n != 1 {
		t.Fatalf("users = %d after reopen, want 1", n)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM sources`); n != 5 {
		t.Fatalf("sources = %d after reopen, want the 5 seeded ones", n)
	}
}

func TestOpenRefusesNewerSchemaVersion(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	newer := latestVersion() + 1
	mustExec(t, raw, fmt.Sprintf(`PRAGMA user_version = %d`, newer))
	_ = raw.Close()
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("schema version %d", newer)) {
		t.Fatalf("want a schema version error, got %v", err)
	}
}

func TestInviteCodeUserDeletedKeepsTheCode(t *testing.T) {
	d := openTemp(t)
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (1, 'A', 'a@x', 'h')`)
	mustExec(t, d, `INSERT INTO invite_codes (code_hash, expires_at, used_at, used_by) VALUES (x'01', '2026-11-15T00:00:00Z', '2026-11-14T00:00:00Z', 1)`)
	mustExec(t, d, `DELETE FROM users WHERE id = 1`)
	if n := count(t, d, `SELECT COUNT(*) FROM invite_codes WHERE used_by IS NULL AND used_at IS NOT NULL AND created_at <> ''`); n != 1 {
		t.Fatal("deleting the user should keep the used code, with used_by set to NULL")
	}
}

func TestSourceChecks(t *testing.T) {
	d := openTemp(t)
	for _, bad := range []string{
		`INSERT INTO sources (kind, name, handle) VALUES ('rss', 'X', 'xxxxx')`,
		`INSERT INTO sources (kind, name, handle) VALUES ('telegram', 'X', 'vrlofertas')`,
		`INSERT INTO sources (kind, name, handle, enabled) VALUES ('telegram', 'X', 'xxxxx', 2)`,
	} {
		if _, err := d.Exec(bad); err == nil {
			t.Errorf("%s should be refused", bad)
		}
	}
}

func TestDealPriceChecks(t *testing.T) {
	d := openTemp(t)
	mustExec(t, d, `INSERT INTO deals (id, product_key, title, url, price_cents) VALUES (1, 'k', 'T', 'https://x.test/', NULL)`)
	for _, bad := range []string{
		`UPDATE deals SET price_cents = 0 WHERE id = 1`,
		`UPDATE deals SET price_cents = -5 WHERE id = 1`,
		`UPDATE deals SET old_price_cents = 0 WHERE id = 1`,
	} {
		if _, err := d.Exec(bad); err == nil {
			t.Errorf("%s should violate a CHECK", bad)
		}
	}
}

func TestDealPostsUniqueAndCascade(t *testing.T) {
	d := openTemp(t)
	mustExec(t, d, `INSERT INTO deals (id, product_key, title, url) VALUES (1, 'k', 'T', 'https://x.test/')`)
	ins := `INSERT INTO deal_posts (deal_id, source_id, post_id, url, posted_at) VALUES (1, 1, '10', 'https://x.test/', '2026-11-30T10:00:00Z')`
	mustExec(t, d, ins)
	if _, err := d.Exec(ins); err == nil {
		t.Fatal("the same (source, post) twice should violate the UNIQUE constraint")
	}
	mustExec(t, d, `DELETE FROM deals WHERE id = 1`)
	if n := count(t, d, `SELECT COUNT(*) FROM deal_posts`); n != 0 {
		t.Fatalf("deal_posts = %d after deleting the deal, want 0", n)
	}
}

func TestTopicTermsAndMatches(t *testing.T) {
	d := openTemp(t)
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (1, 'A', 'a@x', 'h')`)
	mustExec(t, d, `INSERT INTO topics (id, name, user_id) VALUES (1, 'TV', 1)`)
	mustExec(t, d, `INSERT INTO topic_terms (topic_id, kind, term) VALUES (1, 'all', 'tv')`)
	for _, bad := range []string{
		`INSERT INTO topic_terms (topic_id, kind, term) VALUES (1, 'all', 'tv')`,
		`INSERT INTO topic_terms (topic_id, kind, term) VALUES (1, 'some', 'x')`,
		`INSERT INTO topic_terms (topic_id, kind, term) VALUES (1, 'any', '')`,
		`INSERT INTO topic_terms (topic_id, kind, term) VALUES (2, 'any', 'x')`,
		`UPDATE topics SET max_price_cents = 0`,
	} {
		if _, err := d.Exec(bad); err == nil {
			t.Errorf("%s should be refused", bad)
		}
	}
	mustExec(t, d, `INSERT INTO deals (id, product_key, title, url) VALUES (1, 'k', 'T', 'https://x.test/')`)
	mustExec(t, d, `INSERT INTO matches (deal_id, topic_id, verdict, decided_by) VALUES (1, 1, 'maybe', 'rules')`)
	for _, bad := range []string{
		`INSERT INTO matches (deal_id, topic_id, verdict, decided_by) VALUES (1, 1, 'yes', 'rules')`,
		`UPDATE matches SET verdict = 'sure'`,
		`UPDATE matches SET decided_by = 'human'`,
	} {
		if _, err := d.Exec(bad); err == nil {
			t.Errorf("%s should be refused", bad)
		}
	}
	mustExec(t, d, `DELETE FROM topics WHERE id = 1`)
	if n := count(t, d, `SELECT COUNT(*) + (SELECT COUNT(*) FROM topic_terms) FROM matches`); n != 0 {
		t.Fatalf("terms and matches should cascade on topic delete, %d rows left", n)
	}
}

func TestMigrationsRunOneStepPerVersion(t *testing.T) {
	swapMigrations(t, []string{`CREATE TABLE extra (x INTEGER)`, `ALTER TABLE extra ADD COLUMN y INTEGER`})
	path := filepath.Join(testutil.TempDir(t), "t.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, raw, _schemaSQL)
	mustExec(t, raw, `PRAGMA user_version = 1`)
	mustExec(t, raw, `INSERT INTO users (id, name, email, password_hash) VALUES (1, 'A', 'a@x', 'h')`)
	_ = raw.Close()
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	if v := count(t, d, `PRAGMA user_version`); v != 3 {
		t.Fatalf("user_version = %d, want 3", v)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM pragma_table_info('extra') WHERE name = 'y'`); n != 1 {
		t.Fatal("the second migration did not run")
	}
	if n := count(t, d, `SELECT COUNT(*) FROM users`); n != 1 {
		t.Fatal("migrating must keep the rows")
	}
}

func TestFailedMigrationKeepsVersion(t *testing.T) {
	swapMigrations(t, []string{`ALTER TABLE users ADD COLUMN nick TEXT`})
	path := filepath.Join(testutil.TempDir(t), "t.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, raw, _schemaSQL)
	mustExec(t, raw, `ALTER TABLE users ADD COLUMN nick INTEGER`) // collides with the migration
	mustExec(t, raw, `PRAGMA user_version = 1`)
	_ = raw.Close()
	if _, err := Open(path); err == nil {
		t.Fatal("the colliding migration should fail")
	}
	raw, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	var typ string
	if err := raw.QueryRow(`SELECT type FROM pragma_table_info('users') WHERE name = 'nick'`).Scan(&typ); err != nil {
		t.Fatal(err)
	}
	if v := count(t, raw, `PRAGMA user_version`); v != 1 || typ != "INTEGER" {
		t.Fatalf("partial migration: version %d, column type %q", v, typ)
	}
}

func TestUpgradeMakesPreMigrationCopy(t *testing.T) {
	swapMigrations(t, []string{`CREATE TABLE extra (x INTEGER)`})
	path := filepath.Join(testutil.TempDir(t), "t.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, raw, _schemaSQL)
	mustExec(t, raw, `PRAGMA user_version = 1`)
	mustExec(t, raw, `INSERT INTO users (id, name, email, password_hash) VALUES (1, 'A', 'a@x', 'h')`)
	_ = raw.Close()
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = d.Close()
	cp, err := sql.Open("sqlite", path+".pre-v1.bak")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cp.Close() }()
	v := count(t, cp, `PRAGMA user_version`)
	users := count(t, cp, `SELECT COUNT(*) FROM users`)
	extra := count(t, cp, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'extra'`)
	if v != 1 || users != 1 || extra != 0 {
		t.Fatalf("copy: version %d, users %d, new table %d; want 1, 1, 0", v, users, extra)
	}
}

func TestFreshDatabaseMakesNoCopy(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = d.Close()
	if m, _ := filepath.Glob(path + ".pre-v*.bak"); len(m) != 0 {
		t.Fatalf("unexpected copies %v", m)
	}
}

func TestStalePreMigrationCopyIsMovedAsideAndRefreshed(t *testing.T) {
	swapMigrations(t, []string{`CREATE TABLE extra (x INTEGER)`})
	path := filepath.Join(testutil.TempDir(t), "t.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, raw, _schemaSQL)
	mustExec(t, raw, `PRAGMA user_version = 1`)
	_ = raw.Close()
	if err := os.WriteFile(path+".pre-v1.bak", []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".pre-v1.bak.tmp", []byte("partial"), 0o600); err != nil { // a leftover of a killed copy
		t.Fatal(err)
	}
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = d.Close()
	kept, _ := filepath.Glob(path + ".pre-v1.bak.2*")
	if len(kept) != 1 {
		t.Fatalf("old copy should be kept under a timestamped name, got %v", kept)
	}
	if b, _ := os.ReadFile(kept[0]); string(b) != "old" {
		t.Fatal("moved copy lost its content")
	}
	if _, err := os.Stat(path + ".pre-v1.bak.tmp"); err == nil {
		t.Fatal("temporary copy left behind")
	}
	cp, err := sql.Open("sqlite", path+".pre-v1.bak")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cp.Close() }()
	var v int
	if err := cp.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != 1 {
		t.Fatalf("fresh copy: version %d, err %v", v, err)
	}
}

// TestMigration0002KeepsDealsAndAddsEndedAt checks the first migration on a database at the v1 baseline: the deals
// stay, ended_at is added empty, and a copy of the v1 database is saved for a rollback.
func TestMigration0002KeepsDealsAndAddsEndedAt(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	shipped := _migrations
	func() {
		swapMigrations(t, nil) // build a v1 database, as production was before this migration
		d, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = d.Close() }()
		mustExec(t, d, `INSERT INTO deals (id, product_key, title, url) VALUES (1, 'k', 'TV LG OLED C6', 'https://x/')`)
		if v := count(t, d, `PRAGMA user_version`); v != 1 {
			t.Fatalf("baseline user_version = %d, want 1", v)
		}
	}()
	_migrations = shipped

	d, err := Open(path)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	defer func() { _ = d.Close() }()
	if v := count(t, d, `PRAGMA user_version`); v != latestVersion() {
		t.Errorf("user_version = %d, want %d", v, latestVersion())
	}
	if n := count(t, d, `SELECT COUNT(*) FROM deals WHERE id = 1 AND title = 'TV LG OLED C6' AND ended_at IS NULL`); n != 1 {
		t.Error("the deal did not survive the migration with ended_at empty")
	}
	if _, err := os.Stat(path + ".pre-v1.bak"); err != nil {
		t.Errorf("no copy of the v1 database: %v", err)
	}
}

// openAtV4 builds a database as production was before migration 0005: the shipped migrations 0002 to 0004 applied.
func openAtV4(t *testing.T, path string) *sql.DB {
	t.Helper()
	swapMigrations(t, _migrations[:3])
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if v := count(t, d, `PRAGMA user_version`); v != 4 {
		t.Fatalf("user_version = %d, want 4", v)
	}
	return d
}

// TestMigration0005MovesTheDigestAndClaimsTheTopics checks the users migration on a database with data: the first
// account becomes the administrator and owns every topic, the old digest settings move to its columns, and a copy of
// the v4 database is saved.
func TestMigration0005MovesTheDigestAndClaimsTheTopics(t *testing.T) {
	tests := []struct {
		name     string
		hour     string // the old digest_hour setting; "" means the row is absent
		wantHour int
	}{
		{name: "a valid hour", hour: "7", wantHour: 7},
		{name: "midnight", hour: "0", wantHour: 0},
		{name: "not a number", hour: "noite", wantHour: 20},
		{name: "above the range", hour: "24", wantHour: 20},
		{name: "negative", hour: "-3", wantHour: 20},
		{name: "no row", hour: "", wantHour: 20},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(testutil.TempDir(t), "t.db")
			shipped := _migrations
			d := openAtV4(t, path)
			mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (3, 'Gustavo', 'g@x', 'h'), (9, 'Outra', 'o@x', 'h')`)
			mustExec(t, d, `INSERT INTO topics (id, name) VALUES (1, 'TV'), (2, 'Geladeira')`)
			mustExec(t, d, `INSERT INTO deals (id, product_key, title, url) VALUES (1, 'k', 'T', 'https://x.test/')`)
			mustExec(t, d, `INSERT INTO matches (deal_id, topic_id, verdict, decided_by) VALUES (1, 1, 'maybe', 'rules')`)
			mustExec(t, d, `DELETE FROM settings WHERE key IN ('digest_enabled', 'digest_hour')`)
			mustExec(t, d, `INSERT INTO settings (key, value) VALUES ('digest_enabled', '0'), ('digest_last_sent', '2026-11-29'), ('review_paused_until', 'x')`)
			if tt.hour != "" {
				mustExec(t, d, fmt.Sprintf(`INSERT INTO settings (key, value) VALUES ('digest_hour', '%s')`, tt.hour))
			}
			_ = d.Close()

			_migrations = shipped // the cleanup of openAtV4 restores it too
			d, err := Open(path)
			if err != nil {
				t.Fatalf("migrate: %v", err)
			}
			defer func() { _ = d.Close() }()
			if v := count(t, d, `PRAGMA user_version`); v != latestVersion() {
				t.Errorf("user_version = %d, want %d", v, latestVersion())
			}
			if n := count(t, d, `SELECT COUNT(*) FROM users WHERE id = 3 AND is_admin = 1`) + count(t, d, `SELECT COUNT(*) FROM users WHERE id = 9 AND is_admin = 0`); n != 2 {
				t.Error("the first account should be the only administrator")
			}
			if n := count(t, d, `SELECT COUNT(*) FROM topics WHERE user_id = 3`); n != 2 {
				t.Errorf("%d topics owned by the first account, want 2", n)
			}
			if n := count(t, d, `SELECT COUNT(*) FROM matches WHERE topic_id = 1`); n != 1 {
				t.Error("the match did not survive")
			}
			var enabled, hour int
			var last string
			if err := d.QueryRow(`SELECT digest_enabled, digest_hour, digest_last_sent FROM users WHERE id = 3`).Scan(&enabled, &hour, &last); err != nil {
				t.Fatal(err)
			}
			if enabled != 0 || hour != tt.wantHour || last != "2026-11-29" {
				t.Errorf("digest columns = %d, %d, %q; want 0, %d, 2026-11-29", enabled, hour, last, tt.wantHour)
			}
			if n := count(t, d, `SELECT COUNT(*) FROM users WHERE id = 9 AND digest_enabled = 1 AND digest_hour = 20 AND digest_last_sent = '' AND digest_to = '' AND push_topic IS NULL`); n != 1 {
				t.Error("the other account should keep the column defaults")
			}
			if n := count(t, d, `SELECT COUNT(*) FROM settings WHERE key IN ('digest_enabled', 'digest_hour', 'digest_last_sent')`); n != 0 {
				t.Error("the digest settings rows should be gone")
			}
			if n := count(t, d, `SELECT COUNT(*) FROM settings WHERE key = 'review_paused_until'`); n != 1 {
				t.Error("other settings must stay")
			}
			if _, err := os.Stat(path + ".pre-v4.bak"); err != nil {
				t.Errorf("no copy of the v4 database: %v", err)
			}
		})
	}
}

// TestMigration0005OnAnEmptyDatabase checks the migration when there are no users or topics (a fresh install, or a
// v4 database nobody signed up on): it must still apply, and make nobody an administrator.
func TestMigration0005OnAnEmptyDatabase(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	shipped := _migrations
	d := openAtV4(t, path)
	_ = d.Close()
	_migrations = shipped
	d, err := Open(path)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	defer func() { _ = d.Close() }()
	if v := count(t, d, `PRAGMA user_version`); v != latestVersion() {
		t.Errorf("user_version = %d, want %d", v, latestVersion())
	}
	if n := count(t, d, `SELECT COUNT(*) FROM users`); n != 0 {
		t.Errorf("%d users, want none", n)
	}
}

// TestMigration0005TopicsWithoutUsersStayUnowned checks a v4 database that has topics but no account yet: the topics
// stay without an owner (the first person to sign up does not inherit them) and nobody is made administrator.
func TestMigration0005TopicsWithoutUsersStayUnowned(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	shipped := _migrations
	d := openAtV4(t, path)
	mustExec(t, d, `INSERT INTO topics (id, name) VALUES (1, 'TV'), (2, 'Geladeira')`)
	_ = d.Close()
	_migrations = shipped
	d, err := Open(path)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	defer func() { _ = d.Close() }()
	if v := count(t, d, `PRAGMA user_version`); v != len(shipped)+1 {
		t.Errorf("user_version = %d, want %d", v, len(shipped)+1)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM topics WHERE user_id IS NULL`); n != 2 {
		t.Errorf("%d unowned topics, want 2", n)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM users`) + count(t, d, `SELECT COUNT(*) FROM users WHERE is_admin = 1`); n != 0 {
		t.Errorf("no account should exist, found %d rows", n)
	}
}

// TestTopicOwnerIsDeletedWithTheUser checks that topics.user_id cascades, so removing a person removes their topics.
func TestTopicOwnerIsDeletedWithTheUser(t *testing.T) {
	d := openTemp(t)
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (1, 'A', 'a@x', 'h')`)
	mustExec(t, d, `INSERT INTO topics (id, name, user_id) VALUES (1, 'TV', 1)`)
	mustExec(t, d, `DELETE FROM users WHERE id = 1`)
	if n := count(t, d, `SELECT COUNT(*) FROM topics`); n != 0 {
		t.Fatalf("%d topics left, want 0", n)
	}
}

// openAtV5 builds a database as production was before migration 0006: the shipped migrations 0002 to 0005 applied.
func openAtV5(t *testing.T, path string) *sql.DB {
	t.Helper()
	swapMigrations(t, _migrations[:4])
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if v := count(t, d, `PRAGMA user_version`); v != 5 {
		t.Fatalf("user_version = %d, want 5", v)
	}
	return d
}

// TestMigration0006EveryoneFollowsEverySource checks the per-person sources migration on a v5 database with two
// accounts, a source switched off and a channel somebody added: each account follows every source with the switch
// copied, the five shipped sources are flagged as defaults and the added one is not, and a copy of the v5 database
// is saved.
func TestMigration0006EveryoneFollowsEverySource(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	shipped := _migrations
	d := openAtV5(t, path)
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (3, 'Gustavo', 'g@x', 'h'), (9, 'Outra', 'o@x', 'h')`)
	mustExec(t, d, `UPDATE sources SET enabled = 0 WHERE handle = 'escolhasegura'`)
	mustExec(t, d, `INSERT INTO sources (kind, name, handle) VALUES ('telegram', '@achadinhos_br', 'achadinhos_br')`)
	_ = d.Close()

	_migrations = shipped[:5]
	d, err := Open(path)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	defer func() { _ = d.Close() }()
	if v := count(t, d, `PRAGMA user_version`); v != 6 {
		t.Errorf("user_version = %d, want 6", v)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM user_sources`); n != 12 {
		t.Errorf("%d follows, want 2 users x 6 sources = 12", n)
	}
	for _, user := range []int{3, 9} {
		if n := count(t, d, `SELECT COUNT(*) FROM user_sources WHERE user_id = ? AND enabled = 0`, user); n != 1 {
			t.Errorf("user %d: %d switched off, want 1", user, n)
		}
		if n := count(t, d, `SELECT COUNT(*) FROM user_sources us JOIN sources s ON s.id = us.source_id
			WHERE us.user_id = ? AND s.handle = 'escolhasegura' AND us.enabled = 0`, user); n != 1 {
			t.Errorf("user %d: the switched-off source was not copied as off", user)
		}
	}
	if n := count(t, d, `SELECT COUNT(*) FROM sources WHERE is_default = 1`); n != 5 {
		t.Errorf("%d default sources, want the 5 shipped", n)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM sources WHERE handle = 'achadinhos_br' AND is_default = 0`); n != 1 {
		t.Error("an added channel must not be a default")
	}
	if _, err := os.Stat(path + ".pre-v5.bak"); err != nil {
		t.Errorf("no copy of the v5 database: %v", err)
	}
}

// TestFreshDatabaseHasDefaultSourcesAndNoFollows checks a new install: the seeded sources are the defaults, so the
// first sign-up follows them, and nobody follows anything yet.
func TestFreshDatabaseHasDefaultSourcesAndNoFollows(t *testing.T) {
	d := openTemp(t)
	if n := count(t, d, `SELECT COUNT(*) FROM sources WHERE is_default = 1`); n != 5 {
		t.Errorf("%d default sources, want 5", n)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM user_sources`); n != 0 {
		t.Errorf("%d follows on a new database, want 0", n)
	}
}

// TestUserSourcesCascade checks that removing a person or a source removes the follows that point at it.
func TestUserSourcesCascade(t *testing.T) {
	d := openTemp(t)
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (1, 'A', 'a@x', 'h'), (2, 'B', 'b@x', 'h')`)
	mustExec(t, d, `INSERT INTO user_sources (user_id, source_id) VALUES (1, 1), (1, 2), (2, 1)`)
	mustExec(t, d, `DELETE FROM users WHERE id = 1`)
	if n := count(t, d, `SELECT COUNT(*) FROM user_sources`); n != 1 {
		t.Fatalf("%d follows after deleting a user, want 1", n)
	}
	mustExec(t, d, `DELETE FROM sources WHERE id = 1`)
	if n := count(t, d, `SELECT COUNT(*) FROM user_sources`); n != 0 {
		t.Fatalf("%d follows after deleting a source, want 0", n)
	}
}

// rollbackSQL returns the statements the header of migration 0006 documents as the manual rollback.
func rollbackSQL(t *testing.T) string {
	t.Helper()
	_, after, ok := strings.Cut(_migrations[len(_migrations)-1], "or run\n")
	if !ok {
		t.Fatal("the header of migration 0006 no longer documents the rollback SQL")
	}
	var out []string
	for _, line := range strings.Split(after, "\n") {
		rest, ok := strings.CutPrefix(line, "--   ")
		if !ok {
			break
		}
		out = append(out, rest)
	}
	return strings.Join(out, "\n")
}

// TestMigration0006RollbackSQLWorks runs the rollback documented in the migration header on a migrated database: it
// must succeed, put the version back to 5 and leave the sources, and the migration must apply again afterwards.
func TestMigration0006RollbackSQLWorks(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	shipped := _migrations
	d := openAtV5(t, path)
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (3, 'Gustavo', 'g@x', 'h')`)
	_ = d.Close()
	_migrations = shipped[:5]
	d, err := Open(path)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	sources := count(t, d, `SELECT COUNT(*) FROM sources`)
	stmts := rollbackSQL(t)
	if !strings.Contains(stmts, "DROP COLUMN is_default") || !strings.Contains(stmts, "user_version = 5") {
		t.Fatalf("rollback SQL = %q", stmts)
	}
	if _, err := d.Exec(stmts); err != nil {
		t.Fatalf("the documented rollback fails: %v", err)
	}
	if v := count(t, d, `PRAGMA user_version`); v != 5 {
		t.Errorf("user_version = %d after the rollback, want 5", v)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'user_sources'`); n != 0 {
		t.Error("user_sources still exists after the rollback")
	}
	if n := count(t, d, `SELECT COUNT(*) FROM pragma_table_info('sources') WHERE name = 'is_default'`); n != 0 {
		t.Error("sources.is_default still exists after the rollback")
	}
	if n := count(t, d, `SELECT COUNT(*) FROM sources`); n != sources {
		t.Errorf("%d sources after the rollback, want %d", n, sources)
	}
	_ = d.Close()
	d, err = Open(path)
	if err != nil {
		t.Fatalf("migrating again after the rollback: %v", err)
	}
	defer func() { _ = d.Close() }()
	if v := count(t, d, `PRAGMA user_version`); v != 6 {
		t.Errorf("user_version = %d after migrating again, want 6", v)
	}
}

// TestMigration0006CopyIsTheV5Database checks what the copy taken before the migration holds, since restoring it is
// the safe rollback: version 5, the old schema, the people, and nothing of the new table.
func TestMigration0006CopyIsTheV5Database(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	shipped := _migrations
	d := openAtV5(t, path)
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (3, 'Gustavo', 'g@x', 'h')`)
	_ = d.Close()
	_migrations = shipped[:5]
	d, err := Open(path)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	_ = d.Close()
	cp, err := sql.Open("sqlite", path+".pre-v5.bak")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cp.Close() }()
	if v := count(t, cp, `PRAGMA user_version`); v != 5 {
		t.Errorf("copy user_version = %d, want 5", v)
	}
	if n := count(t, cp, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'user_sources'`); n != 0 {
		t.Error("the copy already has user_sources")
	}
	if n := count(t, cp, `SELECT COUNT(*) FROM pragma_table_info('sources') WHERE name = 'is_default'`); n != 0 {
		t.Error("the copy already has sources.is_default")
	}
	if n := count(t, cp, `SELECT COUNT(*) FROM users`); n != 1 {
		t.Errorf("copy has %d users, want 1", n)
	}
}

// TestMigration0006WithNoUsers checks a v5 database nobody signed up in, with a source switched off: nothing is
// followed, the shipped sources are the defaults, and the switched-off source stays in the catalog.
func TestMigration0006WithNoUsers(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	shipped := _migrations
	d := openAtV5(t, path)
	mustExec(t, d, `UPDATE sources SET enabled = 0 WHERE handle = 'promobit'`)
	_ = d.Close()
	_migrations = shipped[:5]
	d, err := Open(path)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	defer func() { _ = d.Close() }()
	if n := count(t, d, `SELECT COUNT(*) FROM user_sources`); n != 0 {
		t.Errorf("%d follows with no users, want 0", n)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM sources WHERE is_default = 1`); n != 5 {
		t.Errorf("%d defaults, want 5", n)
	}
	if v := count(t, d, `PRAGMA user_version`); v != 6 {
		t.Errorf("user_version = %d, want 6", v)
	}
}

// openAtV6 builds a database as production was before migration 0007: the shipped migrations 0002 to 0006 applied.
func openAtV6(t *testing.T, path string) *sql.DB {
	t.Helper()
	swapMigrations(t, _migrations[:5])
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if v := count(t, d, `PRAGMA user_version`); v != 6 {
		t.Fatalf("user_version = %d, want 6", v)
	}
	return d
}

// TestMigration0007EndedTTL checks the ended-deals migration on a v6 database: every account gets the 3-day limit,
// deals have no check time, a limit outside 0 to 30 is refused, and a copy of the v6 database is saved.
func TestMigration0007EndedTTL(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	shipped := _migrations
	d := openAtV6(t, path)
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (3, 'Gustavo', 'g@x', 'h'), (9, 'Outra', 'o@x', 'h')`)
	mustExec(t, d, `INSERT INTO deals (id, product_key, title, url, first_seen_at) VALUES (1, 'k', 'TV', 'https://x/1', '2026-11-30T10:00:00Z')`)
	_ = d.Close()

	_migrations = shipped[:6]
	d, err := Open(path)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	defer func() { _ = d.Close() }()
	if v := count(t, d, `PRAGMA user_version`); v != 7 {
		t.Errorf("user_version = %d, want 7", v)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM users WHERE ended_ttl_days = 3`); n != 2 {
		t.Errorf("%d accounts with the default limit, want 2", n)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM deals WHERE ended_checked_at IS NULL`); n != 1 {
		t.Errorf("%d deals with no check time, want the 1 existing deal", n)
	}
	for _, bad := range []int{-1, 31} {
		if _, err := d.Exec(`UPDATE users SET ended_ttl_days = ? WHERE id = 3`, bad); err == nil {
			t.Errorf("ended_ttl_days = %d was accepted", bad)
		}
	}
	for _, ok := range []int{0, 30} {
		if _, err := d.Exec(`UPDATE users SET ended_ttl_days = ? WHERE id = 3`, ok); err != nil {
			t.Errorf("ended_ttl_days = %d refused: %v", ok, err)
		}
	}
	cp, err := sql.Open("sqlite", path+".pre-v6.bak")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cp.Close() }()
	if v := count(t, cp, `PRAGMA user_version`); v != 6 {
		t.Errorf("copy user_version = %d, want 6", v)
	}
	if n := count(t, cp, `SELECT COUNT(*) FROM pragma_table_info('users') WHERE name = 'ended_ttl_days'`); n != 0 {
		t.Error("the copy already has users.ended_ttl_days")
	}
}

// TestMigration0007RollbackSQLWorks runs the rollback documented in the header of migration 0007: it must succeed,
// put the version back to 6 and drop both columns, and the migration must apply again afterwards.
func TestMigration0007RollbackSQLWorks(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	shipped := _migrations
	d := openAtV6(t, path)
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (3, 'Gustavo', 'g@x', 'h')`)
	_ = d.Close()
	_migrations = shipped[:6]
	d, err := Open(path)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	stmts := rollbackSQL(t)
	if !strings.Contains(stmts, "DROP COLUMN ended_ttl_days") || !strings.Contains(stmts, "user_version = 6") {
		t.Fatalf("rollback SQL = %q", stmts)
	}
	if _, err := d.Exec(stmts); err != nil {
		t.Fatalf("the documented rollback fails: %v", err)
	}
	if v := count(t, d, `PRAGMA user_version`); v != 6 {
		t.Errorf("user_version = %d after the rollback, want 6", v)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM pragma_table_info('users') WHERE name = 'ended_ttl_days'`); n != 0 {
		t.Error("users.ended_ttl_days still exists after the rollback")
	}
	if n := count(t, d, `SELECT COUNT(*) FROM pragma_table_info('deals') WHERE name = 'ended_checked_at'`); n != 0 {
		t.Error("deals.ended_checked_at still exists after the rollback")
	}
	_ = d.Close()
	d, err = Open(path)
	if err != nil {
		t.Fatalf("migrating again after the rollback: %v", err)
	}
	defer func() { _ = d.Close() }()
	if v := count(t, d, `PRAGMA user_version`); v != 7 {
		t.Errorf("user_version = %d after migrating again, want 7", v)
	}
}

// openAtV7 builds a database as production was before migration 0008: the shipped migrations 0002 to 0007 applied.
func openAtV7(t *testing.T, path string) *sql.DB {
	t.Helper()
	swapMigrations(t, _migrations[:6])
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if v := count(t, d, `PRAGMA user_version`); v != 7 {
		t.Fatalf("user_version = %d, want 7", v)
	}
	return d
}

// TestMigration0008MinPrice checks the minimum-price migration on a v7 database: existing topics have no minimum,
// a minimum must be above zero, and a copy of the v7 database is saved.
func TestMigration0008MinPrice(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	shipped := _migrations
	d := openAtV7(t, path)
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (3, 'Gustavo', 'g@x', 'h')`)
	mustExec(t, d, `INSERT INTO topics (id, name, path, max_price_cents, created_at, user_id) VALUES (1, 'PS5', 'ps5', 300000, '2026-12-01T10:00:00Z', 3)`)
	_ = d.Close()

	_migrations = shipped
	d, err := Open(path)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	defer func() { _ = d.Close() }()
	if v := count(t, d, `PRAGMA user_version`); v != 8 {
		t.Errorf("user_version = %d, want 8", v)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM topics WHERE min_price_cents IS NULL AND max_price_cents = 300000`); n != 1 {
		t.Errorf("%d topics kept with no minimum, want the 1 existing topic", n)
	}
	for _, bad := range []int{0, -1} {
		if _, err := d.Exec(`UPDATE topics SET min_price_cents = ? WHERE id = 1`, bad); err == nil {
			t.Errorf("min_price_cents = %d was accepted", bad)
		}
	}
	if _, err := d.Exec(`UPDATE topics SET min_price_cents = 150000 WHERE id = 1`); err != nil {
		t.Errorf("min_price_cents = 150000 refused: %v", err)
	}
	cp, err := sql.Open("sqlite", path+".pre-v7.bak")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cp.Close() }()
	if v := count(t, cp, `PRAGMA user_version`); v != 7 {
		t.Errorf("copy user_version = %d, want 7", v)
	}
	if n := count(t, cp, `SELECT COUNT(*) FROM pragma_table_info('topics') WHERE name = 'min_price_cents'`); n != 0 {
		t.Error("the copy already has topics.min_price_cents")
	}
}

// TestMigration0008RollbackSQLWorks runs the rollback documented in the header of migration 0008: it must succeed,
// put the version back to 7 and drop the column, and the migration must apply again afterwards.
func TestMigration0008RollbackSQLWorks(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	shipped := _migrations
	d := openAtV7(t, path)
	_ = d.Close()
	_migrations = shipped
	d, err := Open(path)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	stmts := rollbackSQL(t)
	if !strings.Contains(stmts, "DROP COLUMN min_price_cents") || !strings.Contains(stmts, "user_version = 7") {
		t.Fatalf("rollback SQL = %q", stmts)
	}
	if _, err := d.Exec(stmts); err != nil {
		t.Fatalf("the documented rollback fails: %v", err)
	}
	if v := count(t, d, `PRAGMA user_version`); v != 7 {
		t.Errorf("user_version = %d after the rollback, want 7", v)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM pragma_table_info('topics') WHERE name = 'min_price_cents'`); n != 0 {
		t.Error("topics.min_price_cents still exists after the rollback")
	}
	_ = d.Close()
	d, err = Open(path)
	if err != nil {
		t.Fatalf("migrating again after the rollback: %v", err)
	}
	defer func() { _ = d.Close() }()
	if v := count(t, d, `PRAGMA user_version`); v != 8 {
		t.Errorf("user_version = %d after migrating again, want 8", v)
	}
}
