package radar

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ofertas/internal/notify"
)

const (
	// pushWindow is how old a deal may be and still get a push, so enabling pushes or recovering from an outage
	// does not flood the phone with stale deals.
	pushWindow = 24 * time.Hour
	// pushBatch is the most pushes sent by one NotifyPending call.
	pushBatch = 20
	// pushPerOwner is the most pushes one owner gets in one NotifyPending call, so an owner whose pushes keep
	// failing cannot fill the batch and hold back everyone else.
	pushPerOwner = 5
	// digestWindow is how old a deal may be and still go into the digest.
	digestWindow = 7 * 24 * time.Hour
	// digestRetry is how long DigestLoop waits, for a user, after a failed send.
	digestRetry = 15 * time.Minute
)

// NotifyPending pushes every "yes" match of an urgent, active topic that was not notified yet and whose deal was
// first seen in the last 24 hours, to the push topic of the account that owns the topic, then marks it notified.
// Hidden matches are skipped. One call sends at most pushBatch pushes, and at most pushPerOwner to one owner.
// A topic with no owner, or an owner with no push topic, gets no push and its matches stay unnotified, so they go to the digest. A failed push leaves the match unmarked, so the next call tries
// again, and skips the rest of that owner's rows in the batch; the other owners go on. Without a Pusher it does
// nothing. Calls are serialized, so two callers never push the same match. The API calls it when Claude turns a
// "maybe" into a "yes".
func (r *Radar) NotifyPending(ctx context.Context) error {
	if r.Ntfy == nil {
		return nil
	}
	r.pushMu.Lock()
	defer r.pushMu.Unlock()
	now := r.now().UTC()
	rows, err := r.DB.QueryContext(ctx,
		`SELECT deal_id, topic_id, user_id, push_topic, title, store, url, price_cents, old_price_cents, coupon, name,
		        max_price_cents
		 FROM (
		   SELECT m.deal_id, m.topic_id, t.user_id, u.push_topic, d.title, d.store, d.url,
		          COALESCE(d.price_cents, 0) AS price_cents, COALESCE(d.old_price_cents, 0) AS old_price_cents,
		          COALESCE(d.coupon, '') AS coupon, t.name, COALESCE(t.max_price_cents, 0) AS max_price_cents,
		          d.first_seen_at,
		          ROW_NUMBER() OVER (PARTITION BY t.user_id ORDER BY d.first_seen_at, d.id, t.id) AS owner_row
		   FROM matches m
		   JOIN deals d ON d.id = m.deal_id
		   JOIN topics t ON t.id = m.topic_id
		   JOIN users u ON u.id = t.user_id
		   WHERE m.verdict = 'yes' AND m.notified_at IS NULL AND m.hidden_at IS NULL
		     AND t.urgent = 1 AND t.paused = 0 AND d.first_seen_at >= ?
		     AND d.ended_at IS NULL AND u.push_topic IS NOT NULL AND u.push_topic <> '')
		 WHERE owner_row <= ?
		 ORDER BY first_seen_at, deal_id, topic_id LIMIT ?`,
		now.Add(-pushWindow).Format(timeLayout), pushPerOwner, pushBatch)
	if err != nil {
		return fmt.Errorf("radar: load pending pushes: %w", err)
	}
	type pending struct {
		dealID, topicID, owner int64
		pushTopic              string
		deal                   notify.Deal
		topic                  notify.Topic
	}
	var list []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.dealID, &p.topicID, &p.owner, &p.pushTopic, &p.deal.Title, &p.deal.Store, &p.deal.URL,
			&p.deal.PriceCents, &p.deal.OldPriceCents, &p.deal.Coupon, &p.topic.Name, &p.topic.MaxPriceCents); err != nil {
			_ = rows.Close()
			return fmt.Errorf("radar: scan pending push: %w", err)
		}
		list = append(list, p)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("radar: load pending pushes: %w", err)
	}

	var errs []error
	failed := map[int64]bool{}
	for _, p := range list {
		if failed[p.owner] {
			continue
		}
		if err := r.Ntfy.Send(ctx, p.pushTopic, notify.PushFor(p.deal, p.topic, appURL(r.Cfg.PublicURL, p.topicID))); err != nil {
			failed[p.owner] = true
			errs = append(errs, fmt.Errorf("radar: send push for user %d: %w", p.owner, redact(err, p.pushTopic)))
			continue
		}
		if _, err := r.DB.ExecContext(ctx,
			`UPDATE matches SET notified_at = ? WHERE deal_id = ? AND topic_id = ? AND notified_at IS NULL`,
			now.Format(timeLayout), p.dealID, p.topicID); err != nil {
			return fmt.Errorf("radar: mark pushed: %w", err)
		}
	}
	return errors.Join(errs...)
}

