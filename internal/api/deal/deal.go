// Package deal serves the deals the person sees in Ofertas: the matches of each topic, and hiding one.
package deal

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"ofertas/internal/api/httpx"
)

// listLimit is the most matches one list returns.
const listLimit = 200

// Handler serves the deal routes.
type Handler struct {
	*httpx.Env
}

// New returns a Handler sharing env.
func New(env *httpx.Env) *Handler { return &Handler{Env: env} }

// Routes registers the deal routes on mux; user wraps the handlers that need a signed-in user.
func (h *Handler) Routes(mux *http.ServeMux, user func(httpx.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/deals", user(h.list))
	mux.Handle("POST /api/matches/hide", user(h.hide))
	mux.Handle("POST /api/matches/unhide", user(h.unhide))
	mux.Handle("POST /api/matches/decide", user(h.decide))
	mux.Handle("POST /api/matches/undecide", user(h.undecide))
}

// topicRef names the topic a deal matched.
type topicRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// dealDTO is one match as the web shows it: a deal seen through one topic. A price of 0 means unknown.
type dealDTO struct {
	ID            int64  `json:"id"`
	Title         string `json:"title"`
	Store         string `json:"store"`
	URL           string `json:"url"`
	PriceCents    int64  `json:"price_cents"`
	OldPriceCents int64  `json:"old_price_cents"`
	Coupon        string `json:"coupon"`
	FirstSeenAt   string `json:"first_seen_at"`
	// EndedAt is when the deal was found to have ended (Promobit said FINISHED); null while not known.
	EndedAt *string  `json:"ended_at"`
	Sources []string `json:"sources"`
	Topic   topicRef `json:"topic"`
	Hidden  bool     `json:"hidden"`
}

// list returns the matches of the caller's topics of one status, newest deal first, at most 200. A deal that ended
// more than the caller's ended_ttl_days ago is left out (0 means never), also from the topic filter and from
// review_count. A deal names only
// the sources the caller follows, switched on or off, so nobody learns which other channels exist. Hidden matches are left out unless
// hidden=1. The review list and review_count leave out paused topics. review_count is how many matches wait for Claude (not hidden), for the same topic filter.
func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	verdict := ""
	switch q.Get("status") {
	case "", "confirmed":
		verdict = "yes"
	case "review":
		verdict = "maybe"
	default:
		return httpx.ErrBadRequest("Filtro inválido")
	}
	var topicID int64
	if v := q.Get("topic"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			return httpx.ErrBadRequest("Tópico inválido")
		}
		topicID = id
	}
	withHidden := 0
	if q.Get("hidden") == "1" {
		withHidden = 1
	}
	userID := httpx.UserIDFrom(r.Context())
	endedCutoff, err := h.endedCutoff(r.Context(), userID)
	if err != nil {
		return err
	}

	rows, err := h.DB.QueryContext(r.Context(),
		`SELECT d.id, d.title, d.store, d.url, COALESCE(d.price_cents, 0), COALESCE(d.old_price_cents, 0),
		        COALESCE(d.coupon, ''), d.first_seen_at, d.ended_at,
		        COALESCE((SELECT group_concat(name, char(31)) FROM (
		          SELECT DISTINCT s.name AS name FROM deal_posts p JOIN sources s ON s.id = p.source_id
		          JOIN user_sources us ON us.source_id = p.source_id AND us.user_id = ?
		          WHERE p.deal_id = d.id ORDER BY s.name)), ''),
		        t.id, t.name, m.hidden_at IS NOT NULL
		 FROM matches m
		 JOIN deals d ON d.id = m.deal_id
		 JOIN topics t ON t.id = m.topic_id
		 WHERE m.verdict = ? AND (? = 0 OR m.topic_id = ?) AND (? = 1 OR m.hidden_at IS NULL)
		   AND (m.verdict = 'yes' OR t.paused = 0) AND t.user_id = ?
		   AND (? = '' OR d.ended_at IS NULL OR d.ended_at >= ?)
		 ORDER BY d.first_seen_at DESC, d.id DESC, t.id LIMIT ?`,
		userID, verdict, topicID, topicID, withHidden, userID, endedCutoff, endedCutoff, listLimit)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	deals := []dealDTO{}
	for rows.Next() {
		var d dealDTO
		var names string
		if err := rows.Scan(&d.ID, &d.Title, &d.Store, &d.URL, &d.PriceCents, &d.OldPriceCents, &d.Coupon,
			&d.FirstSeenAt, &d.EndedAt, &names, &d.Topic.ID, &d.Topic.Name, &d.Hidden); err != nil {
			return err
		}
		d.Sources = []string{}
		if names != "" {
			d.Sources = strings.Split(names, "\x1f")
		}
		deals = append(deals, d)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	var review int
	if err := h.DB.QueryRowContext(r.Context(),
		`SELECT COUNT(*) FROM matches m JOIN topics t ON t.id = m.topic_id JOIN deals d ON d.id = m.deal_id
		 WHERE m.verdict = 'maybe' AND m.hidden_at IS NULL AND t.paused = 0 AND (? = 0 OR m.topic_id = ?)
		   AND t.user_id = ? AND (? = '' OR d.ended_at IS NULL OR d.ended_at >= ?)`,
		topicID, topicID, userID, endedCutoff, endedCutoff).Scan(&review); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deals": deals, "review_count": review})
	return nil
}

