package db

import (
	"context"
	"database/sql"
	"errors"
)

// SeedAdmin copies the server's default notification settings into the administrator, once: pushTopic into
// push_topic and digestTo into digest_to, each only when the field is empty and the value is not. It then stores
// the setting admin_seeded, so a later start never overwrites what the person changed, turning pushes off (a NULL
// push_topic) included. With no administrator yet (a fresh install) it does nothing and leaves the setting unset.
func SeedAdmin(ctx context.Context, d *sql.DB, pushTopic, digestTo string) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var seeded int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM settings WHERE key = 'admin_seeded'`).Scan(&seeded); err != nil {
		return err
	}
	if seeded > 0 {
		return nil
	}
	var admin int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM users WHERE is_admin = 1 ORDER BY id LIMIT 1`).Scan(&admin)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if pushTopic != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET push_topic = ? WHERE id = ? AND (push_topic IS NULL OR push_topic = '')`,
			pushTopic, admin); err != nil {
			return err
		}
	}
	if digestTo != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET digest_to = ? WHERE id = ? AND digest_to = ''`, digestTo, admin); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('admin_seeded', '1')`); err != nil {
		return err
	}
	return tx.Commit()
}
