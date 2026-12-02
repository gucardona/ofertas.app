-- 0008: a topic can have a minimum price, next to its maximum. A deal with a known price below it is not a match.
-- topics.min_price_cents is in cents; NULL means no minimum, and a stored minimum is above zero.
-- Rollback: restore <db>.pre-v7.bak (it loses everything written after the deploy), or run
--   ALTER TABLE topics DROP COLUMN min_price_cents;
--   PRAGMA user_version = 7;
-- and deploy the previous release. The old binary does not read the column, so it would ignore the minimum.
ALTER TABLE topics ADD COLUMN min_price_cents INTEGER CHECK (min_price_cents IS NULL OR min_price_cents > 0);
