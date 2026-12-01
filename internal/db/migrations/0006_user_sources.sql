-- 0006: each person follows their own sources. sources stays the catalog (one row per channel); user_sources says who
-- follows what and whether the switch is on. A source is fetched while at least one follower has it on, so
-- sources.enabled is no longer read. is_default marks the five sources that ship: a new account follows them.
-- Every existing account follows every existing source, with the switch copied from sources.enabled.
-- Rollback: restore <db>.pre-v5.bak (it loses everything written after the deploy), or run
--   DROP TABLE user_sources; ALTER TABLE sources DROP COLUMN is_default; PRAGMA user_version = 5;
-- and deploy the previous release.
-- After the SQL rollback the old binary reads sources.enabled again: it fetches every channel anyone added, and it
-- loses the switches people changed after the deploy, which only live in user_sources. Restoring <db>.pre-v5.bak is
-- the safe path.
CREATE TABLE user_sources (
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  source_id  INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
  enabled    INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  PRIMARY KEY (user_id, source_id)
) WITHOUT ROWID;
CREATE INDEX user_sources_source ON user_sources(source_id);
ALTER TABLE sources ADD COLUMN is_default INTEGER NOT NULL DEFAULT 0 CHECK (is_default IN (0,1));
UPDATE sources SET is_default = 1 WHERE handle IN ('vrlofertas','escolhasegura','ofertaskabum','achadosdotb','promobit');
INSERT INTO user_sources (user_id, source_id, enabled) SELECT u.id, s.id, s.enabled FROM users u, sources s;
