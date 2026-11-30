package api

import (
	"context"
	"time"

	"ofertas/internal/db"

	"ofertas/internal/api/httpx"
)

// Housekeeping removes expired sessions and old invite codes and ensures a daily backup, until ctx is cancelled.
func (s *Server) Housekeeping(ctx context.Context, every time.Duration) {
	run := func() {
		now := s.Now().UTC()
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.Format(httpx.TSLayout)); err != nil && ctx.Err() == nil {
			s.Log.Error("clean up sessions", "err", err)
		}
		weekAgo := now.AddDate(0, 0, -7).Format(httpx.TSLayout)
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM invite_codes WHERE used_at <= ? OR expires_at <= ?`, weekAgo, weekAgo); err != nil && ctx.Err() == nil {
			s.Log.Error("clean up invite codes", "err", err)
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
	run()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}
