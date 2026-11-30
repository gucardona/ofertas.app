-- 0005: users own topics. The first account becomes the administrator and keeps every existing topic; the digest
-- settings (switch, hour, last sent) move from the global settings table to that account's columns; push_topic is
-- the account's ntfy topic (a random secret, NULL means no pushes); digest_to '' means the account's e-mail.
-- On a database with no rows the UPDATEs match nothing, and the first sign-up sets is_admin itself.
-- Rollback: restore <db>.pre-v4.bak (it loses everything written after the deploy), or, with no other accounts yet,
-- run
--   DROP INDEX topics_user; ALTER TABLE topics DROP COLUMN user_id;
--   ALTER TABLE users DROP COLUMN is_admin; ALTER TABLE users DROP COLUMN push_topic;
--   ALTER TABLE users DROP COLUMN digest_to; ALTER TABLE users DROP COLUMN digest_enabled;
--   ALTER TABLE users DROP COLUMN digest_hour; ALTER TABLE users DROP COLUMN digest_last_sent;
--   PRAGMA user_version = 4;
-- and deploy the previous release.
ALTER TABLE users ADD COLUMN is_admin INTEGER NOT NULL DEFAULT 0 CHECK (is_admin IN (0,1));
ALTER TABLE users ADD COLUMN push_topic TEXT;
ALTER TABLE users ADD COLUMN digest_to TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN digest_enabled INTEGER NOT NULL DEFAULT 1 CHECK (digest_enabled IN (0,1));
ALTER TABLE users ADD COLUMN digest_hour INTEGER NOT NULL DEFAULT 20 CHECK (digest_hour BETWEEN 0 AND 23);
ALTER TABLE users ADD COLUMN digest_last_sent TEXT NOT NULL DEFAULT '';
ALTER TABLE topics ADD COLUMN user_id INTEGER REFERENCES users(id) ON DELETE CASCADE;
CREATE INDEX topics_user ON topics(user_id);
UPDATE users SET is_admin = 1 WHERE id = (SELECT MIN(id) FROM users);
UPDATE topics SET user_id = (SELECT MIN(id) FROM users) WHERE user_id IS NULL;
-- an hour that is not a whole number from 0 to 23 falls back to 20; CAST alone would read 'noite' as 0
UPDATE users SET
  digest_enabled = COALESCE((SELECT value FROM settings WHERE key = 'digest_enabled'), '1') = '1',
  digest_hour = COALESCE((SELECT CASE WHEN value <> '' AND value NOT GLOB '*[^0-9]*' AND CAST(value AS INTEGER) BETWEEN 0 AND 23
                                      THEN CAST(value AS INTEGER) ELSE 20 END
                          FROM settings WHERE key = 'digest_hour'), 20),
  digest_last_sent = COALESCE((SELECT value FROM settings WHERE key = 'digest_last_sent'), '')
 WHERE is_admin = 1;
DELETE FROM settings WHERE key IN ('digest_enabled', 'digest_hour', 'digest_last_sent');
