// Package config reads the server settings from OFERTAS_* environment variables.
package config

import (
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// minSecretLen is the shortest OFERTAS_INTERNAL_TOKEN and OFERTAS_NTFY_TOPIC accepted: both act as passwords.
	minSecretLen = 32
	// minPollInterval is the shortest OFERTAS_POLL_INTERVAL accepted.
	minPollInterval = time.Minute
)

// DefaultNtfyServer is the ntfy server used unless OFERTAS_NTFY_SERVER overrides it.
const DefaultNtfyServer = "https://ntfy.sh"

// Config holds the server settings, read once at startup by Load.
type Config struct {
	Addr         string
	DBPath       string
	BackupDir    string
	BackupKeep   int
	Location     *time.Location
	CookieSecure bool
	Dev          bool
	// InternalAddr is where the internal listener (used by `ofertas review`) binds.
	InternalAddr string
	// InternalToken is the bearer token of the internal listener; empty disables the listener.
	InternalToken string
	// PollInterval is how often the sources are fetched.
	PollInterval time.Duration
	// ReviewDailyCap is the most Claude review calls made in one local day.
	ReviewDailyCap int
	// NtfyServer is the ntfy server that receives the pushes; https://ntfy.sh unless OFERTAS_NTFY_SERVER is set.
	NtfyServer string
	// NtfyTopic is the push code (a ntfy topic, which acts as a password) copied once into the first account; empty
	// copies nothing. Every other account gets its own random code at sign-up.
	NtfyTopic string
	// Collect reports whether the background jobs (fetching the sources and the digest) run.
	Collect bool
	// PublicURL is the app's public origin without a trailing slash, used for links in pushes and the digest.
	// Empty omits the links.
	PublicURL string
	// SMTPAddr, SMTPUser and SMTPPassword configure the sender of the daily digest; all empty disables it.
	SMTPAddr     string
	SMTPUser     string
	SMTPPassword string
	// DigestTo is the default recipient copied once into the first account (OFERTAS_DIGEST_TO); optional, and only
	// valid together with the SMTP settings.
	DigestTo string
	// InviteCodeIgnored reports that OFERTAS_INVITE_CODE is set. The variable has no effect: invites are single-use
	// codes made with `ofertas invite`. The value is never kept.
	InviteCodeIgnored bool
	// DigestFrom is the digest's sender, from OFERTAS_DIGEST_FROM; the SMTP user when that is not set. A sending
	// service whose SMTP user is not an address (Resend's is "resend") needs it.
	DigestFrom string
}

// Load reads the configuration from getenv (os.Getenv in production) and fails early on invalid values.
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Addr:          or(getenv("OFERTAS_ADDR"), ":8001"),
		DBPath:        or(getenv("OFERTAS_DB_PATH"), "./data/ofertas.db"),
		BackupDir:     or(getenv("OFERTAS_BACKUP_DIR"), "./data/backups"),
		InternalAddr:  or(getenv("OFERTAS_INTERNAL_ADDR"), "127.0.0.1:8101"),
		InternalToken: strings.TrimSpace(getenv("OFERTAS_INTERNAL_TOKEN")),
		NtfyServer:    or(getenv("OFERTAS_NTFY_SERVER"), DefaultNtfyServer),
		NtfyTopic:     strings.TrimSpace(getenv("OFERTAS_NTFY_TOPIC")),
		SMTPAddr:      strings.TrimSpace(getenv("OFERTAS_SMTP_ADDR")),
		SMTPUser:      strings.TrimSpace(getenv("OFERTAS_SMTP_USER")),
		SMTPPassword:  getenv("OFERTAS_SMTP_PASSWORD"),
		DigestTo:      strings.TrimSpace(getenv("OFERTAS_DIGEST_TO")),
	}

	keep, err := strconv.Atoi(or(getenv("OFERTAS_BACKUP_KEEP"), "14"))
	if err != nil || keep < 1 {
		return Config{}, fmt.Errorf("invalid OFERTAS_BACKUP_KEEP: %q", getenv("OFERTAS_BACKUP_KEEP"))
	}
	c.BackupKeep = keep

	c.Location, err = time.LoadLocation(or(getenv("OFERTAS_TZ"), "America/Sao_Paulo"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid OFERTAS_TZ: %w", err)
	}
	if c.CookieSecure, err = parseBool("OFERTAS_COOKIE_SECURE", getenv, true); err != nil {
		return Config{}, err
	}
	if c.Dev, err = parseBool("OFERTAS_DEV", getenv, false); err != nil {
		return Config{}, err
	}
	// a fixed invite code is gone; the value is never read into the config, only its presence is flagged
	c.InviteCodeIgnored = strings.TrimSpace(getenv("OFERTAS_INVITE_CODE")) != ""
	if err := checkLoopback(c.InternalAddr); err != nil {
		return Config{}, err
	}
	if err := checkHTTPS("OFERTAS_NTFY_SERVER", c.NtfyServer); err != nil {
		return Config{}, err
	}
	if c.InternalToken != "" && len(c.InternalToken) < minSecretLen {
		return Config{}, fmt.Errorf("invalid OFERTAS_INTERNAL_TOKEN: use at least %d characters", minSecretLen)
	}
	if c.NtfyTopic != "" && len(c.NtfyTopic) < minSecretLen {
		return Config{}, fmt.Errorf("invalid OFERTAS_NTFY_TOPIC: use at least %d characters", minSecretLen)
	}
	if c.PollInterval, err = time.ParseDuration(or(getenv("OFERTAS_POLL_INTERVAL"), "5m")); err != nil || c.PollInterval < minPollInterval {
		return Config{}, fmt.Errorf("invalid OFERTAS_POLL_INTERVAL: %q (a duration of at least %s)", getenv("OFERTAS_POLL_INTERVAL"), minPollInterval)
	}
	if c.ReviewDailyCap, err = strconv.Atoi(or(getenv("OFERTAS_REVIEW_DAILY_CAP"), "60")); err != nil || c.ReviewDailyCap < 1 {
		return Config{}, fmt.Errorf("invalid OFERTAS_REVIEW_DAILY_CAP: %q", getenv("OFERTAS_REVIEW_DAILY_CAP"))
	}
	if c.Collect, err = parseBool("OFERTAS_COLLECT", getenv, true); err != nil {
		return Config{}, err
	}
	if c.PublicURL, err = parsePublicURL(getenv("OFERTAS_PUBLIC_URL")); err != nil {
		return Config{}, err
	}
	if c.DigestTo, err = parseDigestTo(c.DigestTo); err != nil {
		return Config{}, err
	}
	if err := checkDigest(c); err != nil {
		return Config{}, err
	}
	if c.DigestFrom, err = parseDigestFrom(strings.TrimSpace(getenv("OFERTAS_DIGEST_FROM")), c); err != nil {
		return Config{}, err
	}
	return c, nil
}

