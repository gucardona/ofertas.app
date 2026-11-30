package api_test

import (
	"context"
	"testing"
	"time"

	"ofertas/internal/api/apitest"
)

// changedLine is the SSE line the server sends when something the user can see changed.
const changedLine = `data: {"type":"changed"}`

// expectChanged waits for a change notice on the stream.
func expectChanged(t *testing.T, stream <-chan string, who string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case l := <-stream:
			if l == changedLine {
				return
			}
		case <-deadline:
			t.Fatalf("%s was not notified", who)
		}
	}
}

// expectQuiet fails if a change notice arrives on the stream within a short while.
func expectQuiet(t *testing.T, stream <-chan string, who string) {
	t.Helper()
	deadline := time.After(300 * time.Millisecond)
	for {
		select {
		case l := <-stream:
			if l == changedLine {
				t.Fatalf("%s should not have been notified", who)
			}
		case <-deadline:
			return
		}
	}
}

func TestSSEReachesTheSameUsersOtherTabs(t *testing.T) {
	app := apitest.New(t)
	ana := app.Register("Ana", "ana@example.com")
	tab1, tab2 := apitest.OpenStream(t, ana), apitest.OpenStream(t, ana)

	ana.Do("PATCH", "/api/me", map[string]string{"name": "Ana Maria"}, 200, nil)
	expectChanged(t, tab1, "the tab that made the change")
	expectChanged(t, tab2, "Ana's other tab")
}

func TestSSEDoesNotReachOtherUsers(t *testing.T) {
	app := apitest.New(t)
	ana := app.Register("Ana", "ana@example.com")
	caio := app.Register("Caio", "caio@example.com")
	anaStream, caioStream := apitest.OpenStream(t, ana), apitest.OpenStream(t, caio)

	ana.Do("PATCH", "/api/me", map[string]string{"name": "Ana Maria"}, 200, nil)
	expectChanged(t, anaStream, "Ana")
	expectQuiet(t, caioStream, "Caio, who shares nothing")
}

func TestSSENeedsASession(t *testing.T) {
	app := apitest.New(t)
	if status := app.Anon().Status("GET", "/api/events", nil); status != 401 {
		t.Fatalf("status %d, want 401", status)
	}
}

// TestRadarChangesNotifyOpenTabs checks that what the background jobs change reaches an open screen without a reload.
func TestRadarChangesNotifyOpenTabs(t *testing.T) {
	app := apitest.New(t)
	ana := app.Register("Ana", "ana@example.com")
	stream := apitest.OpenStream(t, ana)
	app.Exec(`UPDATE sources SET enabled = 0`)

	if err := app.Radar().RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	expectChanged(t, stream, "an open tab after a fetch round")
}
