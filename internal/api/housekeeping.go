package api

import (
	"context"
	"time"

	"ofertas/internal/db"

	"ofertas/internal/api/httpx"
)

// Housekeeping removes expired sessions, old invite codes, deals older than 30 days that have no yes match, deals
// that ended more than 30 days ago whatever their verdict (their matches and posts go with them by cascade) and
// short links older than 7 days, and ensures a daily backup, until ctx is cancelled.
func (s *Server) Housekeeping(ctx context.Context, every time.Duration) {
	s.HousekeepOnce(ctx)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.HousekeepOnce(ctx)
		}
	}
}

// HousekeepOnce runs one round of the cleanup and the backup check of Housekeeping and returns when it is done.
func (s *Server) HousekeepOnce(ctx context.Context) {
	now := s.Now().UTC()
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.Format(httpx.TSLayout)); err != nil && ctx.Err() == nil {
		s.Log.Error("clean up sessions", "err", err)
	}
	weekAgo := now.AddDate(0, 0, -7).Format(httpx.TSLayout)
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM invite_codes WHERE used_at <= ? OR expires_at <= ?`, weekAgo, weekAgo); err != nil && ctx.Err() == nil {
		s.Log.Error("clean up invite codes", "err", err)
	}
	monthAgo := now.AddDate(0, 0, -30).Format(httpx.TSLayout)
	if _, err := s.DB.ExecContext(ctx,
		`DELETE FROM deals WHERE ended_at < ?
		    OR (first_seen_at < ? AND NOT EXISTS (SELECT 1 FROM matches WHERE deal_id = deals.id AND verdict = 'yes'))`,
		monthAgo, monthAgo); err != nil && ctx.Err() == nil {
		s.Log.Error("clean up deals", "err", err)
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM short_links WHERE resolved_at < ?`, weekAgo); err != nil && ctx.Err() == nil {
		s.Log.Error("clean up short links", "err", err)
	}
	if db.LastBackupAge(s.Cfg.BackupDir, now) > 24*time.Hour {
		if p, err := db.Backup(ctx, s.DB, s.Cfg.BackupDir, s.Cfg.BackupKeep, now); err != nil {
			if ctx.Err() == nil {
				s.Log.Error("backup", "err", err)
			}
		} else {
			s.Log.Info("backup", "path", p)
		}
	}
}