// redactedError is an error whose text has a secret blanked out, for errors that end up in a log.
type redactedError struct {
	msg string
	err error
}

// Error returns the message with the secret removed.
func (e redactedError) Error() string { return e.msg }

// Unwrap returns the original error, so errors.Is and errors.As still work.
func (e redactedError) Unwrap() error { return e.err }

// redact returns err with every occurrence of secret in its text replaced, so a push topic or an address that a
// remote server echoed back never reaches a log.
func redact(err error, secret string) error {
	if err == nil || secret == "" || !strings.Contains(err.Error(), secret) {
		return err
	}
	return redactedError{msg: strings.ReplaceAll(err.Error(), secret, "[hidden]"), err: err}
}

// DigestLoop checks once a minute whether a daily digest is due and sends it, until ctx is cancelled. After a
// failed send it waits 15 minutes before trying that user again; the other users are not held back.
func (r *Radar) DigestLoop(ctx context.Context) {
	retryAt := map[int64]time.Time{}
	for {
		failed, err := r.digestRound(ctx, retryAt)
		if err != nil && ctx.Err() == nil {
			r.Log.Error("digest", "err", err)
		}
		for _, id := range failed {
			retryAt[id] = r.now().Add(digestRetry)
		}
		select {
		case <-ctx.Done():
			return
		case <-r.after(time.Minute):
		}
	}
}

// digestOnce runs one digest round with no retry waits.
func (r *Radar) digestOnce(ctx context.Context) error {
	_, err := r.digestRound(ctx, nil)
	return err
}

// digestUser is a user with the digest switched on.
type digestUser struct {
	id         int64
	email      string
	to         string
	hour       int
	lastSent   string
	recipients string
}

// digestRound sends the digest to every user whose digest is on, whose hour has come in the configured location,
// who did not get one today and who is not waiting in retryAt. It drops the waits of users it did not load. It returns the users whose send failed, and the
// failures joined. One user's failure never stops the others.
func (r *Radar) digestRound(ctx context.Context, retryAt map[int64]time.Time) ([]int64, error) {
	if r.Mailer == nil {
		return nil, nil
	}
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, email, digest_to, digest_hour, digest_last_sent FROM users WHERE digest_enabled = 1 ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("radar: load digest users: %w", err)
	}
	var users []digestUser
	for rows.Next() {
		var u digestUser
		if err := rows.Scan(&u.id, &u.email, &u.to, &u.hour, &u.lastSent); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("radar: scan digest user: %w", err)
		}
		u.recipients = u.to
		if u.recipients == "" {
			u.recipients = u.email
		}
		users = append(users, u)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("radar: load digest users: %w", err)
	}

	// a wait for someone who is not loaded (removed, or the digest off) is forgotten, so an id that SQLite reuses
	// for a new account starts with no wait
	loaded := make(map[int64]bool, len(users))
	for _, u := range users {
		loaded[u.id] = true
	}
	for id := range retryAt {
		if !loaded[id] {
			delete(retryAt, id)
		}
	}

	loc := r.Cfg.Location
	if loc == nil {
		loc = time.UTC
	}
	now := r.now().UTC()
	local := now.In(loc)
	var failed []int64
	var errs []error
	for _, u := range users {
		if retry, ok := retryAt[u.id]; ok && now.Before(retry) {
			continue
		}
		if err := r.digestUser(ctx, u, now, local); err != nil {
			if ctx.Err() != nil {
				return failed, ctx.Err()
			}
			failed = append(failed, u.id)
			errs = append(errs, fmt.Errorf("radar: digest of user %d: %w", u.id, redact(err, u.recipients)))
		}
	}
	return failed, errors.Join(errs...)
}

