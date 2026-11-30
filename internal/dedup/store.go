package dedup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// window is how long after its first sighting a deal absorbs posts with the same product key.
const window = 72 * time.Hour

// Post is one post of one source about a deal, as the dedup store needs it. Prices are cents, 0 meaning unknown.
type Post struct {
	// SourceID is the id of the row in sources.
	SourceID int64
	// PostID is the source's own id of the post; (SourceID, PostID) is unique.
	PostID string
	// Title is the deal's title.
	Title string
	// URL is the link of the post, resolved when possible.
	URL string
	// Coupon is the coupon code, empty when none.
	Coupon string
	// Price is the current price in cents, 0 when unknown.
	Price int64
	// OldPrice is the price before the discount in cents, 0 when unknown.
	OldPrice int64
	// PostedAt is when the source published the post; zero means unknown.
	PostedAt time.Time
	// Image is the product photo URL, already checked by source.ImageURL; empty when none.
	Image string
}

// Store writes deals and their posts.
type Store struct {
	// Now returns the current time.
	Now func() time.Time
}

// Add records p as part of the deal with the given product key. A deal with that key first seen within the last 72
// hours absorbs the post and keeps the lowest known price; otherwise a new deal is created and created is true. Adding
// a post of the same source and post id again changes nothing and returns its deal.
func (s *Store) Add(ctx context.Context, tx *sql.Tx, p Post, key, store string) (dealID int64, created bool, err error) {
	err = tx.QueryRowContext(ctx,
		`SELECT deal_id FROM deal_posts WHERE source_id = ? AND post_id = ?`, p.SourceID, p.PostID).Scan(&dealID)
	if err == nil {
		return dealID, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, false, fmt.Errorf("dedup: look up post: %w", err)
	}

	now := s.Now().UTC()
	var dealPrice sql.NullInt64
	err = tx.QueryRowContext(ctx,
		`SELECT id, price_cents FROM deals WHERE product_key = ? AND first_seen_at >= ?
		 ORDER BY first_seen_at DESC, id DESC LIMIT 1`,
		key, now.Add(-window).Format(timeLayout)).Scan(&dealID, &dealPrice)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		res, err := tx.ExecContext(ctx,
			`INSERT INTO deals (product_key, title, store, url, price_cents, old_price_cents, coupon, image_url, first_seen_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			key, p.Title, store, p.URL, nullInt(p.Price), nullInt(p.OldPrice), nullStr(p.Coupon), nullStr(p.Image),
			now.Format(timeLayout))
		if err != nil {
			return 0, false, fmt.Errorf("dedup: insert deal: %w", err)
		}
		if dealID, err = res.LastInsertId(); err != nil {
			return 0, false, fmt.Errorf("dedup: deal id: %w", err)
		}
		created = true
	case err != nil:
		return 0, false, fmt.Errorf("dedup: find deal: %w", err)
	case p.Price > 0 && (!dealPrice.Valid || p.Price < dealPrice.Int64):
		if _, err := tx.ExecContext(ctx, `UPDATE deals SET price_cents = ? WHERE id = ?`, p.Price, dealID); err != nil {
			return 0, false, fmt.Errorf("dedup: lower price: %w", err)
		}
	}
	if !created && p.Image != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE deals SET image_url = ? WHERE id = ? AND image_url IS NULL`, p.Image, dealID); err != nil {
			return 0, false, fmt.Errorf("dedup: set image: %w", err)
		}
	}

	postedAt := p.PostedAt.UTC()
	if p.PostedAt.IsZero() {
		postedAt = now
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO deal_posts (deal_id, source_id, post_id, url, price_cents, posted_at, seen_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		dealID, p.SourceID, p.PostID, p.URL, nullInt(p.Price), postedAt.Format(timeLayout), now.Format(timeLayout)); err != nil {
		return 0, false, fmt.Errorf("dedup: insert post: %w", err)
	}
	return dealID, created, nil
}

// nullInt returns nil for an unknown (zero) amount, so the column stays NULL.
func nullInt(n int64) any {
	if n <= 0 {
		return nil
	}
	return n
}

// nullStr returns nil for an empty string, so the column stays NULL.
func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}
