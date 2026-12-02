// Package people serves the list of people who have an account and lets the administrator remove one.
package people

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"ofertas/internal/api/httpx"
)

// Handler serves the people routes.
type Handler struct {
	*httpx.Env
}

// New returns a Handler sharing env.
func New(env *httpx.Env) *Handler { return &Handler{Env: env} }

// Routes registers the people routes on mux; user wraps the handlers that need a signed-in person. Both routes are
// for the administrator only.
func (h *Handler) Routes(mux *http.ServeMux, user func(httpx.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/users", user(h.adminOnly(h.list)))
	mux.Handle("DELETE /api/users/{id}", user(h.adminOnly(h.remove)))
}

// errSelf is the 409 for an administrator who tries to remove themselves.
var errSelf = httpx.ErrConflict("Você não pode remover a si mesmo.")

// errAdmin is the 409 for an attempt to remove an administrator.
var errAdmin = httpx.ErrConflict("Não dá para remover um administrador.")

// adminOnly runs next only for an administrator, read from the database on every request so that a change of role
// counts at once.
func (h *Handler) adminOnly(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var admin bool
		err := h.DB.QueryRowContext(r.Context(), `SELECT is_admin FROM users WHERE id = ?`,
			httpx.UserIDFrom(r.Context())).Scan(&admin)
		if err != nil {
			return err
		}
		if !admin {
			return httpx.ErrForbidden
		}
		return next(w, r)
	}
}

// personDTO is a person as the list shows them: nothing beyond who they are and when they joined.
type personDTO struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	IsAdmin   bool   `json:"is_admin"`
	CreatedAt string `json:"created_at"`
}

// list returns everyone with an account, the oldest first.
func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	rows, err := h.DB.QueryContext(r.Context(),
		`SELECT id, name, email, is_admin, created_at FROM users ORDER BY created_at, id`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	out := []personDTO{}
	for rows.Next() {
		var p personDTO
		if err := rows.Scan(&p.ID, &p.Name, &p.Email, &p.IsAdmin, &p.CreatedAt); err != nil {
			return err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"users": out})
	return nil
}

// remove deletes the person {id} and everything of theirs in one transaction: their topics (with the terms and
// matches that hang from them), sessions, followed sources and the invite code they signed up with. The shared
// catalog of sources stays. It refuses the caller and any administrator, then tells every open tab, the removed
// person's included, so they go back to the login.
func (h *Handler) remove(w http.ResponseWriter, r *http.Request) error {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return httpx.ErrNotFound
	}
	if id == httpx.UserIDFrom(r.Context()) {
		return errSelf
	}
	tx, err := h.DB.BeginTx(r.Context(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var admin bool
	if err := tx.QueryRowContext(r.Context(), `SELECT is_admin FROM users WHERE id = ?`, id).Scan(&admin); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return httpx.ErrNotFound
		}
		return err
	}
	if admin {
		return errAdmin
	}
	// topic_terms and matches go with their topic through ON DELETE CASCADE; the rest is deleted by name, so
	// the removal does not depend on the order or on the rules of a foreign key.
	for _, q := range []string{
		`DELETE FROM topics WHERE user_id = ?`,
		`DELETE FROM sessions WHERE user_id = ?`,
		`DELETE FROM user_sources WHERE user_id = ?`,
		`DELETE FROM invite_codes WHERE used_by = ?`,
		`DELETE FROM users WHERE id = ?`,
	} {
		if _, err := tx.ExecContext(r.Context(), q, id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	h.NotifyAll(r.Context())
	h.NotifyUsers(id) // the removed person's open tabs reload and meet the login
	w.WriteHeader(http.StatusNoContent)
	return nil
}
