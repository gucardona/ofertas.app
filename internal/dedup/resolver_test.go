package dedup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"ofertas/internal/db"
	"ofertas/internal/testutil"
)

// openDB opens a fresh database in a temporary directory and closes it when the test ends.
func openDB(t *testing.T) *sql.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(testutil.TempDir(t), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

// newResolver returns a Resolver whose client reaches loopback, so it can talk to httptest servers.
func newResolver(t *testing.T, now func() time.Time) *Resolver {
	t.Helper()
	return &Resolver{Client: NewClient(nil), DB: openDB(t), Now: now}
}

// TestCheckAddr checks which IP addresses the dial guard refuses.
func TestCheckAddr(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		addr    string
		refused bool
	}{
		{"public v4", "8.8.8.8", false},
		{"public v6", "2606:4700:4700::1111", false},
		{"loopback v4", "127.0.0.1", true},
		{"loopback v6", "::1", true},
		{"rfc1918 10", "10.1.2.3", true},
		{"rfc1918 172", "172.16.0.1", true},
		{"rfc1918 192", "192.168.1.1", true},
		{"outside 172.16/12", "172.32.0.1", false},
		{"unique local v6", "fd12:3456::1", true},
		{"link local v4", "169.254.169.254", true},
		{"link local v6", "fe80::1", true},
		{"cgnat low", "100.64.0.1", true},
		{"cgnat high", "100.127.255.254", true},
		{"below cgnat", "100.63.255.255", false},
		{"above cgnat", "100.128.0.1", false},
		{"unspecified v4", "0.0.0.0", true},
		{"unspecified v6", "::", true},
		{"multicast v4", "224.0.0.1", true},
		{"multicast v6", "ff02::1", true},
		{"v4 mapped loopback", "::ffff:127.0.0.1", true},
		{"v4 mapped private", "::ffff:10.0.0.1", true},
		{"v4 mapped public", "::ffff:8.8.8.8", false},
		{"this network low", "0.0.0.1", true},
		{"this network high", "0.255.255.255", true},
		{"below 100.64 is not cgnat", "100.63.0.1", false},
		{"ietf protocol assignments", "192.0.0.8", true},
		{"outside 192.0.0.0/24", "192.0.1.1", false},
		{"benchmarking low", "198.18.0.1", true},
		{"benchmarking high", "198.19.255.254", true},
		{"below benchmarking", "198.17.255.255", false},
		{"above benchmarking", "198.20.0.1", false},
		{"reserved low", "240.0.0.1", true},
		{"reserved high", "255.255.255.254", true},
		{"broadcast", "255.255.255.255", true},
		{"unique local fc", "fc00::1", true},
		{"unique local fd high", "fdff:ffff::1", true},
		{"site local", "fec0::1", true},
		{"site local high", "feff::1", true},
		{"nat64", "64:ff9b::808:808", true},
		{"nat64 mapped loopback", "64:ff9b::7f00:1", true},
		{"6to4", "2002:808:808::1", true},
		{"public next to 6to4", "2003::1", false},
		{"link local multicast", "224.0.0.251", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := CheckAddr(netip.MustParseAddr(tt.addr))
			if (err != nil) != tt.refused {
				t.Errorf("CheckAddr(%s) = %v; refused want %v", tt.addr, err, tt.refused)
			}
		})
	}
}

// TestDefaultClientRefusesLoopback checks that the default client cannot reach a loopback server.
func TestDefaultClientRefusesLoopback(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)
	r := &Resolver{DB: openDB(t), Now: time.Now}
	if _, err := r.Resolve(context.Background(), srv.URL); err == nil {
		t.Fatal("Resolve reached a loopback server through the default client")
	}
}

// TestDefaultClientRefusesHostnameResolvingToLoopback checks that the guard runs on the resolved address, so a
// name that points at the loopback interface is refused too, and the server behind it is never reached.
func TestDefaultClientRefusesHostnameResolvingToLoopback(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	t.Cleanup(srv.Close)
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	r := &Resolver{DB: openDB(t), Now: time.Now}
	if _, err := r.Resolve(context.Background(), "http://localhost:"+port+"/"); err == nil {
		t.Fatal("Resolve reached a server through a hostname that resolves to loopback")
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("the loopback server got %d requests, want 0", n)
	}
}

// TestRedirectToAnotherLoopbackServerIsRefused checks that every hop of a redirect chain is checked: the first
// server is allowed, the second is not, and the second must see no request.
func TestRedirectToAnotherLoopbackServerIsRefused(t *testing.T) {
	t.Parallel()
	var second atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { second.Add(1) }))
	t.Cleanup(target.Close)
	var firstHits atomic.Int32
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		firstHits.Add(1)
		http.Redirect(w, r, target.URL+"/secret", http.StatusFound)
	}))
	t.Cleanup(first.Close)

	allowed := first.Listener.Addr().String()
	control := func(network, address string, c syscall.RawConn) error {
		if address == allowed {
			return nil // stands for the one public address of the test
		}
		return Control(network, address, c)
	}
	r := &Resolver{Client: NewClient(control), DB: openDB(t), Now: time.Now}
	if _, err := r.Resolve(context.Background(), first.URL+"/short"); err == nil {
		t.Fatal("Resolve followed a redirect to a second loopback server")
	}
	if firstHits.Load() == 0 {
		t.Fatal("the first server was never reached, so the test did not exercise the redirect")
	}
	if n := second.Load(); n != 0 {
		t.Errorf("the second server got %d requests, want 0", n)
	}
}

