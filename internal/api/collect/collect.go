// Package collect serves the state of the fetch loop and lets the person start a round now.
package collect

import (
	"context"
	"database/sql"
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
	// Config returns the pause and the interval of the fetches.
	Config(ctx context.Context) (radar.CollectConfig, error)
	// Wake starts a round now, without the limit RunNow has, for when the fetches are resumed.
	Wake()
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
	mux.Handle("PUT /api/collect/config", user(h.AdminOnly(h.put)))
}

// statusDTO is what the Ofertas screen shows above the list. The times are null until the first round ends.
// Paused and IntervalMinutes are the administrator's settings, shown to everyone; the interval counts whole minutes,
// rounded up.
type statusDTO struct {
	Enabled         bool    `json:"enabled"`
	Running         bool    `json:"running"`
	Paused          bool    `json:"paused"`
	IntervalMinutes int     `json:"interval_minutes"`
	LastRunAt       *string `json:"last_run_at"`
	NextRunAt       *string `json:"next_run_at"`
}

// stamp returns t as a stored timestamp, or nil when t is zero.
func stamp(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := httpx.Stamp(t)
	return &s
}

// status returns the state of the loop with the settings.
func (h *Handler) status(ctx context.Context) (statusDTO, error) {
	cfg, err := h.c.Config(ctx)
	if err != nil {
		return statusDTO{}, err
	}
	s, looping := h.c.Status()
	return statusDTO{
		Enabled: looping, Running: s.Running, Paused: cfg.Paused,
		IntervalMinutes: int((cfg.Interval + time.Minute - 1) / time.Minute),
		LastRunAt:       stamp(s.LastRunAt), NextRunAt: stamp(s.NextRunAt),
	}, nil
}

// get returns the state of the fetch loop.
func (h *Handler) get(w http.ResponseWriter, r *http.Request) error {
	dto, err := h.status(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, dto)
	return nil
}

// configBody is the body of PUT /api/collect/config; a field left out keeps its value.
type configBody struct {
	Paused          *bool `json:"paused"`
	IntervalMinutes *int  `json:"interval_minutes"`
}

// put saves the pause and the interval, starts a round at once when the fetches were paused and are not any more,
// and tells every open tab. It is for the administrator only.
func (h *Handler) put(w http.ResponseWriter, r *http.Request) error {
	var in configBody
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	fields := httpx.FieldErrors{}
	if in.IntervalMinutes != nil && (*in.IntervalMinutes < 1 || *in.IntervalMinutes > radar.MaxIntervalMinutes) {
		fields.Add("interval_minutes", "Escolha entre 1 e 1440 minutos.")
	}
	if err := fields.Err(); err != nil {
		return err
	}
	before, err := h.c.Config(r.Context())
	if err != nil {
		return err
	}
	err = h.InTx(r.Context(), func(tx *sql.Tx) error {
		return radar.StoreCollectConfig(r.Context(), tx, in.Paused, in.IntervalMinutes)
	})
	if err != nil {
		return err
	}
	if before.Paused && in.Paused != nil && !*in.Paused {
		h.c.Wake()
	}
	h.NotifyAll(r.Context())
	dto, err := h.status(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, dto)
	return nil
}

// run asks the loop to start a round now and answers 202 without waiting for it.
func (h *Handler) run(w http.ResponseWriter, _ *http.Request) error {
	switch err := h.c.RunNow(); {
	case errors.Is(err, radar.ErrTooSoon):
		return &httpx.APIError{Status: http.StatusTooManyRequests, Code: "too_soon", Message: "Aguarde um minuto para buscar de novo."}
	case errors.Is(err, radar.ErrPaused):
		return httpx.ErrConflict("As buscas estão pausadas.")
	case errors.Is(err, radar.ErrNotRunning):
		return httpx.ErrConflict("A busca automática está desligada neste servidor.")
	case err != nil:
		return err
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}
