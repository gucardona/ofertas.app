package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

// quietLog is a logger that discards everything.
var quietLog = slog.New(slog.NewTextHandler(io.Discard, nil))

// freeAddr returns a loopback address nothing listens on.
func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

// answer is a handler that replies with body.
func answer(body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) })
}

// get returns the body of url, retrying while the server starts.
func get(t *testing.T, url string) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		res, err := http.Get(url) //nolint:gosec,noctx // test against a loopback server
		if err == nil {
			b, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			return string(b)
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestServeAllServesBothAndStopsOnCancel(t *testing.T) {
	pub, internal := freeAddr(t), freeAddr(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- serveAll(ctx, quietLog,
			&http.Server{Addr: pub, Handler: answer("public"), ReadHeaderTimeout: time.Second},
			&http.Server{Addr: internal, Handler: answer("internal"), ReadHeaderTimeout: time.Second})
	}()
	if got := get(t, "http://"+pub); got != "public" {
		t.Errorf("public = %q", got)
	}
	if got := get(t, "http://"+internal); got != "internal" {
		t.Errorf("internal = %q", got)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serveAll after cancel: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serveAll did not return after the context was cancelled")
	}
}

func TestServeAllFailsWhenOneListenerCannotStart(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close() //nolint:errcheck // test
	done := make(chan error, 1)
	go func() {
		done <- serveAll(context.Background(), quietLog,
			&http.Server{Addr: freeAddr(t), Handler: answer("public"), ReadHeaderTimeout: time.Second},
			&http.Server{Addr: busy.Addr().String(), Handler: answer("internal"), ReadHeaderTimeout: time.Second})
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("serveAll returned nil although a listener could not start")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serveAll kept running after a listener failed")
	}
}
