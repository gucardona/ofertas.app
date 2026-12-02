// Package internalroutes serves the routes of the internal listener, which only `ofertas review` calls: the pairs
// that wait for Claude, Claude's verdicts and the count of Claude calls. It is never reachable through the
// public server.
package internalroutes

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"ofertas/internal/api/httpx"
)

const (
	// pendingLimit is the most pairs one pending call returns.
	pendingLimit = 50
	// issueWindow is how long an issued pair may be answered, and how long it waits before being issued again.
	issueWindow = time.Hour
)

// errBadToken is the answer for a missing or wrong bearer token.
var errBadToken = &httpx.APIError{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "Token inválido"}

// Notifier sends the pushes owed after verdicts changed. *radar.Radar implements it.
type Notifier interface {
	// NotifyPending pushes the "yes" matches of urgent topics that were not notified yet.
	NotifyPending(ctx context.Context) error
}

// Handler serves the internal routes. With an empty token it refuses every request.
type Handler struct {
	*httpx.Env
	token    [sha256.Size]byte
	hasToken bool
	notifier Notifier
}

// New returns a Handler sharing env, guarded by token. notifier is called after a verdict turns a pair into
// a "yes".
func New(env *httpx.Env, token string, notifier Notifier) *Handler {
	return &Handler{Env: env, token: sha256.Sum256([]byte(token)), hasToken: token != "", notifier: notifier}
}

// Routes registers the internal routes on mux.
func (h *Handler) Routes(mux *http.ServeMux) {
	mux.Handle("GET /internal/pending", h.Handle(h.authorized(h.pending)))
	mux.Handle("POST /internal/verdicts", h.Handle(h.authorized(h.verdicts)))
	mux.Handle("POST /internal/calls", h.Handle(h.authorized(h.calls)))
	mux.Handle("POST /internal/paused", h.Handle(h.authorized(h.paused)))
}

// authorized runs next only when the request carries the bearer token. Both sides are hashed first so the
// comparison takes the same time whatever the length of what the caller sent.
func (h *Handler) authorized(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		sum := sha256.Sum256([]byte(got))
		if !h.hasToken || !ok || subtle.ConstantTimeCompare(sum[:], h.token[:]) != 1 {
			return errBadToken
		}
		return next(w, r)
	}
}

// pendingDeal is the deal part of a pair sent to the reviewer. A price of 0 means unknown.
type pendingDeal struct {
	Title      string `json:"title"`
	Store      string `json:"store"`
	PriceCents int64  `json:"price_cents"`
}

// pendingTopic is the topic part of a pair sent to the reviewer. A max price of 0 means no ceiling, and a min price of 0 no floor.
type pendingTopic struct {
	Name          string   `json:"name"`
	MaxPriceCents int64    `json:"max_price_cents"`
	MinPriceCents int64    `json:"min_price_cents"`
	All           []string `json:"all"`
	Any           []string `json:"any"`
	None          []string `json:"none"`
}

// pendingPair is one (deal, topic) pair that waits for a verdict.
type pendingPair struct {
	DealID  int64        `json:"deal_id"`
	TopicID int64        `json:"topic_id"`
	Deal    pendingDeal  `json:"deal"`
	Topic   pendingTopic `json:"topic"`
}

// pending hands out up to 50 "maybe" pairs, oldest first, that were never issued or were issued more than an hour
// ago, and records the moment they were issued. Paused topics, hidden matches and topics with no owner (nobody
// could see their matches) are left out. Nothing is handed out once today's cap of calls is used.
// Every pair of one call belongs to one owner, the owner of the oldest waiting pair, so a topic one person wrote
// never shares a prompt with another person's pairs. The daily cap is shared by everyone.
func (h *Handler) pending(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	pairs := []pendingPair{}
	var calls int
	err := h.InTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT calls FROM review_calls WHERE day = ?), 0)`, h.Today()).Scan(&calls)
		if err != nil || calls >= h.Cfg.ReviewDailyCap {
			return err
		}
		now := h.Now()
		rows, err := tx.QueryContext(ctx,
			`WITH waiting AS (
			   SELECT m.deal_id, m.topic_id, m.created_at, t.user_id
			   FROM matches m JOIN topics t ON t.id = m.topic_id
			   WHERE m.verdict = 'maybe' AND m.hidden_at IS NULL AND t.paused = 0 AND t.user_id IS NOT NULL
			     AND (m.review_issued_at IS NULL OR m.review_issued_at < ?))
			 SELECT w.deal_id, w.topic_id, d.title, d.store, COALESCE(d.price_cents, 0), t.name, COALESCE(t.max_price_cents, 0), COALESCE(t.min_price_cents, 0)
			 FROM waiting w
			 JOIN deals d ON d.id = w.deal_id
			 JOIN topics t ON t.id = w.topic_id
			 WHERE w.user_id = (SELECT user_id FROM waiting ORDER BY created_at, deal_id, topic_id LIMIT 1)
			 ORDER BY w.created_at, w.deal_id, w.topic_id LIMIT ?`,
			httpx.Stamp(now.Add(-issueWindow)), pendingLimit)
		if err != nil {
			return err
		}
		for rows.Next() {
			var p pendingPair
			if err := rows.Scan(&p.DealID, &p.TopicID, &p.Deal.Title, &p.Deal.Store, &p.Deal.PriceCents,
				&p.Topic.Name, &p.Topic.MaxPriceCents, &p.Topic.MinPriceCents); err != nil {
				_ = rows.Close()
				return err
			}
			p.Topic.All, p.Topic.Any, p.Topic.None = []string{}, []string{}, []string{}
			pairs = append(pairs, p)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		for i := range pairs {
			p := &pairs[i]
			if err := loadTerms(ctx, tx, p); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE matches SET review_issued_at = ? WHERE deal_id = ? AND topic_id = ?`,
				httpx.Stamp(now), p.DealID, p.TopicID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pairs": pairs, "calls_today": calls, "daily_cap": h.Cfg.ReviewDailyCap})
	return nil
}

