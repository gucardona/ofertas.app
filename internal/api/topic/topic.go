// Package topic serves the topics: what the person wants to hear about, with their terms and price ceiling.
package topic

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"ofertas/internal/api/httpx"
)

const (
	// maxNameLen is the longest topic name, in characters.
	maxNameLen = 80
	// maxPathLen is the longest topic path, in characters.
	maxPathLen = 120
	// maxTermLen is the longest term, in characters.
	maxTermLen = 60
	// maxTerms is the most terms of one kind.
	maxTerms = 30
	// maxTopicsPerUser is the most topics one person may own, so a single account cannot use up the shared Claude
	// review budget with topic text.
	maxTopicsPerUser = 30
)

// Rematcher matches the recent deals against a topic after it was saved. *radar.Radar implements it.
type Rematcher interface {
	// Rematch matches the deals of the last days against topic topicID.
	Rematch(ctx context.Context, topicID int64) error
}

// Handler serves the topic routes.
type Handler struct {
	*httpx.Env
	rematch Rematcher
}

// New returns a Handler sharing env that asks rematch to match the recent deals after each save.
func New(env *httpx.Env, rematch Rematcher) *Handler { return &Handler{Env: env, rematch: rematch} }

// Routes registers the topic routes on mux; user wraps the handlers that need a signed-in user.
func (h *Handler) Routes(mux *http.ServeMux, user func(httpx.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/topics", user(h.list))
	mux.Handle("POST /api/topics", user(h.create))
	mux.Handle("PUT /api/topics/{id}", user(h.update))
	mux.Handle("DELETE /api/topics/{id}", user(h.remove))
}

// topicDTO is a topic as the web reads and writes it. MaxPriceCents and MinPriceCents are null when there is no ceiling or no floor.
type topicDTO struct {
	ID            int64    `json:"id"`
	Name          string   `json:"name"`
	Path          string   `json:"path"`
	MaxPriceCents *int64   `json:"max_price_cents"`
	MinPriceCents *int64   `json:"min_price_cents"`
	Urgent        bool     `json:"urgent"`
	Paused        bool     `json:"paused"`
	All           []string `json:"all"`
	Any           []string `json:"any"`
	None          []string `json:"none"`
}

// input is the body of a create or update. Every field replaces what was stored.
type input struct {
	Name          string   `json:"name"`
	Path          string   `json:"path"`
	MaxPriceCents *int64   `json:"max_price_cents"`
	MinPriceCents *int64   `json:"min_price_cents"`
	Urgent        bool     `json:"urgent"`
	Paused        bool     `json:"paused"`
	All           []string `json:"all"`
	Any           []string `json:"any"`
	None          []string `json:"none"`
}

// load returns the topics of the account userID ordered by name, or only the one with the given id when id is not
// zero.
func (h *Handler) load(ctx context.Context, userID, id int64) ([]topicDTO, error) {
	rows, err := h.DB.QueryContext(ctx,
		`SELECT id, name, path, max_price_cents, min_price_cents, urgent, paused FROM topics WHERE (? = 0 OR id = ?) AND user_id = ?
		 ORDER BY name COLLATE NOCASE, id`, id, id, userID)
	if err != nil {
		return nil, err
	}
	out := []topicDTO{}
	index := map[int64]int{}
	for rows.Next() {
		t := topicDTO{All: []string{}, Any: []string{}, None: []string{}}
		var ceiling, floor sql.NullInt64
		if err := rows.Scan(&t.ID, &t.Name, &t.Path, &ceiling, &floor, &t.Urgent, &t.Paused); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if ceiling.Valid {
			t.MaxPriceCents = &ceiling.Int64
		}
		if floor.Valid {
			t.MinPriceCents = &floor.Int64
		}
		index[t.ID] = len(out)
		out = append(out, t)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	terms, err := h.DB.QueryContext(ctx, `SELECT topic_id, kind, term FROM topic_terms
		 WHERE topic_id IN (SELECT id FROM topics WHERE user_id = ?) ORDER BY topic_id, kind, term`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = terms.Close() }()
	for terms.Next() {
		var tid int64
		var kind, term string
		if err := terms.Scan(&tid, &kind, &term); err != nil {
			return nil, err
		}
		i, ok := index[tid]
		if !ok {
			continue
		}
		switch kind {
		case "all":
			out[i].All = append(out[i].All, term)
		case "any":
			out[i].Any = append(out[i].Any, term)
		case "none":
			out[i].None = append(out[i].None, term)
		}
	}
	return out, terms.Err()
}

// list returns the caller's topics.
func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	topics, err := h.load(r.Context(), httpx.UserIDFrom(r.Context()), 0)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"topics": topics})
	return nil
}

// create saves a new topic owned by the caller and matches the recent deals against it.
func (h *Handler) create(w http.ResponseWriter, r *http.Request) error {
	in, err := readInput(w, r)
	if err != nil {
		return err
	}
	var id int64
	userID := httpx.UserIDFrom(r.Context())
	err = h.InTx(r.Context(), func(tx *sql.Tx) error {
		var owned int
		if err := tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM topics WHERE user_id = ?`, userID).Scan(&owned); err != nil {
			return err
		}
		if owned >= maxTopicsPerUser {
			return httpx.ErrConflict(fmt.Sprintf("Você já tem %d tópicos. Apague um para criar outro.", maxTopicsPerUser))
		}
		if err := tx.QueryRowContext(r.Context(),
			`INSERT INTO topics (name, path, max_price_cents, min_price_cents, urgent, paused, created_at, user_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			in.Name, in.Path, in.MaxPriceCents, in.MinPriceCents, in.Urgent, in.Paused, httpx.Stamp(h.Now()), userID).Scan(&id); err != nil {
			return err
		}
		return saveTerms(r.Context(), tx, id, in)
	})
	if err != nil {
		return err
	}
	return h.finish(w, r, id, http.StatusCreated)
}

