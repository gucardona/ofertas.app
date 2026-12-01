package auth_test

import (
	"encoding/base64"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"ofertas/internal/api/apitest"
	"ofertas/internal/api/auth"
	"ofertas/internal/api/httpx"
	"ofertas/internal/config"
)

func TestRegistrationMode(t *testing.T) {
	tests := []struct {
		name  string
		users int
		code  bool
		want  auth.RegistrationMode
	}{
		{"empty database is open, even with a code available", 0, true, auth.ModeOpen},
		{"empty database with no code available is open", 0, false, auth.ModeOpen},
		{"users exist and a code is available", 1, true, auth.ModeCode},
		{"users exist and there is no code", 1, false, auth.ModeClosed},
		{"many users and a code", 40, true, auth.ModeCode},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := auth.ModeFor(tc.users, tc.code); got != tc.want {
				t.Errorf("auth.ModeFor(%d, %v) = %q, want %q", tc.users, tc.code, got, tc.want)
			}
		})
	}
}

// signUp posts a registration and returns the status; it does not keep the session.
func signUp(app *apitest.App, email, code string) (int, httpx.APIError) {
	app.T().Helper()
	var res struct {
		Error httpx.APIError `json:"error"`
	}
	c := app.Anon()
	body := map[string]any{"name": "Pessoa", "email": email, "password": "senha-segura"}
	if code != "" {
		body["inviteCode"] = code
	}
	status := c.DoRaw("POST", "/api/auth/register", body, &res)
	return status, res.Error
}

// registrationModeOf returns the mode GET /api/auth/registration reports.
func registrationModeOf(t *testing.T, app *apitest.App) string {
	t.Helper()
	var res struct {
		Mode string `json:"mode"`
	}
	app.Anon().Do("GET", "/api/auth/registration", nil, 200, &res)
	return res.Mode
}

func TestRegistrationEndpointReportsTheMode(t *testing.T) {
	app := apitest.New(t)
	if m := registrationModeOf(t, app); m != "open" {
		t.Fatalf("fresh database: mode %q, want open", m)
	}
	app.Register("Ana", "ana@example.com")
	if m := registrationModeOf(t, app); m != "closed" {
		t.Fatalf("after the first user, with no invite: mode %q, want closed", m)
	}
	app.NewInvite()
	if m := registrationModeOf(t, app); m != "code" {
		t.Fatalf("with a valid invite: mode %q, want code", m)
	}
}

func TestFirstAccountNeedsNoCode(t *testing.T) {
	app := apitest.New(t)
	if status, _ := signUp(app, "ana@example.com", "a-wrong-code-is-ignored"); status != http.StatusCreated {
		t.Fatalf("first account: status %d, want 201", status)
	}
}

func TestLaterAccountsNeedTheInviteCode(t *testing.T) {
	app := apitest.New(t)
	app.Register("Ana", "ana@example.com")

	code := app.NewInvite()
	missing, missingErr := signUp(app, "bia@example.com", "")
	wrong, wrongErr := signUp(app, "bia@example.com", "not-the-right-code")
	if missing != http.StatusForbidden || wrong != http.StatusForbidden {
		t.Fatalf("missing/wrong code: %d/%d, want 403/403", missing, wrong)
	}
	if missingErr.Message != wrongErr.Message || missingErr.Code != "forbidden" {
		t.Errorf("a wrong and a missing code must look the same: %+v vs %+v", missingErr, wrongErr)
	}
	// the rest of the validation still runs behind the gate, and a refused sign-up does not use the code up
	if status, _ := signUp(app, "ana@example.com", code); status != http.StatusConflict {
		t.Fatalf("duplicate email with the right code: status %d, want 409", status)
	}
	if status, _ := signUp(app, "bia@example.com", code); status != http.StatusCreated {
		t.Fatalf("right code: status %d, want 201", status)
	}
}

func TestSameEmailInAnotherCaseIsAConflictAndKeepsTheInvite(t *testing.T) {
	app := apitest.New(t)
	app.Register("Ana", "ana@example.com")
	code := app.NewInvite()
	if status, _ := signUp(app, "ANA@Example.com ", code); status != http.StatusConflict {
		t.Fatalf("same e-mail, other case and padding: status %d, want 409", status)
	}
	if status, _ := signUp(app, "bia@example.com", code); status != http.StatusCreated {
		t.Fatalf("the same invite for another e-mail: status %d, want 201", status)
	}
}

func TestSignupIsClosedWithoutACode(t *testing.T) {
	app := apitest.New(t)
	app.Register("Ana", "ana@example.com")
	if status, _ := signUp(app, "bia@example.com", "anything-at-all"); status != http.StatusForbidden {
		t.Fatalf("status %d, want 403", status)
	}
}