// loadTerms fills the terms of the topic of p.
func loadTerms(ctx context.Context, tx *sql.Tx, p *pendingPair) error {
	rows, err := tx.QueryContext(ctx, `SELECT kind, term FROM topic_terms WHERE topic_id = ? ORDER BY kind, term`, p.TopicID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var kind, term string
		if err := rows.Scan(&kind, &term); err != nil {
			return err
		}
		switch kind {
		case "all":
			p.Topic.All = append(p.Topic.All, term)
		case "any":
			p.Topic.Any = append(p.Topic.Any, term)
		case "none":
			p.Topic.None = append(p.Topic.None, term)
		}
	}
	return rows.Err()
}

// verdict is one answer of the reviewer.
type verdict struct {
	DealID  int64  `json:"deal_id"`
	TopicID int64  `json:"topic_id"`
	Verdict string `json:"verdict"`
}

// verdicts stores the answers for pairs issued in the last hour that are still "maybe". Everything else is
// ignored and counted. A "yes" may owe a push, which is sent before answering.
func (h *Handler) verdicts(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Verdicts []verdict `json:"verdicts"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	cutoff := httpx.Stamp(h.Now().Add(-issueWindow))
	var applied, yes int
	err := h.InTx(ctx, func(tx *sql.Tx) error {
		for _, v := range in.Verdicts {
			if v.Verdict != "yes" && v.Verdict != "no" {
				continue
			}
			res, err := tx.ExecContext(ctx,
				`UPDATE matches SET verdict = ?, decided_by = 'claude'
				 WHERE deal_id = ? AND topic_id = ? AND verdict = 'maybe' AND review_issued_at >= ?`,
				v.Verdict, v.DealID, v.TopicID, cutoff)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				applied++
				if v.Verdict == "yes" {
					yes++
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	// verdicts come from a pass where Claude answered, so it is not paused any more
	if _, err := h.DB.ExecContext(ctx,
		`DELETE FROM settings WHERE key IN ('review_paused_until', 'review_paused_at')`); err != nil {
		return err
	}
	if yes > 0 && h.notifier != nil {
		// a failed push is retried by the next fetch round: the match stays unnotified
		if err := h.notifier.NotifyPending(ctx); err != nil {
			h.Log.ErrorContext(ctx, "push after verdicts", "err", err)
		}
	}
	if applied > 0 {
		h.NotifyAll(ctx)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]int{"applied": applied, "ignored": len(in.Verdicts) - applied})
	return nil
}

// paused records that Claude stopped answering because the plan's usage limit was reached, and when it resumes
// when Claude Code said so. Only a timestamp is accepted, never Claude's own text.
func (h *Handler) paused(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ResumesAt *string `json:"resumes_at"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	until := ""
	if in.ResumesAt != nil {
		t, err := time.Parse(httpx.TSLayout, *in.ResumesAt)
		if err != nil {
			return httpx.ErrBadRequest("resumes_at must be a timestamp")
		}
		until = httpx.Stamp(t)
	}
	err := h.InTx(r.Context(), func(tx *sql.Tx) error {
		for k, v := range map[string]string{"review_paused_until": until, "review_paused_at": httpx.Stamp(h.Now())} {
			if _, err := tx.ExecContext(r.Context(),
				`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	h.NotifyAll(r.Context())
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// calls counts one Claude call for today, in the configured time zone.
func (h *Handler) calls(w http.ResponseWriter, r *http.Request) error {
	var none struct{}
	if err := httpx.Decode(w, r, &none); err != nil {
		return err
	}
	var n int
	if err := h.DB.QueryRowContext(r.Context(),
		`INSERT INTO review_calls (day, calls) VALUES (?, 1) ON CONFLICT (day) DO UPDATE SET calls = calls + 1 RETURNING calls`,
		h.Today()).Scan(&n); err != nil {
		return err
	}
	h.NotifyAll(r.Context())
	httpx.WriteJSON(w, http.StatusOK, map[string]int{"calls_today": n, "daily_cap": h.Cfg.ReviewDailyCap})
	return nil
}
