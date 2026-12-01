package source_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"ofertas/internal/api/apitest"
	"ofertas/internal/api/httpx"
	"ofertas/internal/api/source"
	"ofertas/internal/events"
)

// rematchRecorder is a Rematcher that records its calls and what the context it got looked like.
type rematchRecorder struct {
	mu    sync.Mutex
	calls [][2]int64
	// during runs inside the call, with the context the handler passed.
	during func(ctx context.Context)
}

// RematchSource records the call and runs during.
func (r *rematchRecorder) RematchSource(ctx context.Context, userID, sourceID int64) error {
	r.mu.Lock()
	r.calls = append(r.calls, [2]int64{userID, sourceID})
	r.mu.Unlock()
	if r.during != nil {
		r.during(ctx)
	}
	return nil
}

// count returns how many times RematchSource ran.
func (r *rematchRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

// handlerFor returns a source handler over app's database that rematches with rec, and a function that sends a request
// as userID with the given context.
func handlerFor(app *apitest.App, rec *rematchRecorder, userID int64) func(ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
	env := &httpx.Env{DB: app.Server().DB, Bus: events.New(), Now: func() time.Time { return now },
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	check := func(context.Context, string) error { return nil }
	mux := http.NewServeMux()
	h := source.New(env, check, rec)
	h.Routes(mux, func(f httpx.HandlerFunc) http.Handler { return env.Handle(f) })
	return func(ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(httpx.WithUser(ctx, userID), method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
}

func TestOnlyAChangeToOnRematches(t *testing.T) {
	app, ana := newApp(t)
	rec := &rematchRecorder{}
	send := handlerFor(app, rec, ana.User.ID)
	put := func(on string) {
		t.Helper()
		if w := send(context.Background(), "PUT", "/api/sources/1", `{"enabled":`+on+`}`); w.Code != 200 {
			t.Fatalf("PUT %s: status %d: %s", on, w.Code, w.Body)
		}
	}
	put("true") // already on
	if n := rec.count(); n != 0 {
		t.Errorf("%d rematches for a PUT that changed nothing, want 0", n)
	}
	put("false")
	if n := rec.count(); n != 0 {
		t.Errorf("%d rematches for switching off, want 0", n)
	}
	put("false")
	put("true")
	if n := rec.count(); n != 1 {
		t.Errorf("%d rematches after off then on, want 1", n)
	}
	put("true")
	if n := rec.count(); n != 1 {
		t.Errorf("%d rematches after a second on, want still 1", n)
	}
	if rec.calls[0] != [2]int64{ana.User.ID, 1} {
		t.Errorf("rematched %v, want her and source 1", rec.calls[0])
	}

	app.Exec(`DELETE FROM user_sources WHERE user_id = ? AND source_id = 2`, ana.User.ID)
	if w := send(context.Background(), "POST", "/api/sources", `{"handle":"escolhasegura"}`); w.Code != 201 {
		t.Fatalf("follow: status %d: %s", w.Code, w.Body)
	}
	if n := rec.count(); n != 2 {
		t.Errorf("%d rematches after a new follow, want 2", n)
	}
}

func TestRematchOutlivesTheRequest(t *testing.T) {
	app, ana := newApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var err error
	var deadline time.Time
	var hasDeadline bool
	rec := &rematchRecorder{during: func(c context.Context) {
		cancel() // the browser tab closes while the rematch runs
		err = c.Err()
		deadline, hasDeadline = c.Deadline()
	}}
	app.Exec(`UPDATE user_sources SET enabled = 0 WHERE user_id = ? AND source_id = 1`, ana.User.ID)
	handlerFor(app, rec, ana.User.ID)(ctx, "PUT", "/api/sources/1", `{"enabled":true}`)
	if rec.count() != 1 {
		t.Fatalf("%d rematches, want 1", rec.count())
	}
	if err != nil {
		t.Errorf("the rematch context ended with the request: %v", err)
	}
	if !hasDeadline || time.Until(deadline) > 2*time.Minute || time.Until(deadline) < time.Minute {
		t.Errorf("deadline = %v (%v), want about 2 minutes from now", deadline, hasDeadline)
	}
}
