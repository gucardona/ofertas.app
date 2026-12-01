// Package source serves the list of deal sources: turning them on and off, adding Telegram channels and
// removing them.
package source

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"ofertas/internal/api/httpx"
	src "ofertas/internal/source"
)

const (
	// statsWindow is how far back the per-source counts look.
	statsWindow = 30 * 24 * time.Hour
	// checkTimeout is how long the one-time check of a new channel may take.
	checkTimeout = 20 * time.Second
	// notFoundMsg is the message for a channel whose public preview cannot be read.
	notFoundMsg = "Canal não encontrado ou sem prévia pública."
)

// ErrNoPreview is what a Checker returns for a channel that does not exist or has no public preview.
var ErrNoPreview = errors.New("source: channel has no public preview")

// Checker verifies, once, that a Telegram channel can be read before it is added. Tests replace it so they do
// not reach the network.
type Checker func(ctx context.Context, handle string) error

// CheckTelegram is the Checker used in production: it fetches the public preview of the channel and requires at
// least one post with text.
func CheckTelegram(ctx context.Context, handle string) error {
	t := &src.Telegram{Handle: handle, BaseURL: "https://t.me"}
	posts, err := t.Fetch(ctx, "")
	if err != nil {
		return errors.Join(ErrNoPreview, err)
	}
	if len(posts) == 0 {
		return ErrNoPreview
	}
	return nil
}

// Handler serves the source routes.
type Handler struct {
	*httpx.Env
	check Checker
}

// New returns a Handler sharing env that verifies new channels with check.
func New(env *httpx.Env, check Checker) *Handler { return &Handler{Env: env, check: check} }

// Routes registers the source routes on mux; user wraps the handlers that need a signed-in user.
func (h *Handler) Routes(mux *http.ServeMux, user func(httpx.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/sources", user(h.list))
	mux.Handle("POST /api/sources", user(h.adminOnly(h.create)))
	mux.Handle("PUT /api/sources/{id}", user(h.adminOnly(h.update)))
	mux.Handle("DELETE /api/sources/{id}", user(h.adminOnly(h.remove)))
}

// errAdminOnly is the 403 for a person who is not the administrator trying to change the sources.
var errAdminOnly = &httpx.APIError{Status: http.StatusForbidden, Code: "forbidden",
	Message: "Só o administrador gerencia as fontes por enquanto."}

// adminOnly runs next only for the administrator, read from the database on every request. The sources are shared
// by everyone, so until each person has their own, only the administrator may change them.
func (h *Handler) adminOnly(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var admin bool
		err := h.DB.QueryRowContext(r.Context(), `SELECT is_admin FROM users WHERE id = ?`,
			httpx.UserIDFrom(r.Context())).Scan(&admin)
		if err != nil {
			return err
		}
		if !admin {
			return errAdminOnly
		}
		return next(w, r)
	}
}

// sourceDTO is a source with how it is doing and what it brought in the last 30 days.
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

// load returns the sources in creation order, or only the one with the given id when id is not zero.
// exclusive_30d counts the deals no other source posted in the window.
func (h *Handler) load(ctx context.Context, id int64) ([]sourceDTO, error) {
	cutoff := httpx.Stamp(h.Now().Add(-statsWindow))
	rows, err := h.DB.QueryContext(ctx,
		`SELECT s.id, s.kind, s.name, s.handle, s.enabled, s.last_fetch_at, s.last_error,
		        (SELECT COUNT(DISTINCT p.deal_id) FROM deal_posts p WHERE p.source_id = s.id AND p.seen_at >= ?),
		        (SELECT COUNT(DISTINCT p.deal_id) FROM deal_posts p WHERE p.source_id = s.id AND p.seen_at >= ?
		           AND NOT EXISTS (SELECT 1 FROM deal_posts q WHERE q.deal_id = p.deal_id AND q.source_id <> s.id
		                           AND q.seen_at >= ?))
		 FROM sources s WHERE ? = 0 OR s.id = ? ORDER BY s.id`, cutoff, cutoff, cutoff, id, id)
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

// one returns the source with the given id, or a 404.
func (h *Handler) one(ctx context.Context, id int64) (sourceDTO, error) {
	list, err := h.load(ctx, id)
	if err != nil {
		return sourceDTO{}, err
	}
	if len(list) == 0 {
		return sourceDTO{}, httpx.ErrNotFound
	}
	return list[0], nil
}

// list returns every source.
func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	sources, err := h.load(r.Context(), 0)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sources": sources})
	return nil
}

