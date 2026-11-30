# ofertas.app — v1 design

Issue: #1. Approved by Gustavo on 2026-11-30.

A personal deal radar, sibling of gastos.app (same stack, layout, UI, CI and deploy per `app-standard`).
It reads public deal sources, matches each deal against Gustavo's topics of interest and
notifies only what matches: ntfy push right away, a daily Gmail digest, and the web app.

Size: **large** (new app, new data model, external sources) → architect + security + ux review the design.

## Names

| | |
|---|---|
| Repo | `gucardona/ofertas.app` |
| Slug / module / binary | `ofertas` |
| URL | `https://ofertas.<domain>` |
| Port | 8001 (confirm with `ss -ltnp` on the VPS) |
| Env prefix | `OFERTAS_` |

Personal app: no shared container (drop the wallet pattern). Auth copied from gastos (own users table, cookie, invite code).

## Sources (v1)

Polled every `OFERTAS_POLL_INTERVAL` (default `5m`, Go duration) with ±30 s jitter per source. None of these
sources can push: `t.me/s` is a plain page, Bot API webhooks only cover chats the bot belongs to, and Promobit has no
feed. Real-time push would need an MTProto account (same decision as TopTech). Sources send `If-Modified-Since` when
supported and back off exponentially (up to 15 min) on 429/5xx; each source is one file in `internal/sources` behind a small interface
(`Fetch(ctx) ([]Deal, error)`), with tests against saved HTML fixtures.

Checked on 2026-11-30 from a cloud session:

| Source | How | Status |
|---|---|---|
| VRL Melhores Promoções | `https://t.me/s/vrlofertas` | works, 20 latest posts |
| EscolhaSegura | `https://t.me/s/escolhasegura` | works, 20 latest posts |
| KaBuM! (official) | `https://t.me/s/ofertaskabum` | works |
| Achados do Tecnoblog | `https://t.me/s/achadosdotb` | works |
| Promobit | `https://www.promobit.com.br/promocoes/recentes/` (`__NEXT_DATA__` JSON) | works |
| TopTech PROMO! | `t.me/toptechoficial` is a group, and Telegram groups have no web preview; the old `t.me/ToptechPROMO` now points to an unrelated bot | needs an account; see below |
| Pelando | `/recentes` answers 403 to scripts | skipped |

Telegram channels are rows in `sources` (kind `telegram`, handle), added from the Fontes screen; Promobit is kind `promobit`.
The collector pages back with `?before=<id>` until it reaches the last seen post id, so nothing is missed between runs.
Gustavo wants more channels over time; adding one is data, not code.

Out of scope: WhatsApp groups/channels (need an unofficial client and a phone number; Gustavo declined) and Telegram
groups such as TopTech (no web preview; would need a Telegram account on Gustavo's own number through MTProto, e.g.
gotd/td). Gustavo decided to skip TopTech for now; the "exclusive deals per source" count below tells whether a later
account source is worth it.

A deal is normalized to: title, price (cents), old price (cents, optional), coupon (optional), store, URL, source, seen_at.
Deals arrive with shortened affiliate links (`cutt.ly`, `short.gy`, `meli.la`…), and the same deal shows up in several
channels (e.g. coupon OFERTABF20 posted by both VRL and EscolhaSegura on 2026-11-30). Dedup in `internal/dedup`:

1. resolve the link (follow redirects, HEAD then GET, 5 s timeout, cache by short URL);
2. reduce it to a product key per store: Amazon ASIN, Mercado Livre `MLB…` id, Magalu/KaBuM product code; otherwise the
   final URL without query string;
3. same product key within 72 h = same deal (keep every source and the lowest price);
4. no key: normalized title + price within 72 h; near matches go to the Claude batch as "same deal?".

A deal is notified once, whatever the number of channels that posted it.

## Topics

A topic is a path plus rules, generic or exact:

| Field | Example (TV LG C6) |
|---|---|
| name | TV LG C6 |
| path | Eletrônicos › TVs › OLED › LG › C6 |
| require (all) | `oled`, `c6` |
| require_any | — |
| exclude | `nanocell`, `crystal uhd` |
| max_price | R$ 6.000 |
| urgent | yes → ntfy now; no → digest only |
| paused | no |

Matching lives in `internal/match` (pure, table-tested): accent- and case-insensitive word matching on the title,
result `yes` / `no` / `maybe` (`maybe` = path category matched but a required term is missing or the price is absent).

## Claude (in v1, uses Gustavo's Pro login, no API key)

The app never calls Claude itself (its systemd unit is hardened and has no home). A separate user timer on the VPS,
under Gustavo's own user where Claude Code is logged in, runs every 5 min and calls Claude only when there is something
pending:

1. `GET http://127.0.0.1:8001/api/internal/maybe` (token from a local file, only on loopback)
2. one `claude -p --output-format json` call with the topics and up to 50 `maybe` deals
3. `POST /api/internal/verdicts`

Also turns a sentence ("geladeira LG frost free inverter até 4 mil") into a topic draft the user reviews.
Since 15 Jun 2026, `claude -p` draws from the plan's monthly automation credit, so the timer caps calls per day (default 60) and
batches whatever accumulated; when the cap is hit, `maybe` deals wait for the next day and show as "Em análise".

## Notifications

- **ntfy**: urgent matches, title + price + coupon, click opens the deal. Server URL and secret topic in `/etc/ofertas/production.env`.
- **Gmail digest**: daily at 20:00 America/Sao_Paulo (configurable), all matches of the day grouped by topic. SMTP with a Gmail app password in the env file.
- Never notify the same deal twice for the same topic.

## Screens (pt-BR)

| Destination | Purpose |
|---|---|
| Ofertas | matched deals, newest first, filter by topic; 👎 "Não é do meu interesse" adds an exclude term suggestion |
| Tópicos | list, create (the round "+"), edit, pause, delete (ConfirmButton) |
| Fontes | channels and sites on/off, last fetch status and error, deals in the last 30 days and how many only this source brought |

Settings (avatar): ntfy test, digest hour.

## Data (schema.sql)

`users`, `sessions`, `invites` (from gastos), `sources`, `deals`, `topics`, `topic_terms`, `matches (deal_id, topic_id, verdict, notified_at)`, `feedback`.

## Open questions

None.
