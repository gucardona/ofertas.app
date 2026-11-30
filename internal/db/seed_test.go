package db

import (
	"context"
	"database/sql"
	"testing"
)

// seedState reads what SeedAdmin may change: the administrator's and the other account's notification fields, and
// whether the admin_seeded marker exists.
type seedState struct {
	adminTopic, adminTo, otherTopic, otherTo string
	seeded                                   bool
}

// readSeed returns the notification fields of users 1 (administrator) and 2, with NULL read as "<null>".
func readSeed(t *testing.T, d *sql.DB) seedState {
	t.Helper()
	var s seedState
	if err := d.QueryRow(`SELECT COALESCE(push_topic, '<null>'), digest_to FROM users WHERE id = 1`).Scan(&s.adminTopic, &s.adminTo); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT COALESCE(push_topic, '<null>'), digest_to FROM users WHERE id = 2`).Scan(&s.otherTopic, &s.otherTo); err != nil {
		t.Fatal(err)
	}
	s.seeded = count(t, d, `SELECT COUNT(*) FROM settings WHERE key = 'admin_seeded' AND value = '1'`) == 1
	return s
}

// seedDB opens a database with an administrator (id 1) and a second account (id 2), both with no push topic.
func seedDB(t *testing.T) *sql.DB {
	t.Helper()
	d := openTemp(t)
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash, is_admin) VALUES (1, 'Ana', 'a@x', 'h', 1), (2, 'Bia', 'b@x', 'h', 0)`)
	return d
}

func TestSeedAdminCopiesTheEnvironmentOnce(t *testing.T) {
	d := seedDB(t)
	ctx := context.Background()
	if err := SeedAdmin(ctx, d, "topic-from-env", "me@example.com"); err != nil {
		t.Fatal(err)
	}
	want := seedState{adminTopic: "topic-from-env", adminTo: "me@example.com", otherTopic: "<null>", seeded: true}
	if got := readSeed(t, d); got != want {
		t.Fatalf("after the first start: %+v, want %+v", got, want)
	}

	// the person turns pushes off and clears the address; a restart, even with other values, must not undo it
	mustExec(t, d, `UPDATE users SET push_topic = NULL, digest_to = '' WHERE id = 1`)
	if err := SeedAdmin(ctx, d, "topic-from-env", "me@example.com"); err != nil {
		t.Fatal(err)
	}
	want = seedState{adminTopic: "<null>", otherTopic: "<null>", seeded: true}
	if got := readSeed(t, d); got != want {
		t.Fatalf("after a second start: %+v, want %+v", got, want)
	}
}

func TestSeedAdminFillsOnlyEmptyFields(t *testing.T) {
	tests := []struct {
		name  string
		setup string
		want  seedState
	}{
		{"both empty", ``, seedState{adminTopic: "env-topic", adminTo: "env@example.com", otherTopic: "<null>", seeded: true}},
		{"topic already set", `UPDATE users SET push_topic = 'own' WHERE id = 1`, seedState{adminTopic: "own", adminTo: "env@example.com", otherTopic: "<null>", seeded: true}},
		{"address already set", `UPDATE users SET digest_to = 'own@example.com' WHERE id = 1`, seedState{adminTopic: "env-topic", adminTo: "own@example.com", otherTopic: "<null>", seeded: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := seedDB(t)
			if tt.setup != "" {
				mustExec(t, d, tt.setup)
			}
			if err := SeedAdmin(context.Background(), d, "env-topic", "env@example.com"); err != nil {
				t.Fatal(err)
			}
			if got := readSeed(t, d); got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSeedAdminWithNothingSetStillMarksItDone(t *testing.T) {
	d := seedDB(t)
	if err := SeedAdmin(context.Background(), d, "", ""); err != nil {
		t.Fatal(err)
	}
	want := seedState{adminTopic: "<null>", otherTopic: "<null>", seeded: true}
	if got := readSeed(t, d); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestSeedAdminWaitsForTheFirstAccount(t *testing.T) {
	d := openTemp(t) // a fresh install: nobody has signed up yet
	if err := SeedAdmin(context.Background(), d, "env-topic", "env@example.com"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM settings WHERE key = 'admin_seeded'`); n != 0 {
		t.Fatal("with no administrator the seed must not be marked done")
	}
}
