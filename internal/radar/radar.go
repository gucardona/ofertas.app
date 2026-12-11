// Package radar is the background engine of ofertas.app: it fetches the sources, resolves and deduplicates
// the posts, matches the deals against the topics, pushes urgent matches and sends the daily digest.
package radar

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"ofertas/internal/config"
	"ofertas/internal/dedup"
	"ofertas/internal/match"
	"ofertas/internal/notify"
	"ofertas/internal/source"
)

const (
	// timeLayout is the layout of every timestamp stored in the database.
	timeLayout = "2006-01-02T15:04:05Z"
	// jitterMax is the most the wait between two fetch rounds is shortened or lengthened by.
	jitterMax = 30 * time.Second
	// maxLastError is the longest source error kept in sources.last_error.
	maxLastError = 300
)

// Resolver follows a post link to its final URL. *dedup.Resolver implements it.
type Resolver interface {
	// Resolve returns the final URL of rawURL.
	Resolve(ctx context.Context, rawURL string) (string, error)
}

// Pusher publishes a push notification. notify.Ntfy implements it.
type Pusher interface {
	// Send publishes p to the ntfy topic. The topic is a secret: implementations never log it.
	Send(ctx context.Context, topic string, p notify.Push) error
}

// Mailer sends the digest e-mail. notify.Mailer implements it.
type Mailer interface {
	// Send delivers one message with an HTML and a plain-text body to the single address to.
	Send(to, subject, htmlBody, textBody string) error
}

// SourceRow is a row of the sources table, as much of it as is needed to build a source.
type SourceRow struct {
	ID         int64
	Kind       string
	Handle     string
	LastPostID string
}

// Radar runs the fetch, match and notify pipeline. Only DB, Cfg and Log are required; the zero values of the
// other fields mean: DefaultSource, no link resolution (the title key is used), no pushes, no digest, time.Now,
// a random jitter of up to 30 seconds and time.After.
type Radar struct {
	DB *sql.DB
	// NewSource builds the source of a table row; nil means DefaultSource. It may return nil to skip a row.
	NewSource func(SourceRow) source.Source
	Resolver  Resolver
	// Ntfy receives the pushes for urgent topics, each to its owner's push topic; nil turns pushes off.
	Ntfy Pusher
	// Mailer receives the digests, each to its owner's address; nil turns the digest off.
	Mailer Mailer
	Cfg    config.Config
	// Now returns the current time; nil means time.Now.
	Now func() time.Time
	Log *slog.Logger
	// Jitter returns the offset added to the wait between fetch rounds, between -30 s and +30 s; nil means random.
	Jitter func() time.Duration
	// After returns a channel that receives after d; nil means time.After. Tests replace it.
	After func(d time.Duration) <-chan time.Time
	// OnChange is called when a background job changed what the screens show (a fetch round, a deal that ended), so
	// the open screens can refresh without a reload; nil does nothing.
	OnChange func()
	// OfferStatus returns the Promobit status of an offer page; nil means the real Promobit. Tests replace it.
	OfferStatus func(ctx context.Context, url string) (string, error)

	// pushMu serializes NotifyPending, which the fetch loop and the verdicts handler both call.
	pushMu sync.Mutex
	// stateMu guards state, which Loop writes and Status and RunNow read.
	stateMu sync.Mutex
	state   loopState
}

// now returns the current time.
func (r *Radar) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// after waits through After or time.After.
func (r *Radar) after(d time.Duration) <-chan time.Time {
	if r.After != nil {
		return r.After(d)
	}
	return time.After(d)
}

// jitter returns the offset for the next wait.
func (r *Radar) jitter() time.Duration {
	if r.Jitter != nil {
		return r.Jitter()
	}
	//nolint:gosec // jitter only spreads requests in time, it needs no cryptographic randomness
	return rand.N(2*jitterMax) - jitterMax
}

// DefaultSource builds the source of a sources row: the Telegram web preview of a channel or the Promobit
// listing. It returns nil for an unknown kind.
func DefaultSource(s SourceRow) source.Source {
	switch s.Kind {
	case "telegram":
		return &source.Telegram{Handle: s.Handle, BaseURL: "https://t.me"}
	case "promobit":
		return &source.Promobit{URL: "https://www.promobit.com.br/promocoes/recentes/"}
	}
	return nil
}

// Loop runs RunOnce right away and then once per interval after the end of the last round, plus or minus up to
// 30 seconds so the requests do not fall on the same second, until ctx is cancelled. The interval is the default:
// one saved in the settings table replaces it, and a pause saved there stops the rounds, both read again at least
// every minute. RunNow and Wake start the next round early.
func (r *Radar) Loop(ctx context.Context, interval time.Duration) {
	wake := r.startLoop()
	defer r.stopLoop()
	var last time.Time
	var jitter time.Duration
	for r.awaitRound(ctx, wake, interval, last, jitter) {
		r.beginRound()
		if err := r.RunOnce(ctx); err != nil && ctx.Err() == nil {
			r.Log.Error("fetch round", "err", err)
		}
		jitter = r.jitter()
		wait := max(r.loopConfig(ctx, interval).Interval+jitter, 0)
		r.endRound(wait)
		last = r.now()
	}
}

