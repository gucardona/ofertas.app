// Package settings serves the signed-in person's settings: the push code, the daily digest, the Claude review
// counter and the test notifications.
package settings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"ofertas/internal/api/auth"
	"ofertas/internal/api/httpx"
	"ofertas/internal/notify"
)

const (
	// maxDigestTo is the longest e-mail address, in bytes, that RFC 5321 allows.
	maxDigestTo = 254
	// maxEndedTTLDays is the longest time limit for an ended deal, the 30 days housekeeping keeps a deal.
	maxEndedTTLDays = 30
	// testLimit is how many test sends and code rotations one person may do per testWindow.
	testLimit = 3
	// testWindow is the period testLimit counts over.
	testWindow = time.Hour
)

// Pusher publishes a push notification. notify.Ntfy implements it.
type Pusher interface {
	// Send publishes p to the ntfy topic.
	Send(ctx context.Context, topic string, p notify.Push) error
}

// DigestTester sends a test digest. *radar.Radar implements it.
type DigestTester interface {
	// SendTestDigest sends the digest e-mail of the account userID now, without using up the day's digest.
	SendTestDigest(ctx context.Context, userID int64) error
}

// Handler serves the settings routes.
type Handler struct {
	*httpx.Env
	ntfy    Pusher
	digest  DigestTester
	limiter *httpx.RateLimiter
}

// New returns a Handler sharing env. ntfy sends the test push; nil means pushes are not configured. digest sends the
// test digest, which the server refuses when the e-mail is not configured.
func New(env *httpx.Env, ntfy Pusher, digest DigestTester) *Handler {
	return &Handler{
		Env: env, ntfy: ntfy, digest: digest,
		limiter: httpx.NewRateLimiterWithClock(testLimit, testWindow, func() time.Time { return env.Now() }),
	}
}

// Routes registers the settings routes on mux; user wraps the handlers that need a signed-in user.
func (h *Handler) Routes(mux *http.ServeMux, user func(httpx.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/settings", user(h.get))
	mux.Handle("PUT /api/settings", user(h.put))
	mux.Handle("POST /api/settings/ntfy-test", user(h.ntfyTest))
	mux.Handle("POST /api/settings/digest-test", user(h.digestTest))
	mux.Handle("POST /api/settings/push-topic/rotate", user(h.rotatePushTopic))
	mux.Handle("GET /api/review", user(h.review))
}

// settingsDTO is what Ajustes shows. PushTopic is the caller's own secret ntfy code, null when they have none.
// DigestConfigured tells whether the server can send the e-mail digest at all.
type settingsDTO struct {
	DigestEnabled    bool    `json:"digest_enabled"`
	DigestHour       int     `json:"digest_hour"`
	DigestTo         string  `json:"digest_to"`
	AccountEmail     string  `json:"account_email"`
	PushTopic        *string `json:"push_topic"`
	NtfyServer       string  `json:"ntfy_server"`
	ReviewCallsToday int     `json:"review_calls_today"`
	ReviewDailyCap   int     `json:"review_daily_cap"`
	DigestConfigured bool    `json:"digest_configured"`
	// EndedTTLDays is how many days an ended deal stays in the caller's list; 0 means never hide it.
	EndedTTLDays int `json:"ended_ttl_days"`
}

// read returns the settings of the account userID.
func (h *Handler) read(ctx context.Context, userID int64) (settingsDTO, error) {
	out := settingsDTO{
		ReviewDailyCap: h.Cfg.ReviewDailyCap, NtfyServer: h.Cfg.NtfyServer,
		DigestConfigured: h.Cfg.DigestEnabled(),
	}
	var topic sql.NullString
	err := h.DB.QueryRowContext(ctx,
		`SELECT digest_enabled, digest_hour, digest_to, email, push_topic, ended_ttl_days FROM users WHERE id = ?`, userID).
		Scan(&out.DigestEnabled, &out.DigestHour, &out.DigestTo, &out.AccountEmail, &topic, &out.EndedTTLDays)
	if err != nil {
		return out, err
	}
	if topic.Valid && topic.String != "" {
		out.PushTopic = &topic.String
	}
	err = h.DB.QueryRowContext(ctx, `SELECT calls FROM review_calls WHERE day = ?`, h.Today()).Scan(&out.ReviewCallsToday)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	return out, nil
}

// get returns the caller's settings.
func (h *Handler) get(w http.ResponseWriter, r *http.Request) error {
	s, err := h.read(r.Context(), httpx.UserIDFrom(r.Context()))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, s)
	return nil
}

