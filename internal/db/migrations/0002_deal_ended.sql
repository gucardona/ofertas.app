-- 0002: a deal can be marked ended (Promobit says FINISHED). NULL means not known to have ended.
-- Rollback: restore <db>.pre-v1.bak, or run
--   ALTER TABLE deals DROP COLUMN ended_at; PRAGMA user_version = 1;
-- and deploy the previous release. Only the "Encerrada" marks are lost.
ALTER TABLE deals ADD COLUMN ended_at TEXT;