func TestTheOldFixedInviteCodeOpensNothing(t *testing.T) {
	cfg, err := config.Load(func(k string) string {
		if k == "OFERTAS_INVITE_CODE" {
			return "open-sesame-42"
		}
		return ""
	})
	if err != nil || !cfg.InviteCodeIgnored {
		t.Fatalf("config: %v, ignored = %v", err, cfg.InviteCodeIgnored)
	}
	app := apitest.New(t)
	app.Register("Ana", "ana@example.com")
	if status, _ := signUp(app, "bia@example.com", "open-sesame-42"); status != http.StatusForbidden {
		t.Fatalf("status %d, want 403: only a code made by `ofertas invite` signs anyone up", status)
	}
}

func TestOnlyOneFirstAccountWhenTwoSignUpAtOnce(t *testing.T) {
	app := apitest.New(t)
	statuses := make([]int, 2)
	var wg sync.WaitGroup
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i], _ = signUp(app, []string{"a@example.com", "b@example.com"}[i], "")
		}()
	}
	wg.Wait()
	created, forbidden := 0, 0
	for _, s := range statuses {
		switch s {
		case http.StatusCreated:
			created++
		case http.StatusForbidden:
			forbidden++
		}
	}
	if created != 1 || forbidden != 1 {
		t.Fatalf("statuses %v: want exactly one 201 and one 403", statuses)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM users`); n != 1 {
		t.Fatalf("%d users, want 1", n)
	}
}

func TestSignupAttemptsAreRateLimited(t *testing.T) {
	app := apitest.New(t)
	app.Register("Ana", "ana@example.com")
	code := app.NewInvite()
	// Ana's own sign-up counted as the first of the 10 allowed attempts
	for i := 0; i < 9; i++ {
		if status, _ := signUp(app, "x@example.com", "wrong-code-12345"); status != http.StatusForbidden {
			t.Fatalf("attempt %d: status %d, want 403", i+1, status)
		}
	}
	if status, _ := signUp(app, "x@example.com", code); status != http.StatusTooManyRequests {
		t.Fatalf("10th failed attempt: status %d, want 429 even with the right code", status)
	}
}

// adminOf reads users.is_admin and push_topic of the account with the e-mail.
func adminOf(t *testing.T, app *apitest.App, email string) (isAdmin bool, pushTopic string) {
	t.Helper()
	var topic *string
	if err := app.Server().DB.QueryRow(`SELECT is_admin, push_topic FROM users WHERE email = ?`, email).Scan(&isAdmin, &topic); err != nil {
		t.Fatal(err)
	}
	if topic != nil {
		pushTopic = *topic
	}
	return isAdmin, pushTopic
}

func TestFirstAccountIsTheAdministratorAndInvitedOnesAreNot(t *testing.T) {
	app := apitest.New(t)
	ana := app.Register("Ana", "ana@example.com")
	bia := app.SecondUser()
	if admin, _ := adminOf(t, app, "ana@example.com"); !admin {
		t.Error("the first account should be the administrator")
	}
	if admin, _ := adminOf(t, app, "segunda@example.com"); admin {
		t.Error("an invited account must never be an administrator")
	}
	var me struct {
		IsAdmin bool `json:"is_admin"`
	}
	ana.Do("GET", "/api/me", nil, 200, &me)
	if !me.IsAdmin {
		t.Error("GET /api/me should say the first account is an administrator")
	}
	bia.Do("GET", "/api/me", nil, 200, &me)
	if me.IsAdmin {
		t.Error("GET /api/me should say an invited account is not an administrator")
	}
}

func TestEveryNewAccountGetsItsOwnPushTopic(t *testing.T) {
	app := apitest.New(t)
	app.Register("Ana", "ana@example.com")
	app.SecondUser()
	_, a := adminOf(t, app, "ana@example.com")
	_, b := adminOf(t, app, "segunda@example.com")
	for _, topic := range []string{a, b} {
		raw, err := base64.RawURLEncoding.DecodeString(topic)
		if err != nil || len(raw) != 32 || len(topic) != 43 {
			t.Errorf("push topic %q: want 32 random bytes in URL-safe base64 (43 characters), got %d bytes, err %v", topic, len(raw), err)
		}
	}
	if a == b {
		t.Error("two accounts must not share a push topic")
	}
}

// moduleRoot returns the directory that holds go.mod, found by walking up from the test's directory.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the test directory")
		}
		dir = parent
	}
}

func TestOnlySignupWritesIsAdmin(t *testing.T) {
	// Only writes count: `SET ... is_admin =` and an INSERT that lists the column. Reads such as
	// `WHERE is_admin = 1` are fine.
	write := regexp.MustCompile("(?is)\\bSET\\b[^;`\"]*\\bis_admin\\s*=|INSERT\\s+(?:OR\\s+\\w+\\s+)?INTO\\s+\\w+\\s*\\([^)]*\\bis_admin\\b")
	root := moduleRoot(t)
	scanned := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == "node_modules" || n == ".git" || n == "data" || n == "e2e-data" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		scanned++
		if filepath.Base(path) == "signup.go" && filepath.Base(filepath.Dir(path)) == "auth" {
			return nil
		}
		src, err := os.ReadFile(path) //nolint:gosec // reads the repository's own sources
		if err != nil {
			return err
		}
		if loc := write.FindIndex(src); loc != nil {
			t.Errorf("%s writes is_admin; only sign-up may: %q", path, src[loc[0]:loc[1]])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned < 30 {
		t.Fatalf("scanned only %d Go files: the walk does not cover the module", scanned)
	}
	// the pattern itself must tell a write from a read
	for q, want := range map[string]bool{
		"UPDATE users SET is_admin = 1": true, "UPDATE users SET name = ?,\n is_admin = ?": true,
		"INSERT INTO users (name, is_admin) VALUES": true, "SELECT id FROM users WHERE is_admin = 1": false,
		"SELECT is_admin FROM users": false,
	} {
		if got := write.MatchString(q); got != want {
			t.Errorf("pattern on %q = %v, want %v", q, got, want)
		}
	}
}