// update replaces the fields of one of the caller's topics (another's id is 404) and terms, hands the verdicts Claude gave back to the rules, and matches the recent deals against it again.
func (h *Handler) update(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	in, err := readInput(w, r)
	if err != nil {
		return err
	}
	err = h.InTx(r.Context(), func(tx *sql.Tx) error {
		res, err := tx.ExecContext(r.Context(),
			`UPDATE topics SET name = ?, path = ?, max_price_cents = ?, min_price_cents = ?, urgent = ?, paused = ? WHERE id = ? AND user_id = ?`,
			in.Name, in.Path, in.MaxPriceCents, in.MinPriceCents, in.Urgent, in.Paused, id, httpx.UserIDFrom(r.Context()))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return httpx.ErrNotFound
		}
		// the rules changed, so what Claude or a person decided under the old ones no longer stands
		if _, err := tx.ExecContext(r.Context(),
			`UPDATE matches SET decided_by = 'rules', review_issued_at = NULL, manual_at = NULL WHERE topic_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(r.Context(), `DELETE FROM topic_terms WHERE topic_id = ?`, id); err != nil {
			return err
		}
		return saveTerms(r.Context(), tx, id, in)
	})
	if err != nil {
		return err
	}
	return h.finish(w, r, id, http.StatusOK)
}

// finish rematches topic id, tells the open tabs and writes the saved topic. Rematch is global, so the caller must
// have proved that it owns id first: create inserted it with the caller as owner, and update's UPDATE matched only
// a topic of the caller's. A failed rematch is logged and does not fail the save: the next fetch round still matches
// new deals.
func (h *Handler) finish(w http.ResponseWriter, r *http.Request, id int64, status int) error {
	userID := httpx.UserIDFrom(r.Context())
	if err := h.rematch.Rematch(r.Context(), id); err != nil {
		h.Log.ErrorContext(r.Context(), "rematch topic", "topic", id, "err", err)
	}
	topics, err := h.load(r.Context(), userID, id)
	if err != nil {
		return err
	}
	if len(topics) == 0 {
		return httpx.ErrNotFound
	}
	h.Mutated(r)
	httpx.WriteJSON(w, status, topics[0])
	return nil
}

// remove deletes one of the caller's topics with its terms and matches (another's id is 404).
func (h *Handler) remove(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	res, err := h.DB.ExecContext(r.Context(), `DELETE FROM topics WHERE id = ? AND user_id = ?`, id,
		httpx.UserIDFrom(r.Context()))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	h.Mutated(r)
	httpx.NoContent(w)
	return nil
}

// saveTerms stores the terms of in for topic id.
func saveTerms(ctx context.Context, tx *sql.Tx, id int64, in input) error {
	for kind, list := range map[string][]string{"all": in.All, "any": in.Any, "none": in.None} {
		for _, term := range list {
			if _, err := tx.ExecContext(ctx, `INSERT INTO topic_terms (topic_id, kind, term) VALUES (?, ?, ?)`,
				id, kind, term); err != nil {
				return err
			}
		}
	}
	return nil
}

// readInput decodes and cleans the body of a create or update, or returns the field errors.
func readInput(w http.ResponseWriter, r *http.Request) (input, error) {
	var in input
	if err := httpx.Decode(w, r, &in); err != nil {
		return in, err
	}
	fe := httpx.FieldErrors{}
	in.Name = strings.TrimSpace(in.Name)
	in.Path = strings.TrimSpace(in.Path)
	switch {
	case in.Name == "":
		fe.Add("name", "Dê um nome ao tópico.")
	case utf8.RuneCountInString(in.Name) > maxNameLen:
		fe.Add("name", "Use até 80 caracteres no nome.")
	}
	if utf8.RuneCountInString(in.Path) > maxPathLen {
		fe.Add("path", "Use até 120 caracteres no caminho.")
	}
	if in.MaxPriceCents != nil && *in.MaxPriceCents <= 0 {
		fe.Add("max_price_cents", "Use um preço maior que zero.")
	}
	switch {
	case in.MinPriceCents != nil && *in.MinPriceCents <= 0:
		fe.Add("min_price_cents", "Use um preço maior que zero.")
	case in.MinPriceCents != nil && in.MaxPriceCents != nil && *in.MaxPriceCents > 0 && *in.MinPriceCents > *in.MaxPriceCents:
		fe.Add("min_price_cents", "O preço mínimo não pode ser maior que o máximo.")
	}
	in.All = cleanTerms("all", in.All, fe)
	in.Any = cleanTerms("any", in.Any, fe)
	in.None = cleanTerms("none", in.None, fe)
	if len(in.All) == 0 && len(in.Any) == 0 {
		fe.Add("all", "Informe ao menos um termo em “Deve conter”.")
	}
	return in, fe.Err()
}

// cleanTerms trims the terms, drops the empty and repeated ones (ignoring case) and records an error under
// field when one is too long or there are too many.
func cleanTerms(field string, terms []string, fe httpx.FieldErrors) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range terms {
		t = strings.Join(strings.Fields(t), " ")
		key := strings.ToLower(t)
		if t == "" || seen[key] {
			continue
		}
		seen[key] = true
		if utf8.RuneCountInString(t) > maxTermLen {
			fe.Add(field, "Use até 60 caracteres em cada termo.")
			continue
		}
		out = append(out, t)
	}
	if len(out) > maxTerms {
		fe.Add(field, "Use até 30 termos.")
	}
	return out
}
