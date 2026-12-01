// Package source serves the deal sources of each person: the channels they follow, switching them on and off,
// following new Telegram channels and unfollowing them. The sources table is a shared catalog that nobody sees as a
// whole; every route works through the caller's own user_sources rows.
package source

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"ofertas/internal/api/httpx"
	src "ofertas/internal/source"
)

const (
	// statsWindow is how far back the per-source counts look.
	statsWindow = 30 * 24 * time.Hour
	// checkTimeout is how long the one-time check of a new channel may take.
	checkTimeout = 20 * time.Second
	// telegramOrigin is the only host a channel is read from. It is a constant, never built from what a person types.
	telegramOrigin = "https://t.me"

	// maxFollowed is the most channels one person follows, the shipped ones included.
	maxFollowed = 15
	// maxCatalog is the most channels the app keeps that at least one person follows.
	maxCatalog = 200
	// maxAddsPerHour is the most new channels one person may have the app read from Telegram in an hour.
	maxAddsPerHour = 10
	// addsWindow is the window of maxAddsPerHour.
	addsWindow = time.Hour
)

// The messages for a channel that cannot be added, in the words of the design table "What can be added".
const (
	// notFoundMsg is the message for a channel whose public preview cannot be read.
	notFoundMsg = "Canal não encontrado ou sem prévia pública. Só canais públicos funcionam."
	// inviteMsg is the message for an invite link.
	inviteMsg = "Links de convite são de grupos privados. Só canais públicos com prévia na web funcionam."
	// whatsappMsg is the message for a WhatsApp link.
	whatsappMsg = "O WhatsApp não é suportado. Procure o mesmo canal no Telegram."
	// handleMsg is the message for anything that is not the name of a public Telegram channel.
	handleMsg = "Informe o nome de um canal público do Telegram, como @nomedocanal."
	// alreadyMsg is the message for a channel the person already follows.
	alreadyMsg = "Você já segue este canal."
	// tooManyFollowedMsg is the message for a person who follows maxFollowed channels.
	tooManyFollowedMsg = "Você já segue 15 canais. Deixe de seguir algum para adicionar outro."
	// catalogFullMsg is the message for a new channel when the app already keeps maxCatalog.
	catalogFullMsg = "O app já chegou ao limite de canais. Tente outro canal que já esteja na lista."
	// cannotUnfollowMsg is the message for Promobit, which can only be switched off.
	cannotUnfollowMsg = "Esta fonte não pode ser excluída, só desligada."
)

// ErrNoPreview is what a Checker returns for a channel that does not exist or has no public preview.
var ErrNoPreview = errors.New("source: channel has no public preview")

// Checker verifies, once, that a Telegram channel can be read before it is added. Tests replace it so they do
// not reach the network.
type Checker func(ctx context.Context, handle string) error

// CheckTelegram is the Checker used in production: it reads https://t.me/s/<handle>, which Telegram serves as the
// public preview of a channel, and requires at least one post. The host is fixed to t.me.
var CheckTelegram = NewTelegramCheck(telegramOrigin)

// NewTelegramCheck returns a Checker that reads the preview of a channel from baseURL, which is "https://t.me" in
// production and a test server in tests. The handle has to be a valid channel handle, so it cannot change the path or
// the host, and a redirect to another host is refused, so a response cannot send the read anywhere else.
func NewTelegramCheck(baseURL string) Checker {
	return func(ctx context.Context, handle string) error {
		base, err := url.Parse(baseURL)
		if err != nil {
			return errors.Join(ErrNoPreview, err)
		}
		client := &http.Client{
			Timeout: checkTimeout,
			CheckRedirect: func(req *http.Request, _ []*http.Request) error {
				if req.URL.Host != base.Host || req.URL.Scheme != base.Scheme {
					return errors.New("source: redirect to another host refused")
				}
				return nil
			},
		}
		t := &src.Telegram{Handle: handle, BaseURL: baseURL, Client: client}
		posts, err := t.Fetch(ctx, "")
		if err != nil {
			return errors.Join(ErrNoPreview, err)
		}
		if len(posts) == 0 {
			return ErrNoPreview
		}
		return nil
	}
}