// TestSignUpFollowsTheDefaultSources checks that the first account and an invited one each follow exactly the sources
// flagged is_default, with the switch on, even when the first account has switched one off or followed another
// channel, and that a sign-up that fails leaves no follows behind.
func TestSignUpFollowsTheDefaultSources(t *testing.T) {
	app := apitest.New(t)
	ana := app.Register("Ana", "ana@example.com")
	followed := func(userID int64) int {
		return apitest.CountRows(t, app, `SELECT COUNT(*) FROM user_sources us JOIN sources s ON s.id = us.source_id
			WHERE us.user_id = `+strconv.FormatInt(userID, 10)+` AND us.enabled = 1 AND s.is_default = 1`)
	}
	total := func(userID int64) int {
		return apitest.CountRows(t, app, `SELECT COUNT(*) FROM user_sources WHERE user_id = `+strconv.FormatInt(userID, 10))
	}
	if followed(ana.User.ID) != 5 || total(ana.User.ID) != 5 {
		t.Fatalf("first account follows %d defaults of %d, want 5 of 5", followed(ana.User.ID), total(ana.User.ID))
	}

	app.Exec(`INSERT INTO sources (kind, name, handle) VALUES ('telegram', '@extra_canal', 'extra_canal')`)
	app.Exec(`INSERT INTO user_sources (user_id, source_id) SELECT ?, id FROM sources WHERE handle = 'extra_canal'`, ana.User.ID)
	app.Exec(`UPDATE user_sources SET enabled = 0 WHERE user_id = ? AND source_id = (SELECT id FROM sources WHERE handle = 'vrlofertas')`, ana.User.ID)
	bia := app.SecondUser()
	if followed(bia.User.ID) != 5 || total(bia.User.ID) != 5 {
		t.Errorf("invited account follows %d defaults of %d, want 5 of 5 (not the extra channel)", followed(bia.User.ID), total(bia.User.ID))
	}

	before := apitest.CountRows(t, app, `SELECT COUNT(*) FROM user_sources`)
	if status, _ := signUp(app, "ana@example.com", app.NewInvite()); status != 409 {
		t.Fatalf("duplicate e-mail: status %d, want 409", status)
	}
	if after := apitest.CountRows(t, app, `SELECT COUNT(*) FROM user_sources`); after != before {
		t.Errorf("a failed sign-up left %d follows behind", after-before)
	}
}

// TestSignUpIsOneTransaction checks that when the follows of a new account cannot be written, no account, no follow and
// no used invite remain.
func TestSignUpIsOneTransaction(t *testing.T) {
	app := apitest.New(t)
	app.Register("Ana", "ana@example.com")
	app.Exec(`CREATE TRIGGER no_follows BEFORE INSERT ON user_sources BEGIN SELECT RAISE(ABORT, 'follows are broken'); END`)
	code := app.NewInvite()
	status, _ := signUp(app, "bia@example.com", code)
	if status != 500 {
		t.Fatalf("status %d, want 500 when the follows fail", status)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM users WHERE email = 'bia@example.com'`); n != 0 {
		t.Errorf("%d user rows remain after the failed sign-up, want 0", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM invite_codes WHERE used_by IS NOT NULL`); n != 0 {
		t.Errorf("%d invites used by the failed sign-up, want 0", n)
	}
	app.Exec(`DROP TRIGGER no_follows`)
	if status, _ := signUp(app, "bia@example.com", code); status != 201 {
		t.Errorf("retry with the same invite: status %d, want 201", status)
	}
}