// put changes the caller's digest settings and ended-deal limit; a field left out is kept as it is.
func (h *Handler) put(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		DigestEnabled *bool   `json:"digest_enabled"`
		DigestHour    *int    `json:"digest_hour"`
		DigestTo      *string `json:"digest_to"`
		EndedTTLDays  *int    `json:"ended_ttl_days"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	if in.DigestHour != nil && (*in.DigestHour < 0 || *in.DigestHour > 23) {
		return httpx.ValidationError(map[string]string{"digest_hour": "Escolha uma hora entre 0 e 23."})
	}
	if in.EndedTTLDays != nil && (*in.EndedTTLDays < 0 || *in.EndedTTLDays > maxEndedTTLDays) {
		return httpx.ValidationError(map[string]string{"ended_ttl_days": "Escolha entre 0 e 30 dias."})
	}
	var digestTo *string
	if in.DigestTo != nil {
		addr, ok := parseDigestTo(*in.DigestTo)
		if !ok {
			return httpx.ValidationError(map[string]string{"digest_to": "Informe um e-mail válido."})
		}
		digestTo = &addr
	}
	userID := httpx.UserIDFrom(r.Context())
	err := h.InTx(r.Context(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(r.Context(),
			`UPDATE users SET digest_enabled = COALESCE(?, digest_enabled), digest_hour = COALESCE(?, digest_hour),
			        digest_to = COALESCE(?, digest_to), ended_ttl_days = COALESCE(?, ended_ttl_days) WHERE id = ?`,
			in.DigestEnabled, in.DigestHour, digestTo, in.EndedTTLDays, userID)
		return err
	})
	if err != nil {
		return err
	}
	s, err := h.read(r.Context(), userID)
	if err != nil {
		return err
	}
	h.Mutated(r)
	httpx.WriteJSON(w, http.StatusOK, s)
	return nil
}

// parseDigestTo checks the digest address: empty (use the account e-mail) or a single address of at most 254
// characters, with no line break. It returns the bare address, without a display name.
func parseDigestTo(raw string) (string, bool) {
	if raw == "" {
		return "", true
	}
	if len(raw) > maxDigestTo || strings.ContainsAny(raw, "\r\n") {
		return "", false
	}
	addr, err := mail.ParseAddress(raw)
	if err != nil || len(addr.Address) > maxDigestTo {
		return "", false
	}
	return addr.Address, true
}

// limited reports an error when the caller used up their sends of the named action in the last hour. The count is
// per person and per action.
func (h *Handler) limited(r *http.Request, action string) error {
	if h.limiter.Allow(fmt.Sprintf("%s:%d", action, httpx.UserIDFrom(r.Context()))) {
		return nil
	}
	return &httpx.APIError{Status: http.StatusTooManyRequests, Code: "rate_limited",
		Message: "Muitas tentativas. Tente de novo em uma hora."}
}

// pushTopic returns the caller's push topic, empty when they have none.
func (h *Handler) pushTopic(ctx context.Context, userID int64) (string, error) {
	var topic sql.NullString
	if err := h.DB.QueryRowContext(ctx, `SELECT push_topic FROM users WHERE id = ?`, userID).Scan(&topic); err != nil {
		return "", err
	}
	return topic.String, nil
}

// ntfyTest sends a test push to the caller's phone so they can check it is subscribed.
func (h *Handler) ntfyTest(w http.ResponseWriter, r *http.Request) error {
	if h.ntfy == nil {
		return httpx.ErrConflict("As notificações não estão configuradas neste servidor.")
	}
	topic, err := h.pushTopic(r.Context(), httpx.UserIDFrom(r.Context()))
	if err != nil {
		return err
	}
	if topic == "" {
		return httpx.ErrConflict("Você ainda não tem um código de notificação.")
	}
	if err := h.limited(r, "ntfy-test"); err != nil {
		return err
	}
	push := notify.Push{
		Title:   "Teste do ofertas.app",
		Message: "Se você está vendo isto, as notificações estão funcionando.",
		AppURL:  h.Cfg.PublicURL,
		Tags:    []string{"white_check_mark"},
	}
	if err := h.ntfy.Send(r.Context(), topic, push); err != nil {
		h.Log.WarnContext(r.Context(), "send test push", "err", err)
		return &httpx.APIError{Status: http.StatusBadGateway, Code: "upstream",
			Message: "Não foi possível enviar a notificação de teste."}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

// rotatePushTopic gives the caller a new push code, which replaces the old one (and creates one when they had
// none), and returns it.
func (h *Handler) rotatePushTopic(w http.ResponseWriter, r *http.Request) error {
	if err := h.limited(r, "rotate"); err != nil {
		return err
	}
	topic, err := auth.NewPushTopic()
	if err != nil {
		return err
	}
	if _, err := h.DB.ExecContext(r.Context(), `UPDATE users SET push_topic = ? WHERE id = ?`, topic,
		httpx.UserIDFrom(r.Context())); err != nil {
		return err
	}
	h.Mutated(r)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"push_topic": topic})
	return nil
}

// reviewDTO says whether Claude is reviewing the deals under review, and if not, why and until when.
type reviewDTO struct {
	// State is "ok", "cap" (today's calls are used up) or "plan_limit" (Claude stopped answering).
	State string `json:"state"`
	// ResumesAt is when Claude comes back: the next local midnight for "cap", the reset Claude Code reported for
	// "plan_limit" (null when it reported none), null for "ok".
	ResumesAt  *string `json:"resumes_at"`
	CallsToday int     `json:"calls_today"`
	DailyCap   int     `json:"daily_cap"`
}

// review returns the state of the Claude review, for the "Em análise" tab.
func (h *Handler) review(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out := reviewDTO{State: "ok", DailyCap: h.Cfg.ReviewDailyCap}
	err := h.DB.QueryRowContext(ctx, `SELECT calls FROM review_calls WHERE day = ?`, h.Today()).Scan(&out.CallsToday)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	now := h.Now().UTC()

	var until string
	err = h.DB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'review_paused_until'`).Scan(&until)
	switch {
	case err == nil:
		if until == "" {
			out.State = "plan_limit"
		} else if t, perr := time.Parse(httpx.TSLayout, until); perr == nil && t.After(now) {
			out.State, out.ResumesAt = "plan_limit", &until
		}
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}

	if out.State == "ok" && out.DailyCap > 0 && out.CallsToday >= out.DailyCap {
		loc := h.Cfg.Location
		if loc == nil {
			loc = time.UTC
		}
		local := now.In(loc)
		midnight := httpx.Stamp(time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, loc))
		out.State, out.ResumesAt = "cap", &midnight
	}
	httpx.WriteJSON(w, http.StatusOK, out)
	return nil
}

// digestTest sends the digest e-mail now, as a test, so the person can see it and check the sender setup.
func (h *Handler) digestTest(w http.ResponseWriter, r *http.Request) error {
	if !h.Cfg.DigestEnabled() {
		return httpx.ErrConflict("O resumo por e-mail não está configurado neste servidor.")
	}
	if err := h.limited(r, "digest-test"); err != nil {
		return err
	}
	if err := h.digest.SendTestDigest(r.Context(), httpx.UserIDFrom(r.Context())); err != nil {
		h.Log.WarnContext(r.Context(), "send test digest", "err", err)
		return &httpx.APIError{Status: http.StatusBadGateway, Code: "upstream",
			Message: "Não foi possível enviar o resumo de teste."}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}