// Rematcher matches the recent deals of a source against a person's topics. *radar.Radar implements it.
type Rematcher interface {
	// RematchSource matches the recent deals that sourceID has posted against the topics of userID.
	RematchSource(ctx context.Context, userID, sourceID int64) error
}

// Handler serves the source routes.
type Handler struct {
	*httpx.Env
	check   Checker
	rematch Rematcher
	adds    *httpx.RateLimiter
}

// New returns a Handler sharing env that verifies new channels with check and rematches a person's topics with
// rematch when they follow or switch on a source.
func New(env *httpx.Env, check Checker, rematch Rematcher) *Handler {
	return &Handler{Env: env, check: check, rematch: rematch, adds: httpx.NewRateLimiter(maxAddsPerHour, addsWindow)}
}

// Routes registers the source routes on mux; user wraps the handlers that need a signed-in user.
func (h *Handler) Routes(mux *http.ServeMux, user func(httpx.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/sources", user(h.list))
	mux.Handle("POST /api/sources", user(h.create))
	mux.Handle("PUT /api/sources/{id}", user(h.update))
	mux.Handle("DELETE /api/sources/{id}", user(h.remove))
}

// sourceDTO is a source the caller follows, with whether the caller has it switched on, how it is doing and what it
// brought in the last 30 days.
type sourceDTO struct {
	ID           int64   `json:"id"`
	Kind         string  `json:"kind"`
	Name         string  `json:"name"`
	Handle       string  `json:"handle"`
	Enabled      bool    `json:"enabled"`
	LastFetchAt  *string `json:"last_fetch_at"`
	LastError    string  `json:"last_error"`
	Deals30d     int     `json:"deals_30d"`
	Exclusive30d int     `json:"exclusive_30d"`
}

// load returns the sources userID follows, in creation order, or only the one with the given id when id is not zero.
// exclusive_30d counts the deals no other source userID follows posted in the window.
func (h *Handler) load(ctx context.Context, userID, id int64) ([]sourceDTO, error) {
	cutoff := httpx.Stamp(h.Now().Add(-statsWindow))
	rows, err := h.DB.QueryContext(ctx,
		`SELECT s.id, s.kind, s.name, s.handle, us.enabled, s.last_fetch_at, s.last_error,
		        (SELECT COUNT(DISTINCT p.deal_id) FROM deal_posts p WHERE p.source_id = s.id AND p.seen_at >= ?),
		        (SELECT COUNT(DISTINCT p.deal_id) FROM deal_posts p WHERE p.source_id = s.id AND p.seen_at >= ?
		           AND NOT EXISTS (SELECT 1 FROM deal_posts q JOIN user_sources mine ON mine.source_id = q.source_id
		                           WHERE q.deal_id = p.deal_id AND q.source_id <> s.id AND mine.user_id = us.user_id
		                             AND q.seen_at >= ?))
		 FROM user_sources us JOIN sources s ON s.id = us.source_id
		 WHERE us.user_id = ? AND (? = 0 OR s.id = ?) ORDER BY s.id`, cutoff, cutoff, cutoff, userID, id, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []sourceDTO{}
	for rows.Next() {
		var s sourceDTO
		var fetched sql.NullString
		if err := rows.Scan(&s.ID, &s.Kind, &s.Name, &s.Handle, &s.Enabled, &fetched, &s.LastError,
			&s.Deals30d, &s.Exclusive30d); err != nil {
			return nil, err
		}
		if fetched.Valid {
			s.LastFetchAt = &fetched.String
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// one returns the source with the given id if userID follows it, or a 404.
func (h *Handler) one(ctx context.Context, userID, id int64) (sourceDTO, error) {
	list, err := h.load(ctx, userID, id)
	if err != nil {
		return sourceDTO{}, err
	}
	if len(list) == 0 {
		return sourceDTO{}, httpx.ErrNotFound
	}
	return list[0], nil
}

// list returns the sources the caller follows.
func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	sources, err := h.load(r.Context(), httpx.UserIDFrom(r.Context()), 0)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sources": sources})
	return nil
}

// badHandle is the 400 for a field "handle" that cannot be added, with msg as the reason.
func badHandle(msg string) *httpx.APIError {
	return &httpx.APIError{Status: http.StatusBadRequest, Code: "validation", Message: msg, Fields: map[string]string{"handle": msg}}
}

// parseChannel reads what the person typed in the add field and returns the channel handle, lowercased, or the 400
// that says why it is not a public Telegram channel. It accepts "@canal", "canal", "t.me/canal", "https://t.me/canal"
// and "https://t.me/s/canal" (and http, and a trailing slash); it never looks at anything but the text.
func parseChannel(input string) (string, *httpx.APIError) {
	trimmed := strings.TrimSpace(input)
	for _, c := range trimmed {
		if c > unicode.MaxASCII { // a handle is ASCII; ToLower would turn the Kelvin sign into a plain k
			return "", badHandle(handleMsg)
		}
	}
	s := strings.ToLower(trimmed)
	if strings.Contains(s, "wa.me") || strings.Contains(s, "whatsapp.com") {
		return "", badHandle(whatsappMsg)
	}
	rest := strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	handle := strings.TrimPrefix(rest, "@")
	if path, ok := strings.CutPrefix(rest, "t.me/"); ok {
		path = strings.TrimSuffix(path, "/")
		if strings.HasPrefix(path, "+") || path == "joinchat" || strings.HasPrefix(path, "joinchat/") {
			return "", badHandle(inviteMsg)
		}
		handle = strings.TrimPrefix(path, "s/")
	} else if rest != s || strings.ContainsAny(rest, "/.:?#") {
		return "", badHandle(handleMsg) // a scheme without t.me, or a path, or an address: any other site
	}
	if !src.ValidHandle(handle) || strings.HasSuffix(handle, "bot") {
		return "", badHandle(handleMsg)
	}
	return handle, nil
}

// create makes the caller follow a Telegram channel. A channel the app already has is followed as it is; a new one is
// read once from t.me, must show at least one post, and joins the catalog.
func (h *Handler) create(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Handle string `json:"handle"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	handle, perr := parseChannel(in.Handle)
	if perr != nil {
		return perr
	}
	ctx, userID := r.Context(), httpx.UserIDFrom(r.Context())
	if err := h.canFollow(ctx, h.DB, userID, handle); err != nil {
		return err
	}
	var known bool
	if err := h.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sources WHERE handle = ?)`, handle).Scan(&known); err != nil {
		return err
	}
	if !known {
		if !h.adds.Allow("add:user:" + strconv.FormatInt(userID, 10)) {
			return httpx.ErrRateLimited
		}
		cctx, cancel := context.WithTimeout(ctx, checkTimeout)
		defer cancel()
		if err := h.check(cctx, handle); err != nil {
			if ctx.Err() == nil {
				h.Log.WarnContext(ctx, "check telegram channel", "handle", handle, "err", err)
			}
			return badHandle(notFoundMsg)
		}
	}

	var id int64
	err := h.InTx(ctx, func(tx *sql.Tx) error {
		if err := h.canFollow(ctx, tx, userID, handle); err != nil { // again, now that no other request can interleave
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO sources (kind, name, handle, created_at) VALUES ('telegram', ?, ?, ?) ON CONFLICT (handle) DO NOTHING`,
			"@"+handle, handle, httpx.Stamp(h.Now())); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT id FROM sources WHERE handle = ?`, handle).Scan(&id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO user_sources (user_id, source_id) VALUES (?, ?)`, userID, id)
		return err
	})
	if err != nil {
		return err
	}
	h.afterFollow(ctx, userID, id)
	s, err := h.one(ctx, userID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, s)
	return nil
}

// canFollow returns the 409 that stops userID from following handle: they already do, they follow maxFollowed
// channels, or the handle is new and maxCatalog channels are followed by someone. A catalog row nobody follows does
// not count, so adding and unfollowing in a loop cannot fill the limit.
func (h *Handler) canFollow(ctx context.Context, q httpx.Querier, userID int64, handle string) error {
	var already bool
	var followed, catalog int
	var known bool
	if err := q.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM user_sources us JOIN sources s ON s.id = us.source_id WHERE us.user_id = ?1 AND s.handle = ?2),
		        (SELECT COUNT(*) FROM user_sources WHERE user_id = ?1),
		        (SELECT COUNT(DISTINCT source_id) FROM user_sources),
		        EXISTS (SELECT 1 FROM sources WHERE handle = ?2)`, userID, handle).Scan(&already, &followed, &catalog, &known); err != nil {
		return err
	}
	switch {
	case already:
		return httpx.ErrConflict(alreadyMsg)
	case followed >= maxFollowed:
		return httpx.ErrConflict(tooManyFollowedMsg)
	case !known && catalog >= maxCatalog:
		return httpx.ErrConflict(catalogFullMsg)
	}
	return nil
}

// rematchTimeout is how long the rematch after a follow or a switch-on may run.
const rematchTimeout = 2 * time.Minute

// afterFollow runs what a person who just followed or switched on source id needs: their topics are matched against
// the source's recent deals, and every open screen refreshes. The rematch runs on a context detached from the
// request, so a browser tab that closes does not drop it, and stops after rematchTimeout. A failed rematch is logged,
// since the change itself was saved and the next edit of a topic matches again.
func (h *Handler) afterFollow(ctx context.Context, userID, id int64) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rematchTimeout)
	defer cancel()
	if err := h.rematch.RematchSource(rctx, userID, id); err != nil {
		h.Log.WarnContext(rctx, "rematch topics for a followed source", "source", id, "err", err)
	}
	h.NotifyAll(ctx)
}

// update switches a source the caller follows on or off, for the caller only. Only a real change rematches or
// refreshes the screens.
func (h *Handler) update(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	if in.Enabled == nil {
		return httpx.ValidationError(map[string]string{"enabled": "Informe se a fonte fica ligada."})
	}
	userID := httpx.UserIDFrom(r.Context())
	var was bool
	if err := h.DB.QueryRowContext(r.Context(), `SELECT enabled FROM user_sources WHERE user_id = ? AND source_id = ?`,
		userID, id).Scan(&was); err != nil {
		return err // sql.ErrNoRows is the 404 of a source the caller does not follow
	}
	if was != *in.Enabled {
		if _, err := h.DB.ExecContext(r.Context(), `UPDATE user_sources SET enabled = ? WHERE user_id = ? AND source_id = ?`,
			*in.Enabled, userID, id); err != nil {
			return err
		}
		if *in.Enabled { // only a switch from off to on has deals to look at again
			h.afterFollow(r.Context(), userID, id)
		} else {
			h.NotifyAll(r.Context())
		}
	}
	s, err := h.one(r.Context(), userID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, s)
	return nil
}

// remove makes the caller stop following a source. The catalog row stays. Promobit can only be switched off.
func (h *Handler) remove(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	userID := httpx.UserIDFrom(r.Context())
	var kind string
	err = h.DB.QueryRowContext(r.Context(),
		`SELECT s.kind FROM user_sources us JOIN sources s ON s.id = us.source_id WHERE us.user_id = ? AND s.id = ?`,
		userID, id).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	if kind != "telegram" {
		return httpx.ErrConflict(cannotUnfollowMsg)
	}
	if _, err := h.DB.ExecContext(r.Context(), `DELETE FROM user_sources WHERE user_id = ? AND source_id = ?`, userID, id); err != nil {
		return err
	}
	h.NotifyAll(r.Context())
	httpx.NoContent(w)
	return nil
}
