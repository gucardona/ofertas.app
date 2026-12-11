package radar

import (
	"context"
	"fmt"
	"time"

	"ofertas/internal/source"
)

const (
	// endedWindow is how old a deal may be and still be checked for its end. It matches the 30 days housekeeping
	// keeps a deal.
	endedWindow = 30 * 24 * time.Hour
	// endedBatch is the most offer pages one check fetches.
	endedBatch = 50
	// endedFinished is the Promobit status of an offer that ended.
	endedFinished = "FINISHED"
)

// offerStatus asks Promobit for the status of an offer page, through OfferStatus or the real Promobit.
func (r *Radar) offerStatus(ctx context.Context, url string) (string, error) {
	if r.OfferStatus != nil {
		return r.OfferStatus(ctx, url)
	}
	return (&source.Promobit{}).OfferStatus(ctx, url)
}

// CheckEnded asks Promobit, one page at a time, whether the deals people can see ended: those with a Promobit
// post and a "yes" or "maybe" match, first seen in the last 30 days and not ended yet, at most 50 per call, the ones
// asked longest ago first (never asked first), so every deal gets its turn. Each page asked gets
// ended_checked_at, a failed fetch included (a removed offer must not stay first in line), and a deal whose offer is
// FINISHED also gets ended_at. A fetch cut short by a cancelled ctx stamps nothing. While the fetches are paused
// it asks nothing.
func (r *Radar) CheckEnded(ctx context.Context) error {
	if r.paused(ctx) {
		return nil
	}
	now := r.now().UTC()
	rows, err := r.DB.QueryContext(ctx,
		`SELECT d.id, MIN(p.url)
		 FROM deals d
		 JOIN deal_posts p ON p.deal_id = d.id
		 JOIN sources s ON s.id = p.source_id AND s.kind = 'promobit'
		 WHERE d.ended_at IS NULL AND d.first_seen_at >= ?
		   AND EXISTS (SELECT 1 FROM matches m WHERE m.deal_id = d.id AND m.verdict IN ('yes', 'maybe'))
		 GROUP BY d.id
		 ORDER BY d.ended_checked_at, d.first_seen_at DESC, d.id DESC
		 LIMIT ?`,
		now.Add(-endedWindow).Format(timeLayout), endedBatch)
	if err != nil {
		return fmt.Errorf("radar: load deals to check: %w", err)
	}
	type check struct {
		id  int64
		url string
	}
	var checks []check
	for rows.Next() {
		var c check
		if err := rows.Scan(&c.id, &c.url); err != nil {
			_ = rows.Close()
			return fmt.Errorf("radar: scan deal to check: %w", err)
		}
		checks = append(checks, c)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("radar: load deals to check: %w", err)
	}

	ended := false
	defer func() {
		if ended {
			r.changed()
		}
	}()
	for _, c := range checks {
		if err := ctx.Err(); err != nil {
			return err
		}
		status, err := r.offerStatus(ctx, c.url)
		stamp := now.Format(timeLayout)
		if err != nil {
			r.Log.Warn("check ended", "deal", c.id, "err", err)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Stamped like an answer, so an offer that is gone (404) goes to the back of the line instead of
			// staying first forever.
			if _, err := r.DB.ExecContext(ctx, `UPDATE deals SET ended_checked_at = ? WHERE id = ?`, stamp, c.id); err != nil {
				return fmt.Errorf("radar: mark deal checked: %w", err)
			}
			continue
		}
		if status != endedFinished {
			if _, err := r.DB.ExecContext(ctx, `UPDATE deals SET ended_checked_at = ? WHERE id = ?`, stamp, c.id); err != nil {
				return fmt.Errorf("radar: mark deal checked: %w", err)
			}
			continue
		}
		if _, err := r.DB.ExecContext(ctx,
			`UPDATE deals SET ended_checked_at = ?, ended_at = COALESCE(ended_at, ?) WHERE id = ?`,
			stamp, stamp, c.id); err != nil {
			return fmt.Errorf("radar: mark deal ended: %w", err)
		}
		ended = true
	}
	return nil
}

// EndedLoop runs CheckEnded right away and then once per interval, until ctx is cancelled.
func (r *Radar) EndedLoop(ctx context.Context, interval time.Duration) {
	for {
		if err := r.CheckEnded(ctx); err != nil && ctx.Err() == nil {
			r.Log.Error("check ended", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-r.after(interval):
		}
	}
}
