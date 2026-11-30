package httpx_test

import (
	"testing"
	"time"

	"ofertas/internal/api/httpx"
)

func TestRateLimiter(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	l := httpx.NewRateLimiterWithClock(3, time.Minute, func() time.Time { return now })
	for i := 0; i < 3; i++ {
		if !l.Allow("a") {
			t.Fatalf("attempt %d should pass", i+1)
		}
	}
	if l.Allow("a") {
		t.Fatal("the 4th attempt inside the window should be blocked")
	}
	if !l.Allow("b") {
		t.Fatal("another key is not affected")
	}
	now = now.Add(time.Minute - time.Nanosecond)
	if l.Allow("a") {
		t.Fatal("just inside the window the key is still blocked")
	}
	now = now.Add(time.Nanosecond)
	if !l.Allow("a") {
		t.Fatal("once the window has passed the key passes again")
	}
}
