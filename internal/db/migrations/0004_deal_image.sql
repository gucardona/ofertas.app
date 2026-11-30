-- 0004: the product photo of a deal, for the daily digest: an https URL on a source's image host
-- (source.ImageURL). NULL means none.
-- Rollback: restore <db>.pre-v3.bak, or run
--   ALTER TABLE deals DROP COLUMN image_url; PRAGMA user_version = 3;
-- and deploy the previous release. Only the photos are lost.
ALTER TABLE deals ADD COLUMN image_url TEXT;