// endedCutoff returns the stamp before which a deal that ended is too old for the person's list, from their
// ended_ttl_days, or "" when the limit is 0 (never hide).
func (h *Handler) endedCutoff(ctx context.Context, userID int64) (string, error) {
	var days int
	if err := h.DB.QueryRowContext(ctx, `SELECT ended_ttl_days FROM users WHERE id = ?`, userID).Scan(&days); err != nil {
		return "", err
	}
	if days == 0 {
		return "", nil
	}
	return httpx.Stamp(h.Now().AddDate(0, 0, -days)), nil
}

// pair identifies one match.
type pair struct {
	DealID  int64 `json:"deal_id"`
	TopicID int64 `json:"topic_id"`
}

// hide hides a match from the lists, so the person stops seeing it.
func (h *Handler) hide(w http.ResponseWriter, r *http.Request) error {
	return h.setHidden(w, r, true)
}

// unhide brings a hidden match back.
func (h *Handler) unhide(w http.ResponseWriter, r *http.Request) error {
	return h.setHidden(w, r, false)
}

// setHidden marks or clears hidden_at of the match in the request, answering 404 when there is no such match among
// the caller's topics.
func (h *Handler) setHidden(w http.ResponseWriter, r *http.Request, hide bool) error {
	var in pair
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	if in.DealID <= 0 || in.TopicID <= 0 {
		return httpx.ErrBadRequest("Informe a oferta e o tópico")
	}
	var at any
	if hide {
		at = httpx.Stamp(h.Now())
	}
	res, err := h.DB.ExecContext(r.Context(), `UPDATE matches SET hidden_at = ? WHERE deal_id = ? AND topic_id = ?
		 AND topic_id IN (SELECT id FROM topics WHERE user_id = ?)`,
		at, in.DealID, in.TopicID, httpx.UserIDFrom(r.Context()))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFoundMsg("Oferta não encontrada")
	}
	h.Mutated(r)
	httpx.NoContent(w)
	return nil
}

// decide records a person's verdict, "yes" or "no", on a match of one of their topics that is still under review. A "yes" is marked as
// notified (the person is looking at it, so no push) and still goes to the next digest. Neither the rules nor
// Claude change a manual decision afterwards.
func (h *Handler) decide(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		DealID  int64  `json:"deal_id"`
		TopicID int64  `json:"topic_id"`
		Verdict string `json:"verdict"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	if in.DealID <= 0 || in.TopicID <= 0 {
		return httpx.ErrBadRequest("Informe a oferta e o tópico")
	}
	if in.Verdict != "yes" && in.Verdict != "no" {
		return httpx.ErrBadRequest("Escolha confirmar ou descartar")
	}
	stamp := httpx.Stamp(h.Now())
	res, err := h.DB.ExecContext(r.Context(),
		`UPDATE matches SET verdict = ?, manual_at = ?,
		   notified_at = CASE WHEN ? = 'yes' THEN COALESCE(notified_at, ?) ELSE notified_at END
		 WHERE deal_id = ? AND topic_id = ? AND verdict = 'maybe'
		   AND topic_id IN (SELECT id FROM topics WHERE user_id = ?)`,
		in.Verdict, stamp, in.Verdict, stamp, in.DealID, in.TopicID, httpx.UserIDFrom(r.Context()))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFoundMsg("Esta oferta não está mais em análise")
	}
	h.Mutated(r)
	httpx.NoContent(w)
	return nil
}

// undecide puts a manual decision on one of the caller's topics back under review, for the "Desfazer" of the toast.
func (h *Handler) undecide(w http.ResponseWriter, r *http.Request) error {
	var in pair
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	if in.DealID <= 0 || in.TopicID <= 0 {
		return httpx.ErrBadRequest("Informe a oferta e o tópico")
	}
	res, err := h.DB.ExecContext(r.Context(),
		`UPDATE matches SET verdict = 'maybe', manual_at = NULL, review_issued_at = NULL
		 WHERE deal_id = ? AND topic_id = ? AND manual_at IS NOT NULL
		   AND topic_id IN (SELECT id FROM topics WHERE user_id = ?)`, in.DealID, in.TopicID, httpx.UserIDFrom(r.Context()))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFoundMsg("Oferta não encontrada")
	}
	h.Mutated(r)
	httpx.NoContent(w)
	return nil
}
