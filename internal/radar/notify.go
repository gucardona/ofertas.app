package radar

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"ofertas/internal/notify"
)

const (
	// pushWindow is how old a deal may be and still get a push, so enabling pushes or recovering from an outage
	// does not flood the phone with stale deals.
	pushWindow = 24 * time.Hour
	// pushBatch is the most pushes sent by one NotifyPending call.
	pushBatch = 20
	// digestWindow is how old a deal may be and still go into the digest.
	digestWindow = 7 * 24 * time.Hour
	// digestRetry is how long DigestLoop waits after a failed send.
	digestRetry = 15 * time.Minute
	// defaultDigestHour is the hour used when the digest_hour setting is missing or invalid.
	defaultDigestHour = 20
)

// NotifyPending pushes every "yes" match of an urgent, active topic that was not notified yet and whose deal was
// first seen in the last 24 hours, then marks it notified. Hidden matches are skipped. A failed push leaves the
// match unmarked, so the next call tries again, and stops the batch. Without a Pusher it does nothing. Calls are serialized, so
// two callers never push the same match. The API calls it when Claude turns a "maybe" into a "yes".
func (r *Radar) NotifyPending(ctx context.Context) error {
	if r.Ntfy == nil {
		return nil
	}
	r.pushMu.Lock()
	defer r.pushMu.Unlock()
	now := r.now().UTC()
	rows, err := r.DB.QueryContext(ctx,
		`SELECT m.deal_id, m.topic_id, d.title, d.store, d.url, COALESCE(d.price_cents, 0),
		        COALESCE(d.old_price_cents, 0), COALESCE(d.coupon, ''), t.name, COALESCE(t.max_price_cents, 0)
		 FROM matches m
		 JOIN deals d ON d.id = m.deal_id
		 JOIN topics t ON t.id = m.topic_id
		 WHERE m.verdict = 'yes' AND m.notified_at IS NULL AND m.hidden_at IS NULL
		   AND t.urgent = 1 AND t.paused = 0 AND d.first_seen_at >= ?
		   AND d.ended_at IS NULL
		 ORDER BY d.first_seen_at, d.id, t.id LIMIT ?`,
		now.Add(-pushWindow).Format(timeLayout), pushBatch)
	if err != nil {
		return fmt.Errorf("radar: load pending pushes: %w", err)
	}
	type pending struct {
		dealID, topicID int64
		deal            notify.Deal
		topic           notify.Topic
	}
	var list []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.dealID, &p.topicID, &p.deal.Title, &p.deal.Store, &p.deal.URL, &p.deal.PriceCents,
			&p.deal.OldPriceCents, &p.deal.Coupon, &p.topic.Name, &p.topic.MaxPriceCents); err != nil {
			_ = rows.Close()
			return fmt.Errorf("radar: scan pending push: %w", err)
		}
		list = append(list, p)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("radar: load pending pushes: %w", err)
	}

	for _, p := range list {
		if err := r.Ntfy.Send(ctx, notify.PushFor(p.deal, p.topic, appURL(r.Cfg.PublicURL, p.topicID))); err != nil {
			return fmt.Errorf("radar: send push: %w", err)
		}
		if _, err := r.DB.ExecContext(ctx,
			`UPDATE matches SET notified_at = ? WHERE deal_id = ? AND topic_id = ? AND notified_at IS NULL`,
			now.Format(timeLayout), p.dealID, p.topicID); err != nil {
			return fmt.Errorf("radar: mark pushed: %w", err)
		}
	}
	return nil
}

// DigestLoop checks once a minute whether the daily digest is due and sends it, until ctx is cancelled. After a
// failed send it waits 15 minutes before trying again.
func (r *Radar) DigestLoop(ctx context.Context) {
	var retryAt time.Time
	for {
		if !r.now().Before(retryAt) {
			if err := r.digestOnce(ctx); err != nil && ctx.Err() == nil {
				r.Log.Error("digest", "err", err)
				retryAt = r.now().Add(digestRetry)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-r.after(time.Minute):
		}
	}
}

// setting returns the value of a setting, or def when it is not set.
func (r *Radar) setting(ctx context.Context, key, def string) (string, error) {
	var v string
	err := r.DB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return def, nil
	}
	if err != nil {
		return "", fmt.Errorf("radar: read setting %s: %w", key, err)
	}
	return v, nil
}

