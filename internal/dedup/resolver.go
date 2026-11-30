package dedup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

const (
	// maxRedirects is how many redirects a chain may have.
	maxRedirects = 5
	// maxBody is how many bytes of any response body are read.
	maxBody = 64 << 10
	// chainTimeout bounds the whole chain.
	chainTimeout = 5 * time.Second
	// successTTL is how long a resolved link stays cached.
	successTTL = 7 * 24 * time.Hour
	// failureTTL is how long a failed resolution stays cached, so a transient error is retried soon.
	failureTTL = time.Hour
	// timeLayout is the format of the timestamps in the database.
	timeLayout = "2006-01-02T15:04:05Z"
)

// ErrUnresolved is returned when a link was recently tried and could not be resolved.
var ErrUnresolved = errors.New("dedup: link could not be resolved")

// _refused lists the ranges that are not public even though they are global unicast addresses to the standard
// library: "this network", carrier-grade NAT, IETF protocol assignments, benchmarking, reserved and broadcast
// IPv4, and the IPv6 site-local, NAT64 and 6to4 ranges.
var _refused = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("255.255.255.255/32"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fec0::/10"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("2002::/16"),
}

// CheckAddr returns an error unless addr is a public global unicast address. Loopback, private, link-local,
// multicast, unspecified and broadcast addresses, and the special-use ranges in _refused, are refused.
func CheckAddr(addr netip.Addr) error {
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return fmt.Errorf("dedup: address %s is not public", addr)
	}
	for _, p := range _refused {
		if p.Contains(addr) {
			return fmt.Errorf("dedup: address %s is not public", addr)
		}
	}
	return nil
}

// Control is a net.Dialer Control hook that runs CheckAddr on the address about to be dialed, after DNS resolution.
func Control(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("dedup: parse dial address: %w", err)
	}
	return CheckAddr(ap.Addr())
}

// NewClient returns the HTTP client used to follow links: no cookie jar, no proxy, 5 seconds for the whole chain, at
// most 5 redirects and only http and https targets. control is the dialer Control hook; production passes Control and
// tests pass nil to reach httptest servers on loopback.
func NewClient(control func(network, address string, c syscall.RawConn) error) *http.Client {
	dialer := &net.Dialer{Timeout: chainTimeout, Control: control}
	return &http.Client{
		Timeout: chainTimeout,
		Transport: &http.Transport{
			Proxy:             nil,
			DialContext:       dialer.DialContext,
			DisableKeepAlives: true,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fmt.Errorf("dedup: stopped after %d redirects", maxRedirects)
			}
			return checkScheme(req.URL)
		},
	}
}

// _defaultClient is the guarded client used when a Resolver has none.
var _defaultClient = NewClient(Control)

// checkScheme returns an error unless u is an absolute http or https URL.
func checkScheme(u *url.URL) error {
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("dedup: refusing scheme %q", u.Scheme)
	}
	return nil
}

// Resolver follows shortened links to their final URL and caches the result in short_links.
type Resolver struct {
	// Client follows the links; nil means a client guarded by Control.
	Client *http.Client
	// DB holds the short_links cache.
	DB *sql.DB
	// Now returns the current time.
	Now func() time.Time
}

// Resolve returns the final URL that rawURL redirects to. Results, failures included, are cached; a cached failure
// returns ErrUnresolved. A rawURL that is not an absolute http or https URL is refused and not cached.
func (r *Resolver) Resolve(ctx context.Context, rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("dedup: parse link: %w", err)
	}
	if err := checkScheme(u); err != nil {
		return "", err
	}

	now := r.Now()
	var final sql.NullString
	var resolvedAt string
	err = r.DB.QueryRowContext(ctx,
		`SELECT final_url, resolved_at FROM short_links WHERE short_url = ?`, rawURL).Scan(&final, &resolvedAt)
	switch {
	case err == nil:
		if at, perr := time.Parse(timeLayout, resolvedAt); perr == nil {
			ttl := failureTTL
			if final.Valid {
				ttl = successTTL
			}
			if now.Sub(at) < ttl {
				if !final.Valid {
					return "", ErrUnresolved
				}
				return final.String, nil
			}
		}
	case !errors.Is(err, sql.ErrNoRows):
		return "", fmt.Errorf("dedup: read cache: %w", err)
	}

	got, fetchErr := r.fetch(ctx, rawURL)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	var stored any
	if fetchErr == nil {
		stored = got
	}
	if _, err := r.DB.ExecContext(ctx,
		`INSERT INTO short_links (short_url, final_url, resolved_at) VALUES (?, ?, ?)
		 ON CONFLICT(short_url) DO UPDATE SET final_url = excluded.final_url, resolved_at = excluded.resolved_at`,
		rawURL, stored, now.UTC().Format(timeLayout)); err != nil {
		return "", fmt.Errorf("dedup: write cache: %w", err)
	}
	return got, fetchErr
}

// fetch sends HEAD, then GET when the server answers 405, and returns the URL the chain ended on.
func (r *Resolver) fetch(ctx context.Context, rawURL string) (string, error) {
	client := r.Client
	if client == nil {
		client = _defaultClient
	}
	final, status, err := send(ctx, client, http.MethodHead, rawURL)
	if err == nil && status == http.StatusMethodNotAllowed {
		final, _, err = send(ctx, client, http.MethodGet, rawURL)
	}
	if err != nil {
		return "", err
	}
	return final, nil
}

// send makes one request and returns the final URL and status, reading at most maxBody bytes of the body.
func send(ctx context.Context, client *http.Client, method, rawURL string) (final string, status int, err error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; ofertas)")
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
	return resp.Request.URL.String(), resp.StatusCode, nil
}