// digestUser sends u's digest when their local hour has come, none went out today and there is something to send.
// It marks the included matches and the day only after the mail was accepted.
func (r *Radar) digestUser(ctx context.Context, u digestUser, now, local time.Time) error {
	if local.Hour() < u.hour {
		return nil
	}
	today := local.Format("2006-01-02")
	if u.lastSent == today {
		return nil
	}
	data, keys, err := r.digestData(ctx, u.id, now)
	if err != nil {
		return err
	}
	subject, htmlBody, textBody, err := notify.Render(data)
	if errors.Is(err, notify.ErrNoDeals) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("render digest: %w", err)
	}
	if err := r.Mailer.Send(u.recipients, subject, htmlBody, textBody); err != nil {
		return fmt.Errorf("send digest: %w", err)
	}

	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stamp := now.Format(timeLayout)
	for _, k := range keys {
		if _, err := tx.ExecContext(ctx, `UPDATE matches SET digest_at = ? WHERE deal_id = ? AND topic_id = ?`,
			stamp, k[0], k[1]); err != nil {
			return fmt.Errorf("mark digested: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET digest_last_sent = ? WHERE id = ?`, today, u.id); err != nil {
		return fmt.Errorf("save digest_last_sent: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// digestData collects the user's "yes" matches not yet in a digest, grouped by topic, and the (deal, topic) pairs
// they came from. A deal names the first source the user follows that posted it (switched on or off), and no source
// when none of the sources they follow did, so a digest never shows another person's channel.
func (r *Radar) digestData(ctx context.Context, userID int64, now time.Time) (notify.DigestData, [][2]int64, error) {
	var data notify.DigestData
	if r.Cfg.PublicURL != "" {
		data.SettingsURL = r.Cfg.PublicURL + "/ajustes"
	}
	rows, err := r.DB.QueryContext(ctx,
		`SELECT m.deal_id, m.topic_id, t.name, d.title, d.store, d.url, COALESCE(d.price_cents, 0),
		        COALESCE(d.old_price_cents, 0), COALESCE(d.coupon, ''), COALESCE(d.image_url, ''),
		        COALESCE((SELECT s.name FROM deal_posts p JOIN sources s ON s.id = p.source_id
		                  JOIN user_sources us ON us.source_id = p.source_id AND us.user_id = ?
		                  WHERE p.deal_id = d.id ORDER BY p.id LIMIT 1), '')
		 FROM matches m
		 JOIN deals d ON d.id = m.deal_id
		 JOIN topics t ON t.id = m.topic_id
		 WHERE m.verdict = 'yes' AND m.digest_at IS NULL AND m.hidden_at IS NULL
		   AND t.user_id = ? AND t.paused = 0 AND d.first_seen_at >= ?
		   AND d.ended_at IS NULL
		 ORDER BY t.name, t.id, d.first_seen_at DESC, d.id DESC`,
		userID, userID, now.Add(-digestWindow).Format(timeLayout))
	if err != nil {
		return data, nil, fmt.Errorf("load digest: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var keys [][2]int64
	var lastTopic int64
	for rows.Next() {
		var dealID, topicID int64
		var name string
		var d notify.Deal
		if err := rows.Scan(&dealID, &topicID, &name, &d.Title, &d.Store, &d.URL, &d.PriceCents,
			&d.OldPriceCents, &d.Coupon, &d.ImageURL, &d.Source); err != nil {
			return data, nil, fmt.Errorf("scan digest: %w", err)
		}
		if len(data.Topics) == 0 || topicID != lastTopic {
			data.Topics = append(data.Topics, notify.DigestTopic{Name: name})
			lastTopic = topicID
		}
		section := &data.Topics[len(data.Topics)-1]
		section.Deals = append(section.Deals, d)
		keys = append(keys, [2]int64{dealID, topicID})
	}
	if err := rows.Err(); err != nil {
		return data, nil, fmt.Errorf("load digest: %w", err)
	}
	return data, keys, nil
}

// appURL returns the link of the "Abrir no app" button: the Ofertas screen filtered to one topic. It is empty
// when the public URL is not set.
func appURL(publicURL string, topicID int64) string {
	if publicURL == "" {
		return ""
	}
	return publicURL + "/?t=" + strconv.FormatInt(topicID, 10)
}

// ErrNoMailer is returned by SendTestDigest when the digest is not configured on this server.
var ErrNoMailer = errors.New("radar: the digest is not configured")

// testDigestLimit is how many deals the test digest holds at most.
const testDigestLimit = 5

// SendTestDigest sends the digest e-mail now to the account userID, so the person can see it and check the sender
// setup. It holds the latest confirmed deals of that account's topics that are not hidden or ended, whether or not
// they went out before, or one sample deal when there are none. The subject starts with "[Teste]". It changes
// nothing: no deal is marked as sent and the day's digest is not used up.
func (r *Radar) SendTestDigest(ctx context.Context, userID int64) error {
	if r.Mailer == nil {
		return ErrNoMailer
	}
	var email, to string
	if err := r.DB.QueryRowContext(ctx, `SELECT email, digest_to FROM users WHERE id = ?`, userID).Scan(&email, &to); err != nil {
		return fmt.Errorf("radar: load the test digest recipient: %w", err)
	}
	if to == "" {
		to = email
	}
	data := notify.DigestData{}
	if r.Cfg.PublicURL != "" {
		data.SettingsURL = r.Cfg.PublicURL + "/ajustes"
	}
	rows, err := r.DB.QueryContext(ctx,
		`SELECT t.name, d.title, d.store, d.url, COALESCE(d.price_cents, 0), COALESCE(d.old_price_cents, 0),
		        COALESCE(d.coupon, ''), COALESCE(d.image_url, ''),
		        COALESCE((SELECT s.name FROM deal_posts p JOIN sources s ON s.id = p.source_id
		                  JOIN user_sources us ON us.source_id = p.source_id AND us.user_id = ?
		                  WHERE p.deal_id = d.id ORDER BY p.id LIMIT 1), '')
		 FROM matches m
		 JOIN deals d ON d.id = m.deal_id
		 JOIN topics t ON t.id = m.topic_id
		 WHERE m.verdict = 'yes' AND m.hidden_at IS NULL AND t.user_id = ? AND t.paused = 0 AND d.ended_at IS NULL
		 ORDER BY d.first_seen_at DESC, d.id DESC LIMIT ?`, userID, userID, testDigestLimit)
	if err != nil {
		return fmt.Errorf("radar: load test digest: %w", err)
	}
	defer func() { _ = rows.Close() }()
	byTopic := map[string]int{}
	for rows.Next() {
		var topic string
		var d notify.Deal
		if err := rows.Scan(&topic, &d.Title, &d.Store, &d.URL, &d.PriceCents, &d.OldPriceCents, &d.Coupon, &d.ImageURL, &d.Source); err != nil {
			return fmt.Errorf("radar: scan test digest: %w", err)
		}
		i, ok := byTopic[topic]
		if !ok {
			i = len(data.Topics)
			byTopic[topic] = i
			data.Topics = append(data.Topics, notify.DigestTopic{Name: topic})
		}
		data.Topics[i].Deals = append(data.Topics[i].Deals, d)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("radar: load test digest: %w", err)
	}
	if len(data.Topics) == 0 {
		data.Topics = []notify.DigestTopic{{Name: "Exemplo", Deals: []notify.Deal{{
			Title: "Oferta de exemplo: o resumo aparece assim", Store: "Loja", Source: "ofertas",
			URL: r.Cfg.PublicURL, PriceCents: 129900, OldPriceCents: 189900, Coupon: "EXEMPLO10",
		}}}}
	}
	subject, htmlBody, textBody, err := notify.Render(data)
	if err != nil {
		return fmt.Errorf("radar: render test digest: %w", err)
	}
	if err := r.Mailer.Send(to, "[Teste] "+subject, htmlBody, textBody); err != nil {
		return fmt.Errorf("radar: send test digest: %w", redact(err, to))
	}
	return nil
}
