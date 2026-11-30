// Package source fetches public deal posts from Telegram channel previews and
// from the Promobit "recentes" page, and parses them into [Post] values.
//
// Everything it returns is untrusted text scraped from the web.
package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	// maxBodyBytes is the largest response body a fetch accepts.
	maxBodyBytes = 5 << 20

	// userAgent is sent on every request.
	userAgent = "ofertas.app"

	// defaultTimeout is used when the caller passes no HTTP client.
	defaultTimeout = 15 * time.Second
)

// Post is one deal as published by a source.
type Post struct {
	// PostID is the Telegram message id ("12345") or the Promobit offerId.
	PostID string
	// Text is the full text, kept for matching context.
	Text string
	// Title is the first line of the text without leading symbols.
	Title string
	// Price is the current price in cents; 0 means unknown.
	Price int64
	// OldPrice is the previous price in cents; 0 means unknown.
	OldPrice int64
	// Coupon is the coupon code, if the post names one.
	Coupon string
	// URL is the absolute http(s) link to the deal; empty when the post has none.
	URL string
	// Store is known for Promobit (storeName) and empty for Telegram.
	Store string
	// Image is the product photo, an https URL on a source's image host (see ImageURL); empty when there is none.
	Image string
	// PostedAt is when the source published the post; zero when unknown.
	PostedAt time.Time
}

// Source is anything that can list recent posts.
type Source interface {
	// Fetch returns the posts newer than lastPostID, oldest first. An empty
	// lastPostID means the source was never fetched.
	Fetch(ctx context.Context, lastPostID string) ([]Post, error)
}

// ErrBodyTooLarge is returned when a response is larger than the fetch limit.
var ErrBodyTooLarge = errors.New("source: response body too large")

// handlePattern is the shape of a valid Telegram channel handle.
var handlePattern = regexp.MustCompile(`^[A-Za-z0-9_]{5,32}$`)

// ValidHandle reports whether s can be a public Telegram channel handle.
func ValidHandle(s string) bool {
	return handlePattern.MatchString(s)
}

// httpClient returns c, or a client with the default timeout when c is nil.
func httpClient(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{Timeout: defaultTimeout}
}

// get fetches rawURL and returns its body, which is limited to maxBodyBytes.
func get(ctx context.Context, c *http.Client, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("source: build request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := httpClient(c).Do(req)
	if err != nil {
		return nil, fmt.Errorf("source: get: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("source: unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("source: read body: %w", err)
	}
	if len(body) > maxBodyBytes {
		return nil, ErrBodyTooLarge
	}
	return body, nil
}

// _imageHosts are the hosts product photos may come from: Telegram's CDNs and Promobit's image server. A photo from
// anywhere else is dropped, so a post cannot put a tracking pixel in the digest.
var _imageHosts = []string{".telesco.pe", ".cdn-telegram.org", ".telegram-cdn.org", "i.promobit.com.br"}

// ImageURL returns raw when it is an https URL on one of the sources' image hosts, and "" otherwise.
func ImageURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range _imageHosts {
		if host == strings.TrimPrefix(h, ".") || (strings.HasPrefix(h, ".") && strings.HasSuffix(host, h)) {
			return raw
		}
	}
	return ""
}
