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
	owner  int64 // the account that owns it; 0 when it has none, and a topic with no owner matches nothing
	name   string
	urgent bool
	paused bool
	rules  match.Topic
}

// loadTopics returns every topic with its terms, or only the topic with the given id when id is not zero.
func (r *Radar) loadTopics(ctx context.Context, id int64) ([]topic, error) {
	return r.loadTopicsOf(ctx, id, 0)
}

// loadTopicsOf is loadTopics for the topics of one account when owner is not zero. It reads only their rows, so a
// person's change never loads everyone else's topics.
func (r *Radar) loadTopicsOf(ctx context.Context, id, owner int64) ([]topic, error) {
	const scope = `(? = 0 OR id = ?) AND (? = 0 OR user_id = ?)`
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, COALESCE(user_id, 0), name, urgent, paused, COALESCE(max_price_cents, 0), COALESCE(min_price_cents, 0) FROM topics WHERE `+scope+` ORDER BY id`,
		id, id, owner, owner)
	if err != nil {
		return nil, fmt.Errorf("radar: load topics: %w", err)
	}
	var out []topic
	byID := map[int64]int{}
	for rows.Next() {
		var t topic
		if err := rows.Scan(&t.id, &t.owner, &t.name, &t.urgent, &t.paused, &t.rules.MaxPrice, &t.rules.MinPrice); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("radar: scan topic: %w", err)
		}
		byID[t.id] = len(out)
		out = append(out, t)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("radar: load topics: %w", err)
	}

	terms, err := r.DB.QueryContext(ctx,
		`SELECT topic_id, kind, term FROM topic_terms WHERE topic_id IN (SELECT id FROM topics WHERE `+scope+`)
		 ORDER BY topic_id, kind, term`, id, id, owner, owner)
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

// dealRow is a deal as the matcher reads it.
type dealRow struct {
	id    int64
	title string
	price int64
}

const (
	// dealsOfFollowedSources selects the deals first seen since the first argument that a source the person in the
	// second argument follows with the switch on has posted.
	dealsOfFollowedSources = `SELECT id, title, COALESCE(price_cents, 0) FROM deals WHERE first_seen_at >= ?
		AND EXISTS (SELECT 1 FROM deal_posts p JOIN user_sources us ON us.source_id = p.source_id
		            WHERE p.deal_id = deals.id AND us.user_id = ? AND us.enabled = 1)`
	// dealsOfSource selects the deals first seen since the first argument that the source in the second argument has
	// posted, if the person in the third argument follows it with the switch on.
	dealsOfSource = `SELECT id, title, COALESCE(price_cents, 0) FROM deals WHERE first_seen_at >= ?
		AND EXISTS (SELECT 1 FROM deal_posts p JOIN user_sources us ON us.source_id = p.source_id
		            WHERE p.deal_id = deals.id AND p.source_id = ? AND us.user_id = ? AND us.enabled = 1)`
)

// loadDeals runs one of the two deal queries above for the last 7 days, with args after the date.
func (r *Radar) loadDeals(ctx context.Context, query string, now time.Time, args ...any) ([]dealRow, error) {
	rows, err := r.DB.QueryContext(ctx, query, append([]any{now.Add(-rematchWindow).Format(timeLayout)}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("radar: load deals: %w", err)
	}
	var deals []dealRow
	for rows.Next() {
		var d dealRow
		if err := rows.Scan(&d.id, &d.title, &d.price); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("radar: scan deal: %w", err)
		}
		deals = append(deals, d)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("radar: load deals: %w", err)
	}
	return deals, nil
}

// matchDeals records the rules verdict of each topic about each deal in one transaction, then pushes what is
// pending, as a fetch round does. A failed push is logged, not returned, and the next round retries it.
func (r *Radar) matchDeals(ctx context.Context, now time.Time, topics []topic, deals []dealRow) error {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("radar: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stamp := now.Format(timeLayout)
	for _, t := range topics {
		for _, d := range deals {
			if err := upsertMatch(ctx, tx, d.id, t.id, match.Match(t.rules, d.title, d.price), stamp); err != nil {
				return err
			}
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

// Rematch matches the deals first seen in the last 7 days against one topic, after it was created or edited, and
// then pushes what is pending, as a fetch round does: for an urgent topic, the "yes" matches of deals first seen in
// the last 24 hours that were not pushed before. Every new "yes" also goes to the next digest. Only deals that a
// source its owner follows with the switch on has posted are considered. A paused topic is left alone. A failed
// push is logged, not returned, and the next round retries it. It returns ErrNoTopic when the topic does not exist.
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
	deals, err := r.loadDeals(ctx, dealsOfFollowedSources, now, t.owner)
	if err != nil {
		return err
	}
	return r.matchDeals(ctx, now, topics, deals)
}

// RematchSource matches the recent deals that a source has posted against the topics of one person, who has just
// started following it or switched it on, and pushes what is pending with the usual rules. Paused topics are left
// alone, and so is a person who does not follow the source with the switch on.
func (r *Radar) RematchSource(ctx context.Context, userID, sourceID int64) error {
	if userID <= 0 {
		return nil // owner 0 would mean every account
	}
	all, err := r.loadTopicsOf(ctx, 0, userID)
	if err != nil {
		return err
	}
	var topics []topic
	for _, t := range all {
		if !t.paused {
			topics = append(topics, t)
		}
	}
	if len(topics) == 0 {
		return nil
	}
	now := r.now().UTC()
	deals, err := r.loadDeals(ctx, dealsOfSource, now, sourceID, userID)
	if err != nil {
		return err
	}
	return r.matchDeals(ctx, now, topics, deals)
}