// digestOnce sends the digest when it is enabled, the local hour has come, none went out today and there is
// something to send. It marks the included matches and today's date only after the mail was accepted.
func (r *Radar) digestOnce(ctx context.Context) error {
	if r.Mailer == nil {
		return nil
	}
	enabled, err := r.setting(ctx, "digest_enabled", "1")
	if err != nil {
		return err
	}
	if enabled != "1" {
		return nil
	}
	hourText, err := r.setting(ctx, "digest_hour", strconv.Itoa(defaultDigestHour))
	if err != nil {
		return err
	}
	hour, err := strconv.Atoi(hourText)
	if err != nil || hour < 0 || hour > 23 {
		hour = defaultDigestHour
	}
	loc := r.Cfg.Location
	if loc == nil {
		loc = time.UTC
	}
	now := r.now().UTC()
	local := now.In(loc)
	if local.Hour() < hour {
		return nil
	}
	today := local.Format("2006-01-02")
	last, err := r.setting(ctx, "digest_last_sent", "")
	if err != nil {
		return err
	}
	if last == today {
		return nil
	}

	data, keys, err := r.digestData(ctx, now)
	if err != nil {
		return err
	}
	subject, htmlBody, textBody, err := notify.Render(data)
	if errors.Is(err, notify.ErrNoDeals) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("radar: render digest: %w", err)
	}
	if err := r.Mailer.Send(subject, htmlBody, textBody); err != nil {
		return fmt.Errorf("radar: send digest: %w", err)
	}

	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("radar: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stamp := now.Format(timeLayout)
	for _, k := range keys {
		if _, err := tx.ExecContext(ctx, `UPDATE matches SET digest_at = ? WHERE deal_id = ? AND topic_id = ?`,
			stamp, k[0], k[1]); err != nil {
			return fmt.Errorf("radar: mark digested: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES ('digest_last_sent', ?)
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value`, today); err != nil {
		return fmt.Errorf("radar: save digest_last_sent: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("radar: commit: %w", err)
	}
	return nil
}

// digestData collects the "yes" matches not yet in a digest, grouped by topic, and the (deal, topic) pairs they
// came from.
func (r *Radar) digestData(ctx context.Context, now time.Time) (notify.DigestData, [][2]int64, error) {
	var data notify.DigestData
	if r.Cfg.PublicURL != "" {
		data.SettingsURL = r.Cfg.PublicURL + "/ajustes"
	}
	rows, err := r.DB.QueryContext(ctx,
		`SELECT m.deal_id, m.topic_id, t.name, d.title, d.store, d.url, COALESCE(d.price_cents, 0),
		        COALESCE(d.old_price_cents, 0), COALESCE(d.coupon, ''), COALESCE(d.image_url, ''),
		        COALESCE((SELECT s.name FROM deal_posts p JOIN sources s ON s.id = p.source_id
		                  WHERE p.deal_id = d.id ORDER BY p.id LIMIT 1), '')
		 FROM matches m
		 JOIN deals d ON d.id = m.deal_id
		 JOIN topics t ON t.id = m.topic_id
		 WHERE m.verdict = 'yes' AND m.digest_at IS NULL AND m.hidden_at IS NULL
		   AND t.paused = 0 AND d.first_seen_at >= ?
		   AND d.ended_at IS NULL
		 ORDER BY t.name, t.id, d.first_seen_at DESC, d.id DESC`,
		now.Add(-digestWindow).Format(timeLayout))
	if err != nil {
		return data, nil, fmt.Errorf("radar: load digest: %w", err)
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
			return data, nil, fmt.Errorf("radar: scan digest: %w", err)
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
		return data, nil, fmt.Errorf("radar: load digest: %w", err)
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

// SendTestDigest sends the digest e-mail now so the person can see it and check the sender setup. It holds the latest
// confirmed deals that are not hidden or ended, whether or not they went out before, or one sample deal when there are
// none. The subject starts with "[Teste]". It changes nothing: no deal is marked as sent and the day's digest is not
// used up.
func (r *Radar) SendTestDigest(ctx context.Context) error {
	if r.Mailer == nil {
		return ErrNoMailer
	}
	data := notify.DigestData{}
	if r.Cfg.PublicURL != "" {
		data.SettingsURL = r.Cfg.PublicURL + "/ajustes"
	}
	rows, err := r.DB.QueryContext(ctx,
		`SELECT t.name, d.title, d.store, d.url, COALESCE(d.price_cents, 0), COALESCE(d.old_price_cents, 0),
		        COALESCE(d.coupon, ''), COALESCE(d.image_url, ''),
		        COALESCE((SELECT s.name FROM deal_posts p JOIN sources s ON s.id = p.source_id
		                  WHERE p.deal_id = d.id ORDER BY p.id LIMIT 1), '')
		 FROM matches m
		 JOIN deals d ON d.id = m.deal_id
		 JOIN topics t ON t.id = m.topic_id
		 WHERE m.verdict = 'yes' AND m.hidden_at IS NULL AND t.paused = 0 AND d.ended_at IS NULL
		 ORDER BY d.first_seen_at DESC, d.id DESC LIMIT ?`, testDigestLimit)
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
	if err := r.Mailer.Send("[Teste] "+subject, htmlBody, textBody); err != nil {
		return fmt.Errorf("radar: send test digest: %w", err)
	}
	return nil
}
