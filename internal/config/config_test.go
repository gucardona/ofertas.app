package config

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

// env returns a getenv backed by m.
func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// token32 is a value long enough to pass the 32-character secrets.
const token32 = "0123456789abcdef0123456789abcdef"

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != ":8001" || c.DBPath != "./data/ofertas.db" || c.BackupKeep != 14 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.Location.String() != "America/Sao_Paulo" || !c.CookieSecure || c.Dev {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.InternalAddr != "127.0.0.1:8101" || c.InternalToken != "" {
		t.Fatalf("internal listener defaults: %+v", c)
	}
	if c.PollInterval != 5*time.Minute || c.ReviewDailyCap != 60 {
		t.Fatalf("poll and review defaults: %+v", c)
	}
	if c.NtfyServer != "https://ntfy.sh" || c.NtfyTopic != "" || c.DigestEnabled() {
		t.Fatalf("notification defaults: %+v", c)
	}
}

func TestLoadInvalid(t *testing.T) {
	for _, m := range []map[string]string{
		{"OFERTAS_BACKUP_KEEP": "0"},
		{"OFERTAS_BACKUP_KEEP": "x"},
		{"OFERTAS_TZ": "Marte/Base"},
		{"OFERTAS_COOKIE_SECURE": "talvez"},
		{"OFERTAS_DEV": "sim"},
	} {
		if _, err := Load(env(m)); err == nil {
			t.Errorf("Load(%v) should fail", m)
		}
	}
}

func TestLoadRefusesTheFixedInviteCode(t *testing.T) {
	// the reusable code is gone: starting with it set would leave a sign-up path the operator thinks is closed
	for _, code := range []string{"open-sesame-42", "abc", "  spaces-only-around  "} {
		_, err := Load(env(map[string]string{"OFERTAS_INVITE_CODE": code}))
		if err == nil {
			t.Errorf("OFERTAS_INVITE_CODE=%q should be refused", code)
			continue
		}
		if !strings.Contains(err.Error(), "sudo ofertas-invite") || !strings.Contains(err.Error(), "OFERTAS_INVITE_CODE") {
			t.Errorf("the error should name the variable and say to use sudo ofertas-invite: %v", err)
		}
		if strings.Contains(err.Error(), strings.TrimSpace(code)) {
			t.Errorf("the error must not echo the code: %v", err)
		}
	}
	if _, err := Load(env(map[string]string{"OFERTAS_INVITE_CODE": "   "})); err != nil {
		t.Errorf("a blank value counts as unset: %v", err)
	}
}

func TestLoadInternalListener(t *testing.T) {
	c, err := Load(env(map[string]string{"OFERTAS_INTERNAL_ADDR": "127.0.0.1:9", "OFERTAS_INTERNAL_TOKEN": " " + token32 + " "}))
	if err != nil {
		t.Fatal(err)
	}
	if c.InternalAddr != "127.0.0.1:9" || c.InternalToken != token32 {
		t.Fatalf("overridden internal listener: %+v", c)
	}
	if _, err := Load(env(map[string]string{"OFERTAS_INTERNAL_TOKEN": token32[:31]})); err == nil {
		t.Error("a token shorter than 32 characters should be rejected")
	}
}

func TestLoadInternalAddrMustBeLoopback(t *testing.T) {
	tests := []struct {
		addr    string
		wantErr bool
	}{
		{"127.0.0.1:8101", false},
		{"[::1]:8101", false},
		{"localhost:8101", false},
		{":8101", true},
		{"0.0.0.0:8101", true},
		{"[::]:8101", true},
		{"192.168.1.10:8101", true},
		{"10.0.0.5:8101", true},
		{"example.com:8101", true},
		{"127.0.0.1", true},
		{"", false}, // empty means the default, 127.0.0.1:8101
	}
	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			c, err := Load(env(map[string]string{"OFERTAS_INTERNAL_ADDR": tt.addr}))
			if (err != nil) != tt.wantErr {
				t.Fatalf("Load error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil && !strings.Contains(err.Error(), "OFERTAS_INTERNAL_ADDR") {
				t.Errorf("error %q does not name the variable", err)
			}
			if err == nil && tt.addr == "" && c.InternalAddr != "127.0.0.1:8101" {
				t.Errorf("default = %q", c.InternalAddr)
			}
		})
	}
}