// invalidHandle is the field error for a handle that cannot be a channel.
var invalidHandle = httpx.ValidationError(map[string]string{"handle": "Use só letras, números e _ (de 5 a 32 caracteres)."})

// cleanHandle removes the spaces, a leading "@" and a t.me link prefix from what the person typed, and
// lowercases it: Telegram handles ignore case.
func cleanHandle(s string) string {
	s = strings.TrimSpace(s)
	for _, p := range []string{"https://", "http://"} {
		s = strings.TrimPrefix(s, p)
	}
	s = strings.TrimPrefix(s, "t.me/")
	s = strings.TrimPrefix(s, "@")
	return strings.ToLower(s)
}

// create adds a Telegram channel after checking its public preview once.
func (h *Handler) create(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Handle string `json:"handle"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	handle := cleanHandle(in.Handle)
	if !src.ValidHandle(handle) {
		return invalidHandle
	}
	var exists bool
	if err := h.DB.QueryRowContext(r.Context(), `SELECT EXISTS (SELECT 1 FROM sources WHERE handle = ?)`, handle).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return httpx.ErrConflict("Esse canal já está na lista.")
	}

	ctx, cancel := context.WithTimeout(r.Context(), checkTimeout)
	defer cancel()
	if err := h.check(ctx, handle); err != nil {
		if r.Context().Err() == nil {
			h.Log.WarnContext(r.Context(), "check telegram channel", "handle", handle, "err", err)
		}
		return &httpx.APIError{Status: http.StatusBadRequest, Code: "validation", Message: notFoundMsg,
			Fields: map[string]string{"handle": notFoundMsg}}
	}

	var id int64
	if err := h.DB.QueryRowContext(r.Context(),
		`INSERT INTO sources (kind, name, handle, created_at) VALUES ('telegram', ?, ?, ?) RETURNING id`,
		"@"+handle, handle, httpx.Stamp(h.Now())).Scan(&id); err != nil {
		if httpx.IsUnique(err) {
			return httpx.ErrConflict("Esse canal já está na lista.")
		}
		return err
	}
	s, err := h.one(r.Context(), id)
	if err != nil {
		return err
	}
	h.Mutated(r)
	httpx.WriteJSON(w, http.StatusCreated, s)
	return nil
}

// update turns a source on or off.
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
	res, err := h.DB.ExecContext(r.Context(), `UPDATE sources SET enabled = ? WHERE id = ?`, *in.Enabled, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	s, err := h.one(r.Context(), id)
	if err != nil {
		return err
	}
	h.Mutated(r)
	httpx.WriteJSON(w, http.StatusOK, s)
	return nil
}

// remove deletes a Telegram source. Promobit can only be turned off.
func (h *Handler) remove(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	var kind string
	if err := h.DB.QueryRowContext(r.Context(), `SELECT kind FROM sources WHERE id = ?`, id).Scan(&kind); err != nil {
		return err
	}
	if kind != "telegram" {
		return httpx.ErrConflict("Esta fonte não pode ser excluída, só desligada.")
	}
	if _, err := h.DB.ExecContext(r.Context(), `DELETE FROM sources WHERE id = ?`, id); err != nil {
		return err
	}
	h.Mutated(r)
	httpx.NoContent(w)
	return nil
}
