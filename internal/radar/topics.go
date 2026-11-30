package radar

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"ofertas/internal/match"
)

// rematchWindow is how far back Rematch looks for deals.
const rematchWindow = 7 * 24 * time.Hour

// ErrNoTopic is returned by Rematch when the topic does not exist.
var ErrNoTopic = errors.New("radar: topic not found")

// topic is a topic with the rules the matcher needs.
type topic struct {
	id     int64
	name   string
	urgent bool
	paused bool
	rules  match.Topic
}

// loadTopics returns every topic with its terms, or only the topic with the given id when id is not zero.
func (r *Radar) loadTopics(ctx context.Context, id int64) ([]topic, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, name, urgent, paused, COALESCE(max_price_cents, 0) FROM topics WHERE ? = 0 OR id = ? ORDER BY id`, id, id)
	if err != nil {
		return nil, fmt.Errorf("radar: load topics: %w", err)
	}
	var out []topic
	byID := map[int64]int{}
	for rows.Next() {
		var t topic
		if err := rows.Scan(&t.id, &t.name, &t.urgent, &t.paused, &t.rules.MaxPrice); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("radar: scan topic: %w", err)
		}
		byID[t.id] = len(out)
		out = append(out, t)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("radar: load topics: %w", err)
	}

	terms, err := r.DB.QueryContext(ctx, `SELECT topic_id, kind, term FROM topic_terms ORDER BY topic_id, kind, term`)
	if err != nil {
		return nil, fmt.Errorf("radar: load terms: %w", err)
	}
	defer func() { _ = terms.Close() }()
	for terms.Next() {
		var tid int64
		var kind, term string
		if err := terms.Scan(&tid, &kind, &term); err != nil {
			return nil, fmt.Errorf("radar: scan term: %w", err)
		}
		i, ok := byID[tid]
		if !ok {
			continue
		}
		switch kind {
		case "all":
			out[i].rules.All = append(out[i].rules.All, term)
		case "any":
			out[i].rules.Any = append(out[i].rules.Any, term)
		case "none":
			out[i].rules.None = append(out[i].rules.None, term)
		}
	}
	if err := terms.Err(); err != nil {
		return nil, fmt.Errorf("radar: load terms: %w", err)
	}
	return out, nil
}

// execer is what upsertMatch needs from a transaction or a connection.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// upsertMatch records the rules verdict v of topic topicID about a deal. A verdict decided by Claude is never
// changed, and neither is a manual one (manual_at). A "no" is only written over an existing row: a pair with no row and a "no" needs none. A pair that
// was already notified stays notified.
func upsertMatch(ctx context.Context, q execer, dealID, topicID int64, v match.Verdict, now string) error {
	if v == match.No {
		if _, err := q.ExecContext(ctx,
			`UPDATE matches SET verdict = 'no'
			 WHERE deal_id = ? AND topic_id = ? AND decided_by = 'rules' AND manual_at IS NULL AND verdict <> 'no'`,
			dealID, topicID); err != nil {
			return fmt.Errorf("radar: update match: %w", err)
		}
		return nil
	}
	if _, err := q.ExecContext(ctx,
		`INSERT INTO matches (deal_id, topic_id, verdict, decided_by, created_at)
		 VALUES (?, ?, ?, 'rules', ?)
		 ON CONFLICT (deal_id, topic_id) DO UPDATE SET verdict = excluded.verdict
		 WHERE matches.decided_by = 'rules' AND matches.manual_at IS NULL AND matches.verdict <> excluded.verdict`,
		dealID, topicID, string(v), now); err != nil {
		return fmt.Errorf("radar: upsert match: %w", err)
	}
	return nil
}

// Rematch matches the deals first seen in the last 7 days against one topic, after it was created or edited, and
// then pushes what is pending, as a fetch round does: for an urgent topic, the "yes" matches of deals first seen in
// the last 24 hours that were not pushed before. Every new "yes" also goes to the next digest. A paused topic is
// left alone. A failed push is logged, not returned, and the next round retries it. It returns ErrNoTopic when the
// topic does not exist.
func (r *Radar) Rematch(ctx context.Context, topicID int64) error {
	topics, err := r.loadTopics(ctx, topicID)
	if err != nil {
		return err
	}
	if len(topics) == 0 {
		return ErrNoTopic
	}
	t := topics[0]
	if t.paused {
		return nil
	}

	now := r.now().UTC()
	type deal struct {
		id    int64
		title string
		price int64
	}
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, title, COALESCE(price_cents, 0) FROM deals WHERE first_seen_at >= ?`,
		now.Add(-rematchWindow).Format(timeLayout))
	if err != nil {
		return fmt.Errorf("radar: load deals: %w", err)
	}
	var deals []deal
	for rows.Next() {
		var d deal
		if err := rows.Scan(&d.id, &d.title, &d.price); err != nil {
			_ = rows.Close()
			return fmt.Errorf("radar: scan deal: %w", err)
		}
		deals = append(deals, d)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("radar: load deals: %w", err)
	}

	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("radar: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stamp := now.Format(timeLayout)
	for _, d := range deals {
		if err := upsertMatch(ctx, tx, d.id, t.id, match.Match(t.rules, d.title, d.price), stamp); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("radar: commit: %w", err)
	}
	if err := r.NotifyPending(ctx); err != nil && ctx.Err() == nil {
		r.Log.Error("push after rematch", "err", err)
	}
	return nil
}