func TestLoadNtfyServerMustBeHTTPS(t *testing.T) {
	tests := []struct {
		server  string
		wantErr bool
	}{
		{"https://ntfy.sh", false},
		{"https://ntfy.example.org:8443/base", false},
		{"http://ntfy.example.org", true},
		{"http://127.0.0.1:9", true},
		{"ftp://ntfy.example.org", true},
		{"ntfy.sh", true},
		{"https://", true},
	}
	for _, tt := range tests {
		t.Run(tt.server, func(t *testing.T) {
			_, err := Load(env(map[string]string{"OFERTAS_NTFY_SERVER": tt.server}))
			if (err != nil) != tt.wantErr {
				t.Fatalf("Load error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestLoadPollInterval(t *testing.T) {
	tests := []struct {
		give    string
		want    time.Duration
		wantErr bool
	}{
		{give: "", want: 5 * time.Minute},
		{give: "1m", want: time.Minute},
		{give: "90s", want: 90 * time.Second},
		{give: "2h", want: 2 * time.Hour},
		{give: "59s", wantErr: true},
		{give: "0", wantErr: true},
		{give: "-5m", wantErr: true},
		{give: "5", wantErr: true},
		{give: "cinco", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.give, func(t *testing.T) {
			c, err := Load(env(map[string]string{"OFERTAS_POLL_INTERVAL": tt.give}))
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && c.PollInterval != tt.want {
				t.Fatalf("PollInterval = %s, want %s", c.PollInterval, tt.want)
			}
		})
	}
}

func TestLoadReviewDailyCap(t *testing.T) {
	c, err := Load(env(map[string]string{"OFERTAS_REVIEW_DAILY_CAP": "10"}))
	if err != nil || c.ReviewDailyCap != 10 {
		t.Fatalf("cap: %+v, %v", c, err)
	}
	for _, bad := range []string{"0", "-1", "x"} {
		if _, err := Load(env(map[string]string{"OFERTAS_REVIEW_DAILY_CAP": bad})); err == nil {
			t.Errorf("OFERTAS_REVIEW_DAILY_CAP=%q should be rejected", bad)
		}
	}
}

func TestLoadNtfy(t *testing.T) {
	c, err := Load(env(map[string]string{"OFERTAS_NTFY_SERVER": "https://ntfy.example.org", "OFERTAS_NTFY_TOPIC": token32}))
	if err != nil || c.NtfyServer != "https://ntfy.example.org" || c.NtfyTopic != token32 {
		t.Fatalf("ntfy: %+v, %v", c, err)
	}
	_, err = Load(env(map[string]string{"OFERTAS_NTFY_TOPIC": "curto-demais"}))
	if err == nil {
		t.Fatal("a topic shorter than 32 characters should be rejected")
	}
	if strings.Contains(err.Error(), "curto-demais") {
		t.Fatalf("the error must not echo the topic: %v", err)
	}
}

func TestLoadDigest(t *testing.T) {
	smtp := map[string]string{
		"OFERTAS_SMTP_ADDR": "smtp.example.com:587", "OFERTAS_SMTP_USER": "radar@example.com",
		"OFERTAS_SMTP_PASSWORD": "app password",
	}
	c, err := Load(env(smtp))
	if err != nil || !c.DigestEnabled() || c.SMTPPassword != "app password" || c.DigestTo != "" {
		t.Fatalf("the three SMTP settings: %+v, %v", c, err)
	}
	withTo := map[string]string{"OFERTAS_DIGEST_TO": "eu@example.com"}
	for k, v := range smtp {
		withTo[k] = v
	}
	c, err = Load(env(withTo))
	if err != nil || !c.DigestEnabled() || c.DigestTo != "eu@example.com" {
		t.Fatalf("with the optional default recipient: %+v, %v", c, err)
	}
	for missing := range smtp {
		for name, base := range map[string]map[string]string{"without the recipient": smtp, "with the recipient": withTo} {
			partial := map[string]string{}
			for k, v := range base {
				if k != missing {
					partial[k] = v
				}
			}
			c, err := Load(env(partial))
			if err == nil {
				t.Errorf("%s, without %s the SMTP settings should be rejected", name, missing)
			}
			if err != nil && !strings.Contains(err.Error(), "OFERTAS_SMTP_") {
				t.Errorf("the error should name the SMTP settings: %v", err)
			}
			if err == nil && c.DigestEnabled() {
				t.Errorf("%s, without %s the digest must not be enabled", name, missing)
			}
		}
	}
	if _, err := Load(env(map[string]string{"OFERTAS_DIGEST_TO": "eu@example.com"})); err == nil {
		t.Error("a lone OFERTAS_DIGEST_TO should be rejected")
	}
	if c, err := Load(env(nil)); err != nil || c.DigestEnabled() {
		t.Errorf("no settings: the digest is off and Load works: %+v, %v", c, err)
	}
}

func TestLoadDigestFrom(t *testing.T) {
	smtp := map[string]string{
		"OFERTAS_SMTP_ADDR": "smtp.resend.com:587", "OFERTAS_SMTP_USER": "resend",
		"OFERTAS_SMTP_PASSWORD": "secret",
	}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range smtp {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	tests := []struct {
		name    string
		give    map[string]string
		want    string
		wantErr bool
	}{
		{name: "defaults to the SMTP user", give: with(map[string]string{"OFERTAS_SMTP_USER": "radar@example.com"}), want: "radar@example.com"},
		{name: "a sender of its own", give: with(map[string]string{"OFERTAS_DIGEST_FROM": "ofertas@gupa.example"}), want: "ofertas@gupa.example"},
		{name: "a display name", give: with(map[string]string{"OFERTAS_DIGEST_FROM": "Ofertas <ofertas@gupa.example>"}), want: "Ofertas <ofertas@gupa.example>"},
		{name: "not an address", give: with(map[string]string{"OFERTAS_DIGEST_FROM": "ofertas"}), wantErr: true},
		{name: "a line break", give: with(map[string]string{"OFERTAS_DIGEST_FROM": "a@b.example\nBcc: x@y.example"}), wantErr: true},
		{name: "without the digest settings", give: map[string]string{"OFERTAS_DIGEST_FROM": "ofertas@gupa.example"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load(env(tt.give))
			if (err != nil) != tt.wantErr {
				t.Fatalf("Load error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && c.DigestFrom != tt.want {
				t.Errorf("DigestFrom = %q, want %q", c.DigestFrom, tt.want)
			}
		})
	}
}

func TestLoadCollect(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    bool
		wantErr bool
	}{
		{"default", "", true, false},
		{"false", "false", false, false},
		{"true", "true", true, false},
		{"invalid", "nope", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load(env(map[string]string{"OFERTAS_COLLECT": tt.value}))
			if (err != nil) != tt.wantErr {
				t.Fatalf("Load error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && c.Collect != tt.want {
				t.Fatalf("Collect = %v, want %v", c.Collect, tt.want)
			}
		})
	}
}

func TestLoadPublicURL(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    string
		wantErr bool
	}{
		{"empty", "", "", false},
		{"https", "https://ofertas.example", "https://ofertas.example", false},
		{"trailing slash and spaces", "  https://ofertas.example/  ", "https://ofertas.example", false},
		{"http with port", "http://localhost:8001", "http://localhost:8001", false},
		{"no scheme", "ofertas.example", "", true},
		{"other scheme", "javascript:alert(1)", "", true},
		{"no host", "https://", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load(env(map[string]string{"OFERTAS_PUBLIC_URL": tt.value}))
			if (err != nil) != tt.wantErr {
				t.Fatalf("Load error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && c.PublicURL != tt.want {
				t.Fatalf("PublicURL = %q, want %q", c.PublicURL, tt.want)
			}
		})
	}
}
