// Package collect serves the state of the fetch loop and lets the person start a round now.
package collect

import (
	"errors"
	"net/http"
	"time"

	"ofertas/internal/api/httpx"
	"ofertas/internal/radar"
)

// Collector is the fetch loop as the API sees it. *radar.Radar implements it.
type Collector interface {
	// Status returns the state of the loop, and false when the loop is not running.
	Status() (radar.Status, bool)
	// RunNow asks the loop to start a round now.
	RunNow() error
}

// Handler serves the collect routes.
type Handler struct {
	*httpx.Env
	c Collector
}

// New returns a Handler sharing env that reads and wakes c.
func New(env *httpx.Env, c Collector) *Handler { return &Handler{Env: env, c: c} }

// Routes registers the collect routes on mux; user wraps the handlers that need a signed-in user.
func (h *Handler) Routes(mux *http.ServeMux, user func(httpx.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/collect", user(h.get))
	mux.Handle("POST /api/collect/run", user(h.run))
}

// statusDTO is what the Ofertas screen shows above the list. The times are null until the first round ends.
type statusDTO struct {
	Enabled   bool    `json:"enabled"`
	Running   bool    `json:"running"`
	LastRunAt *string `json:"last_run_at"`
	NextRunAt *string `json:"next_run_at"`
}

// stamp returns t as a stored timestamp, or nil when t is zero.
func stamp(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := httpx.Stamp(t)
	return &s
}

// get returns the state of the fetch loop.
func (h *Handler) get(w http.ResponseWriter, _ *http.Request) error {
	s, looping := h.c.Status()
	httpx.WriteJSON(w, http.StatusOK, statusDTO{
		Enabled: looping, Running: s.Running, LastRunAt: stamp(s.LastRunAt), NextRunAt: stamp(s.NextRunAt),
	})
	return nil
}

// run asks the loop to start a round now and answers 202 without waiting for it.
func (h *Handler) run(w http.ResponseWriter, _ *http.Request) error {
	switch err := h.c.RunNow(); {
	case errors.Is(err, radar.ErrTooSoon):
		return &httpx.APIError{Status: http.StatusTooManyRequests, Code: "too_soon", Message: "Aguarde um minuto para buscar de novo."}
	case errors.Is(err, radar.ErrNotRunning):
		return httpx.ErrConflict("A busca automática está desligada neste servidor.")
	case err != nil:
		return err
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}