// checkLoopback requires the internal listener address to be host:port with a loopback host, so the review
// routes are never reachable from the network.
func checkLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || (host != "127.0.0.1" && host != "::1" && host != "localhost") {
		return fmt.Errorf("invalid OFERTAS_INTERNAL_ADDR: %q (use host:port with 127.0.0.1, ::1 or localhost)", addr)
	}
	return nil
}

// checkHTTPS requires raw to be an absolute https URL, so the push topic never travels in clear text.
func checkHTTPS(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("invalid %s: %q (an absolute https URL)", name, raw)
	}
	return nil
}

// parsePublicURL validates OFERTAS_PUBLIC_URL: empty, or an absolute http(s) origin. It returns the value
// without a trailing slash.
func parsePublicURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("invalid OFERTAS_PUBLIC_URL: %q (an absolute http or https URL)", raw)
	}
	return strings.TrimRight(raw, "/"), nil
}

// parseDigestFrom validates OFERTAS_DIGEST_FROM: empty means the SMTP user; otherwise an address, optionally with
// a display name, on one line, and only when the digest is configured.
func parseDigestFrom(raw string, c Config) (string, error) {
	if raw == "" {
		return c.SMTPUser, nil
	}
	if !c.DigestEnabled() {
		return "", fmt.Errorf("invalid OFERTAS_DIGEST_FROM: set the OFERTAS_SMTP_* settings too")
	}
	if _, err := mail.ParseAddress(raw); err != nil || strings.ContainsAny(raw, "\r\n") {
		return "", fmt.Errorf("invalid OFERTAS_DIGEST_FROM: %q is not an e-mail address", raw)
	}
	return raw, nil
}

// maxDigestTo is the longest e-mail address, in characters, that RFC 5321 allows.
const maxDigestTo = 254

// parseDigestTo validates OFERTAS_DIGEST_TO: empty, or one e-mail address on one line. It returns the bare address,
// without a display name. The error never repeats the value.
func parseDigestTo(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if strings.ContainsAny(raw, "\r\n") {
		return "", fmt.Errorf("invalid OFERTAS_DIGEST_TO: it is not an e-mail address")
	}
	addr, err := mail.ParseAddress(raw)
	if err != nil || len(addr.Address) > maxDigestTo {
		return "", fmt.Errorf("invalid OFERTAS_DIGEST_TO: it is not an e-mail address of at most %d characters", maxDigestTo)
	}
	return addr.Address, nil
}

// checkDigest requires the three SMTP settings to be all set or all empty, and OFERTAS_DIGEST_TO only with them.
func checkDigest(c Config) error {
	set := 0
	for _, v := range []string{c.SMTPAddr, c.SMTPUser, c.SMTPPassword} {
		if v != "" {
			set++
		}
	}
	if set != 0 && set != 3 {
		return fmt.Errorf("invalid digest settings: OFERTAS_SMTP_ADDR, OFERTAS_SMTP_USER and OFERTAS_SMTP_PASSWORD must be all set or all empty")
	}
	if set == 0 && c.DigestTo != "" {
		return fmt.Errorf("invalid OFERTAS_DIGEST_TO: it needs OFERTAS_SMTP_ADDR, OFERTAS_SMTP_USER and OFERTAS_SMTP_PASSWORD")
	}
	return nil
}

// DigestEnabled reports whether the e-mail digest can be sent: the three SMTP settings are set.
func (c Config) DigestEnabled() bool {
	return c.SMTPAddr != "" && c.SMTPUser != "" && c.SMTPPassword != ""
}

// or returns v, or def when v is empty.
func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// parseBool reads the environment variable key as a boolean, returning def when it is unset.
func parseBool(key string, getenv func(string) string, def bool) (bool, error) {
	v := getenv(key)
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("invalid %s: %q", key, v)
	}
	return b, nil
}
