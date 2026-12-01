package source_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	apisource "ofertas/internal/api/source"
)

// recorder is a server that records the path of every request it gets and answers with handler.
type recorder struct {
	*httptest.Server
	mu    sync.Mutex
	paths []string
}

// newRecorder starts a recorder whose answers come from handler.
func newRecorder(t *testing.T, handler http.HandlerFunc) *recorder {
	t.Helper()
	r := &recorder{}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.paths = append(r.paths, req.URL.RequestURI())
		r.mu.Unlock()
		handler(w, req)
	}))
	t.Cleanup(r.Close)
	return r
}

// requests returns the request URIs seen so far.
func (r *recorder) requests() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.paths...)
}

func TestTelegramCheckReadsThePreviewOnce(t *testing.T) {
	page, err := os.ReadFile("../../source/testdata/telegram_vrlofertas.html")
	if err != nil {
		t.Fatal(err)
	}
	srv := newRecorder(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/s/vrlofertas" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(page)
	})
	check := apisource.NewTelegramCheck(srv.URL)

	if err := check(context.Background(), "vrlofertas"); err != nil {
		t.Fatalf("a channel with posts: %v", err)
	}
	if got := srv.requests(); len(got) != 1 || got[0] != "/s/vrlofertas" {
		t.Errorf("requests = %q, want one read of /s/vrlofertas", got)
	}
}

func TestTelegramCheckRefusesWhatIsNotAChannelPreview(t *testing.T) {
	tests := []struct {
		name   string
		handle string
		serve  http.HandlerFunc
	}{
		{"not found", "vrlofertas", http.NotFound},
		{"a page with no post", "vrlofertas", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("<html><body><div class=\"tgme_page_title\">Um grupo</div></body></html>"))
		}},
		{"a handle that is not one", "a/../../etc", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newRecorder(t, tt.serve)
			err := apisource.NewTelegramCheck(srv.URL)(context.Background(), tt.handle)
			if !errors.Is(err, apisource.ErrNoPreview) {
				t.Errorf("error = %v, want ErrNoPreview", err)
			}
		})
	}
}

// TestTelegramCheckDoesNotFollowRedirectsToOtherHosts checks that the one read stays on the host it was aimed at: a
// redirect to another host is refused and that host gets no request.
func TestTelegramCheckDoesNotFollowRedirectsToOtherHosts(t *testing.T) {
	other := newRecorder(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("internal")) })
	srv := newRecorder(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/s/vrlofertas", http.StatusFound)
	})
	err := apisource.NewTelegramCheck(srv.URL)(context.Background(), "vrlofertas")
	if !errors.Is(err, apisource.ErrNoPreview) {
		t.Errorf("error = %v, want ErrNoPreview", err)
	}
	if got := other.requests(); len(got) != 0 {
		t.Errorf("the other host got %q, want no request", got)
	}
}
