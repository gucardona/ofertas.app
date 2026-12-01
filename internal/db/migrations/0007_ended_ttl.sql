-- 0007: an ended deal leaves a person's list after their own time limit, and the end check rotates through every deal.
-- users.ended_ttl_days is how many days an ended deal stays in that person's list (0 means never hide); everyone starts
-- at 3, existing accounts included. deals.ended_checked_at is when Promobit was last asked whether the deal ended
-- (NULL means never), so the check can take the deals asked longest ago first.
-- Rollback: restore <db>.pre-v6.bak (it loses everything written after the deploy), or run
--   ALTER TABLE users DROP COLUMN ended_ttl_days; ALTER TABLE deals DROP COLUMN ended_checked_at;
--   PRAGMA user_version = 6;
-- and deploy the previous release. The old binary ignores both columns; the limits people chose are lost.
ALTER TABLE users ADD COLUMN ended_ttl_days INTEGER NOT NULL DEFAULT 3 CHECK (ended_ttl_days BETWEEN 0 AND 30);
ALTER TABLE deals ADD COLUMN ended_checked_at TEXT;