// TestResolveFollowsRedirects checks that a redirect chain resolves to its last URL.
func TestResolveFollowsRedirects(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/b", http.StatusFound) })
	mux.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/c?x=1", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/c", func(http.ResponseWriter, *http.Request) {})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	r := newResolver(t, time.Now)
	got, err := r.Resolve(context.Background(), srv.URL+"/a")
	if err != nil {
		t.Fatal(err)
	}
	if want := srv.URL + "/c?x=1"; got != want {
		t.Errorf("Resolve = %q; want %q", got, want)
	}
}

// TestResolveLimits checks the redirect count and scheme limits.
func TestResolveLimits(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		hops     int
		location string
		wantErr  bool
	}{
		{"five redirects pass", 5, "", false},
		{"six redirects fail", 6, "", true},
		{"ftp target", 0, "ftp://example.com/x", true},
		{"javascript target", 0, "javascript:alert(1)", true},
		{"file target", 0, "file:///etc/passwd", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var n int
				if _, err := fmt.Sscanf(r.URL.Path, "/hop/%d", &n); err != nil {
					n = 0
				}
				switch {
				case tt.location != "":
					w.Header().Set("Location", tt.location)
					w.WriteHeader(http.StatusFound)
				case n < tt.hops:
					http.Redirect(w, r, fmt.Sprintf("%s/hop/%d", srv.URL, n+1), http.StatusFound)
				}
			}))
			t.Cleanup(srv.Close)

			r := newResolver(t, time.Now)
			_, err := r.Resolve(context.Background(), srv.URL+"/hop/0")
			if (err != nil) != tt.wantErr {
				t.Errorf("Resolve error = %v; wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// TestResolveRejectsBadInputScheme checks that links that are not http or https are refused up front.
func TestResolveRejectsBadInputScheme(t *testing.T) {
	t.Parallel()
	r := newResolver(t, time.Now)
	for _, u := range []string{"ftp://example.com/x", "file:///etc/passwd", "//example.com", "not a url", ""} {
		if _, err := r.Resolve(context.Background(), u); err == nil {
			t.Errorf("Resolve(%q) succeeded", u)
		}
	}
}

// TestResolveHeadThenGetOn405 checks the GET retry after a 405 answer to HEAD.
func TestResolveHeadThenGetOn405(t *testing.T) {
	t.Parallel()
	var heads, gets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodHead:
			heads.Add(1)
			w.WriteHeader(http.StatusMethodNotAllowed)
		case http.MethodGet:
			gets.Add(1)
			if r.URL.Path == "/s" {
				http.Redirect(w, r, "/final", http.StatusFound)
			}
		}
	}))
	t.Cleanup(srv.Close)

	r := newResolver(t, time.Now)
	got, err := r.Resolve(context.Background(), srv.URL+"/s")
	if err != nil {
		t.Fatal(err)
	}
	if want := srv.URL + "/final"; got != want {
		t.Errorf("Resolve = %q; want %q", got, want)
	}
	if heads.Load() < 1 || gets.Load() < 1 {
		t.Errorf("heads=%d gets=%d; want a HEAD and then a GET", heads.Load(), gets.Load())
	}
}

// TestResolveReadsAtMost64KB checks that the resolver stops reading a large body.
func TestResolveReadsAtMost64KB(t *testing.T) {
	t.Parallel()
	var sent atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		// 32 MB: far more than loopback socket buffers can absorb, so only a reader that stops early
		// keeps the server from writing all of it.
		chunk := make([]byte, 32<<10)
		for i := 0; i < 1024; i++ {
			n, err := w.Write(chunk)
			sent.Add(int64(n))
			if err != nil {
				return
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}
	}))
	t.Cleanup(srv.Close)

	r := newResolver(t, time.Now)
	if _, err := r.Resolve(context.Background(), srv.URL+"/big"); err != nil {
		t.Fatal(err)
	}
	if got := sent.Load(); got >= 32<<20 {
		t.Errorf("server wrote the whole 32 MB body (%d); the resolver should stop at 64 KB", got)
	}
}

// TestResolveCache checks that fresh cache entries skip the network and old ones are refreshed.
func TestResolveCache(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/s" {
			http.Redirect(w, r, "/final", http.StatusFound)
		}
	}))
	t.Cleanup(srv.Close)

	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	r := newResolver(t, clock)
	ctx := context.Background()

	first, err := r.Resolve(ctx, srv.URL+"/s")
	if err != nil {
		t.Fatal(err)
	}
	afterFirst := hits.Load()

	now = now.Add(6 * 24 * time.Hour)
	second, err := r.Resolve(ctx, srv.URL+"/s")
	if err != nil || second != first {
		t.Fatalf("cached Resolve = %q, %v; want %q", second, err, first)
	}
	if hits.Load() != afterFirst {
		t.Errorf("a fresh cache entry hit the network again")
	}

	now = now.Add(2 * 24 * time.Hour)
	if _, err := r.Resolve(ctx, srv.URL+"/s"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() == afterFirst {
		t.Errorf("an entry older than 7 days was not refreshed")
	}
}

// TestResolveCachesFailures checks that failures are cached briefly and then retried.
func TestResolveCachesFailures(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Location", "ftp://example.com/")
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(srv.Close)

	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	r := newResolver(t, func() time.Time { return now })
	ctx := context.Background()

	if _, err := r.Resolve(ctx, srv.URL); err == nil {
		t.Fatal("first Resolve succeeded")
	}
	n := hits.Load()
	_, err := r.Resolve(ctx, srv.URL)
	if !errors.Is(err, ErrUnresolved) {
		t.Errorf("cached failure = %v; want ErrUnresolved", err)
	}
	if hits.Load() != n {
		t.Error("a cached failure hit the network again")
	}

	now = now.Add(2 * time.Hour)
	if _, err := r.Resolve(ctx, srv.URL); err == nil {
		t.Fatal("Resolve after the failure TTL succeeded")
	}
	if hits.Load() == n {
		t.Error("a failure older than its TTL was not retried")
	}
}
