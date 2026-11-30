CREATE TABLE users (
  id            INTEGER PRIMARY KEY,
  name          TEXT NOT NULL,
  email         TEXT NOT NULL UNIQUE COLLATE NOCASE,
  password_hash TEXT NOT NULL,
  created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

CREATE TABLE sessions (
  token_hash BLOB PRIMARY KEY,
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
) WITHOUT ROWID;
CREATE INDEX sessions_user ON sessions(user_id);

-- single-use invite codes made by `ofertas invite`; only the SHA-256 of the code is stored.
CREATE TABLE invite_codes (
  code_hash  BLOB PRIMARY KEY,
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  expires_at TEXT NOT NULL,
  used_at    TEXT,
  used_by    INTEGER REFERENCES users(id) ON DELETE SET NULL
);

-- A deal source: a public Telegram channel preview or the Promobit listing.
CREATE TABLE sources (
  id            INTEGER PRIMARY KEY,
  kind          TEXT NOT NULL CHECK (kind IN ('telegram','promobit')),
  name          TEXT NOT NULL,
  handle        TEXT NOT NULL UNIQUE,
  enabled       INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
  last_post_id  TEXT NOT NULL DEFAULT '',
  last_fetch_at TEXT,
  last_error    TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

-- One deal, however many sources posted it. product_key identifies the product across links.
CREATE TABLE deals (
  id              INTEGER PRIMARY KEY,
  product_key     TEXT NOT NULL,
  title           TEXT NOT NULL,
  store           TEXT NOT NULL DEFAULT '',
  url             TEXT NOT NULL,
  price_cents     INTEGER CHECK (price_cents IS NULL OR price_cents > 0),
  old_price_cents INTEGER CHECK (old_price_cents IS NULL OR old_price_cents > 0),
  coupon          TEXT,
  first_seen_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX deals_product_seen ON deals(product_key, first_seen_at);
CREATE INDEX deals_seen ON deals(first_seen_at);

-- One post of one source about a deal. (source_id, post_id) makes reading the same post twice harmless.
CREATE TABLE deal_posts (
  id          INTEGER PRIMARY KEY,
  deal_id     INTEGER NOT NULL REFERENCES deals(id) ON DELETE CASCADE,
  source_id   INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
  post_id     TEXT NOT NULL,
  url         TEXT NOT NULL,
  price_cents INTEGER CHECK (price_cents IS NULL OR price_cents > 0),
  posted_at   TEXT NOT NULL,
  seen_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  UNIQUE (source_id, post_id)
);
CREATE INDEX deal_posts_source_seen ON deal_posts(source_id, seen_at);
CREATE INDEX deal_posts_deal ON deal_posts(deal_id);

-- Cache of resolved short links; final_url is NULL when the link could not be resolved.
CREATE TABLE short_links (
  short_url   TEXT PRIMARY KEY,
  final_url   TEXT,
  resolved_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
) WITHOUT ROWID;

-- What the person wants to hear about.
CREATE TABLE topics (
  id              INTEGER PRIMARY KEY,
  name            TEXT NOT NULL,
  path            TEXT NOT NULL DEFAULT '',
  max_price_cents INTEGER CHECK (max_price_cents IS NULL OR max_price_cents > 0),
  urgent          INTEGER NOT NULL DEFAULT 0 CHECK (urgent IN (0,1)),
  paused          INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0,1)),
  created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

-- Terms of a topic: all must appear, any one must appear, none may appear.
CREATE TABLE topic_terms (
  topic_id INTEGER NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
  kind     TEXT NOT NULL CHECK (kind IN ('all','any','none')),
  term     TEXT NOT NULL CHECK (term <> ''),
  PRIMARY KEY (topic_id, kind, term)
) WITHOUT ROWID;

-- The verdict of a topic about a deal, and where it is in the notification flow.
CREATE TABLE matches (
  deal_id          INTEGER NOT NULL REFERENCES deals(id) ON DELETE CASCADE,
  topic_id         INTEGER NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
  verdict          TEXT NOT NULL CHECK (verdict IN ('yes','maybe','no')),
  decided_by       TEXT NOT NULL CHECK (decided_by IN ('rules','claude')),
  review_issued_at TEXT,
  notified_at      TEXT,
  digest_at        TEXT,
  hidden_at        TEXT,
  created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  PRIMARY KEY (deal_id, topic_id)
) WITHOUT ROWID;
CREATE INDEX matches_topic ON matches(topic_id);

CREATE TABLE settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
) WITHOUT ROWID;

-- Claude review calls per local day ('YYYY-MM-DD').
CREATE TABLE review_calls (
  day   TEXT PRIMARY KEY,
  calls INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;

INSERT INTO sources (kind, name, handle) VALUES
  ('telegram', 'VRL Melhores Promoções', 'vrlofertas'),
  ('telegram', 'EscolhaSegura', 'escolhasegura'),
  ('telegram', 'KaBuM! (oficial)', 'ofertaskabum'),
  ('telegram', 'Achados do Tecnoblog', 'achadosdotb'),
  ('promobit', 'Promobit', 'promobit');

INSERT INTO settings (key, value) VALUES ('digest_enabled', '1'), ('digest_hour', '20');