// RunOnce fetches every source that at least one person follows with the switch on, once each: each post is
// resolved, deduplicated and matched against the topics of the people who follow its source with the switch on,
// and the urgent matches are pushed. A failing source is recorded in its last_error and does not stop
// the others. The returned error is for failures that stop the whole round, such as a cancelled context.
func (r *Radar) RunOnce(ctx context.Context) error {
	sources, err := r.loadSources(ctx)
	if err != nil {
		return err
	}
	all, err := r.loadTopics(ctx, 0)
	if err != nil {
		return err
	}
	followers, err := r.loadFollowers(ctx)
	if err != nil {
		return err
	}
	for _, s := range sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		var topics []topic
		for _, t := range all {
			if !t.paused && followers[s.ID][t.owner] {
				topics = append(topics, t)
			}
		}
		r.runSource(ctx, s, topics)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := r.NotifyPending(ctx); err != nil && ctx.Err() == nil {
		r.Log.Error("push", "err", err)
	}
	r.changed()
	return nil
}

// changed tells the open screens that the data changed, when OnChange is set.
func (r *Radar) changed() {
	if r.OnChange != nil {
		r.OnChange()
	}
}

// loadSources returns the sources at least one person follows with the switch on, oldest first.
func (r *Radar) loadSources(ctx context.Context) ([]SourceRow, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, kind, handle, last_post_id FROM sources
		 WHERE EXISTS (SELECT 1 FROM user_sources us WHERE us.source_id = sources.id AND us.enabled = 1) ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("radar: load sources: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []SourceRow
	for rows.Next() {
		var s SourceRow
		if err := rows.Scan(&s.ID, &s.Kind, &s.Handle, &s.LastPostID); err != nil {
			return nil, fmt.Errorf("radar: scan source: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("radar: load sources: %w", err)
	}
	return out, nil
}

// loadFollowers returns, for each source id, the set of people who follow it with the switch on.
func (r *Radar) loadFollowers(ctx context.Context) (map[int64]map[int64]bool, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT source_id, user_id FROM user_sources WHERE enabled = 1`)
	if err != nil {
		return nil, fmt.Errorf("radar: load followers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int64]map[int64]bool{}
	for rows.Next() {
		var sourceID, userID int64
		if err := rows.Scan(&sourceID, &userID); err != nil {
			return nil, fmt.Errorf("radar: scan follower: %w", err)
		}
		if out[sourceID] == nil {
			out[sourceID] = map[int64]bool{}
		}
		out[sourceID][userID] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("radar: load followers: %w", err)
	}
	return out, nil
}

// runSource fetches one source, ingests its posts and records the outcome on its row.
func (r *Radar) runSource(ctx context.Context, s SourceRow, topics []topic) {
	build := r.NewSource
	if build == nil {
		build = DefaultSource
	}
	src := build(s)
	if src == nil {
		return
	}
	posts, err := src.Fetch(ctx, s.LastPostID)
	var last string
	if err == nil {
		last, err = r.ingest(ctx, s, posts, topics)
	}
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		r.Log.Warn("source failed", "source", s.Handle, "err", err)
	}
	msg := ""
	if err != nil {
		msg = cut(err.Error(), maxLastError)
	}
	if _, err := r.DB.ExecContext(ctx,
		`UPDATE sources SET last_post_id = CASE WHEN ? <> '' THEN ? ELSE last_post_id END,
		 last_fetch_at = ?, last_error = ? WHERE id = ?`,
		last, last, r.now().UTC().Format(timeLayout), msg, s.ID); err != nil && ctx.Err() == nil {
		r.Log.Error("record fetch", "source", s.Handle, "err", err)
	}
}

// ingest stores the posts in order and returns the id of the last one handled. It stops at the first post that
// fails, so that post is read again on the next round.
func (r *Radar) ingest(ctx context.Context, s SourceRow, posts []source.Post, topics []topic) (last string, err error) {
	for _, p := range posts {
		if err := r.ingestPost(ctx, s, p, topics); err != nil {
			return last, err
		}
		last = p.PostID
	}
	return last, nil
}

// ingestPost resolves one post, adds it to its deal and records the verdict of each topic. Posts with no link
// are ignored.
func (r *Radar) ingestPost(ctx context.Context, s SourceRow, p source.Post, topics []topic) error {
	if p.URL == "" {
		return nil
	}
	key, store, err := r.keyFor(ctx, p)
	if err != nil {
		return err
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("radar: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	st := dedup.Store{Now: r.now}
	dealID, _, err := st.Add(ctx, tx, dedup.Post{
		SourceID: s.ID, PostID: p.PostID, Title: p.Title, URL: p.URL, Coupon: p.Coupon,
		Price: p.Price, OldPrice: p.OldPrice, PostedAt: p.PostedAt, Image: p.Image,
	}, key, store)
	if err != nil {
		return err
	}
	var title string
	var price sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT title, price_cents FROM deals WHERE id = ?`, dealID).Scan(&title, &price); err != nil {
		return fmt.Errorf("radar: read deal: %w", err)
	}
	now := r.now().UTC().Format(timeLayout)
	for _, t := range topics {
		if err := upsertMatch(ctx, tx, dealID, t.id, match.Match(t.rules, title, price.Int64), now); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("radar: commit: %w", err)
	}
	return nil
}

// keyFor returns the dedup key and the store of a post. When the link cannot be resolved the key is built from
// the title and price. The store is the one the source gave, when it did, otherwise the one the link tells.
func (r *Radar) keyFor(ctx context.Context, p source.Post) (key, store string, err error) {
	if r.Resolver != nil {
		final, rerr := r.Resolver.Resolve(ctx, p.URL)
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		if rerr == nil {
			key, store = dedup.ProductKey(final)
			if p.Store != "" {
				store = p.Store
			}
			return key, store, nil
		}
	}
	return dedup.TitleKey(p.Title, p.Price), p.Store, nil
}

// cut shortens s to at most n bytes on a rune boundary.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !isRuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// isRuneStart reports whether b starts a UTF-8 sequence.
func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }
