-- 0003: a person can decide a match by hand (Confirmar / Descartar). manual_at is when; NULL means not decided by hand.
-- A manual decision is not overwritten by the rules or by Claude; editing the topic clears it.
-- Rollback: restore <db>.pre-v2.bak, or run
--   ALTER TABLE matches DROP COLUMN manual_at; PRAGMA user_version = 2;
-- and deploy the previous release. Only the manual decisions are lost.
ALTER TABLE matches ADD COLUMN manual_at TEXT;
