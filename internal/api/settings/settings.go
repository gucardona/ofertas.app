// Package settings serves the person's settings: the daily digest, the Claude review counter and the test push.
package settings

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"ofertas/internal/api/httpx"
	"ofertas/internal/notify"
)

const (
	// defaultDigestHour is the digest hour when none is stored.
	defaultDigestHour = 20
)

// Pusher publishes a push notification. notify.Ntfy implements it.
type Pusher interface {
	// Send publishes p.
	Send(ctx context.Context, p notify.Push) error
}

// Handler serves the settings routes.
type Handler struct {
	*httpx.Env
	ntfy Pusher
}

// New returns a Handler sharing env. ntfy sends the test push; nil means pushes are not configured.
func New(env *httpx.Env, ntfy Pusher) *Handler { return &Handler{Env: env, ntfy: ntfy} }

// Routes registers the settings routes on mux; user wraps the handlers that need a signed-in user.
func (h *Handler) Routes(mux *http.ServeMux, user func(httpx.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/settings", user(h.get))
	mux.Handle("PUT /api/settings", user(h.put))
	mux.Handle("POST /api/settings/ntfy-test", user(h.ntfyTest))
}

// settingsDTO is what Ajustes shows. The last two fields tell whether the server has pushes and the e-mail
// digest configured at all.
type settingsDTO struct {
	DigestEnabled    bool `json:"digest_enabled"`
	DigestHour       int  `json:"digest_hour"`
	ReviewCallsToday int  `json:"review_calls_today"`
	ReviewDailyCap   int  `json:"review_daily_cap"`
	NtfyConfigured   bool `json:"ntfy_configured"`
	DigestConfigured bool `json:"digest_configured"`
}

// read returns the current settings.
func (h *Handler) read(ctx context.Context) (settingsDTO, error) {
	out := settingsDTO{
		DigestEnabled: true, DigestHour: defaultDigestHour, ReviewDailyCap: h.Cfg.ReviewDailyCap,
		NtfyConfigured: h.ntfy != nil, DigestConfigured: h.Cfg.DigestEnabled(),
	}
	rows, err := h.DB.QueryContext(ctx, `SELECT key, value FROM settings WHERE key IN ('digest_enabled', 'digest_hour')`)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return out, err
		}
		switch k {
		case "digest_enabled":
			out.DigestEnabled = v == "1"
		case "digest_hour":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 23 {
				out.DigestHour = n
			}
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	err = h.DB.QueryRowContext(ctx, `SELECT calls FROM review_calls WHERE day = ?`, h.Today()).Scan(&out.ReviewCallsToday)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	return out, nil
}

// get returns the settings.
func (h *Handler) get(w http.ResponseWriter, r *http.Request) error {
	s, err := h.read(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, s)
	return nil
}

// put changes the digest settings; a field left out is kept as it is.
func (h *Handler) put(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		DigestEnabled *bool `json:"digest_enabled"`
		DigestHour    *int  `json:"digest_hour"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	if in.DigestHour != nil && (*in.DigestHour < 0 || *in.DigestHour > 23) {
		return httpx.ValidationError(map[string]string{"digest_hour": "Escolha uma hora entre 0 e 23."})
	}
	err := h.InTx(r.Context(), func(tx *sql.Tx) error {
		if in.DigestEnabled != nil {
			if err := upsert(r.Context(), tx, "digest_enabled", boolText(*in.DigestEnabled)); err != nil {
				return err
			}
		}
		if in.DigestHour != nil {
			return upsert(r.Context(), tx, "digest_hour", strconv.Itoa(*in.DigestHour))
		}
		return nil
	})
	if err != nil {
		return err
	}
	s, err := h.read(r.Context())
	if err != nil {
		return err
	}
	h.Mutated(r)
	httpx.WriteJSON(w, http.StatusOK, s)
	return nil
}

// boolText stores b as "1" or "0".
func boolText(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// upsert stores a setting.
func upsert(ctx context.Context, q httpx.Querier, key, value string) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// ntfyTest sends a test push so the person can check the phone is subscribed.
func (h *Handler) ntfyTest(w http.ResponseWriter, r *http.Request) error {
	if h.ntfy == nil {
		return httpx.ErrConflict("As notificações não estão configuradas neste servidor.")
	}
	push := notify.Push{
		Title:   "Teste do ofertas.app",
		Message: "Se você está vendo isto, as notificações estão funcionando.",
		AppURL:  h.Cfg.PublicURL,
		Tags:    []string{"white_check_mark"},
	}
	if err := h.ntfy.Send(r.Context(), push); err != nil {
		h.Log.WarnContext(r.Context(), "send test push", "err", err)
		return &httpx.APIError{Status: http.StatusBadGateway, Code: "upstream",
			Message: "Não foi possível enviar a notificação de teste."}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}
