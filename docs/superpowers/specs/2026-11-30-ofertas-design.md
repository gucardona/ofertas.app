# ofertas.app — v1 design

Issue: #1. Approved by Gustavo on 2026-11-30; revised after the architect, security and ux reviews the same day,
and the three open decisions settled by Gustavo (sentence drafts in v2, dedicated sender account, ntfy.sh).

A personal deal radar, sibling of gastos.app (same stack, layout, UI, CI and deploy per `app-standard`). It reads
public deal sources, matches each deal against Gustavo's topics and notifies only what matches: an ntfy push right
away, a daily e-mail digest, and the web app.

Size: **large** (new app, new data model, external sources).

## Names

| | |
|---|---|
| Repo | `gucardona/ofertas.app` |
| Module / binary | `ofertas` |
| URL | `https://ofertas.<domain>` |
| Ports | public `127.0.0.1:8001` (behind Caddy); internal `127.0.0.1:8101` (never proxied). Confirm both with `ss -ltnp` |
| Env prefix | `OFERTAS_` |

Personal app: no shared container (the wallet pattern is dropped). Auth is copied from gastos (users, sessions,
single-use invite codes, rate-limited login).

## Out of scope for v1

- WhatsApp as a source or channel (needs an unofficial client and a phone number; Gustavo declined).
- Telegram groups such as TopTech and real-time push (need an MTProto account on Gustavo's number). The per-source
  "exclusive deals" count tells whether this is worth it later.
- Pelando (answers 403 to scripts).
- Creating a topic from a sentence through Claude, and suggesting exclude terms from 👎. Both are asynchronous flows
  with their own states; they wait for v2 (see "Later").
- Asking Claude whether two deals are the same: dedup is deterministic.
- Re-notifying a deal when its price drops.

## Sources

Checked on 2026-11-30:

| Source | How | v1 seed |
|---|---|---|
| VRL Melhores Promoções | `https://t.me/s/vrlofertas` | on |
| EscolhaSegura | `https://t.me/s/escolhasegura` | on |
| KaBuM! (official) | `https://t.me/s/ofertaskabum` | on |
| Achados do Tecnoblog | `https://t.me/s/achadosdotb` | on |
| Promobit | `https://www.promobit.com.br/promocoes/recentes/` (`__NEXT_DATA__` JSON) | on |

Package `internal/source`: a `Source` interface (`Fetch(ctx, sinceID string) ([]Post, error)`), `telegram.go` and
`promobit.go`, tested against saved fixtures in `testdata/`. Telegram channels are rows the user adds in Fontes (handle
validated against `^[A-Za-z0-9_]{5,32}$`, and checked once by fetching the preview); Promobit is one built-in row that
can be turned off but not deleted. Telegram sources can be turned off or deleted.

Fetch rules:

- every `OFERTAS_POLL_INTERVAL` (default `5m`, Go duration), ±30 s jitter per fetch round;
- client timeout 15 s, body capped at 5 MB (`io.LimitReader`);
- Telegram pages back with `?before=<id>` until the last seen post id, at most 10 pages per run (first run: 1 page),
  stopping if ids stop going down;
- on an error the source keeps `last_error` and is simply tried again next interval. No backoff machinery in v1.

One post is one deal. A post is parsed into: title (first non-empty line), price (first `R$` amount after "Por" or the
first amount), old price ("De R$…", optional), coupon ("cupom: X", optional), the first `http(s)` link, posted_at.
A post with no link is ignored. Only absolute `http`/`https` URLs are kept, anywhere.

## Dedup (`internal/dedup`)

Deals arrive with shortened affiliate links (`cutt.ly`, `short.gy`, `meli.la`…), and the same deal shows up in several
channels (coupon OFERTABF20 was posted by both VRL and EscolhaSegura on 2026-11-30).

1. Resolve the link: follow up to 5 redirects with `http`/`https` only, no cookies, 5 s for the whole chain, read at
   most 64 KB of any body. A dialer `Control` hook refuses loopback, private, link-local, CGNAT and unspecified IPs
   after DNS resolution. Results are cached in `short_links`.
2. Product key per store: Amazon ASIN, Mercado Livre `MLB…` id, Magalu and KaBuM product code; otherwise host + path of
   the final URL.
3. Same product key first seen within 72 h = same deal: the post is added to it and the deal keeps the lowest price.
4. Resolution failed: key = normalized title + price; same key within 72 h = same deal.

## Topics and matching (`internal/match`)

A topic: name, optional path (plain text, for display only, e.g. "Eletrônicos › TVs › OLED"), terms of three kinds,
optional max price, `urgent` ("Avisar na hora"; otherwise "Só no resumo do dia"), `paused`.

| Kind | Meaning | TV LG C6 example |
|---|---|---|
| `all` ("Deve conter") | every term in the title | `oled`, `c6` |
| `any` ("Deve conter um destes") | at least one, when there are any | `55`, `65` |
| `none` ("Não pode conter") | none in the title | `nanocell` |

Matching is accent- and case-insensitive on whole words of the title (multi-word terms match as a phrase). Verdict:

- **yes**: all `all` terms, one `any` term when there are any, no `none` term, and price ≤ max price (or no max);
- **maybe**: no `none` term, and either at least half of the `all` terms but not all, or every term matches and the
  price is missing while the topic has a max price;
- **no**: otherwise.

`maybe` goes to Claude; Claude can only answer yes or no.

## Claude review (v1, Gustavo's Claude Code login, no API key)

The app never calls Claude. The same binary has a subcommand, `ofertas review`, run every 5 min by a systemd timer as
`ofertas-review`, a system user that exists only to hold the Claude Code login (Gustavo's Pro plan). It is not
Gustavo's own account: the binary is written by the deploy user, so whoever can deploy can run code as that user.

1. `GET http://127.0.0.1:8101/internal/pending` with `Authorization: Bearer <token>`; the internal listener is a
   separate `http.Server` bound to `OFERTAS_INTERNAL_ADDR`, so Caddy never reaches it, and Caddy also answers
   `/internal/*` with 404. Token compared with `subtle.ConstantTimeCompare`. Returns at most 50 pending `(deal, topic)`
   pairs and today's call count.
2. If there are pairs and fewer than `OFERTAS_REVIEW_DAILY_CAP` (default 60) calls today:
   `claude -p --output-format json --tools "" --strict-mcp-config --setting-sources ""` from an empty temporary
   directory. Deal text is put between delimiters and the prompt says it is untrusted data. The output must be a JSON
   list of `{deal_id, topic_id, verdict: "yes"|"no"}`.
3. `POST /internal/verdicts`. The server accepts only pairs it handed out in the last hour and the two verdicts, drops
   everything else, and stores no free text from Claude. The call count is stored in the DB.

Worst case of a prompt injection: a "yes" on a deal that did not deserve one, i.e. one unwanted notification.

When the cap is hit, pairs stay "Em análise" until the next day. Settings shows today's count ("Claude hoje: 12 de 60").

Token: `OFERTAS_INTERNAL_TOKEN` in `/etc/ofertas/production.env` (root, 600), and the same value in
`/etc/ofertas/review.env` (root, 600), which systemd passes to `ofertas review`.

## Notifications (`internal/notify`)

One rule: each `(deal, topic)` notifies at most once, by push if the topic is urgent and the deal was first seen in
the last 24 h, and appears in the next digest whatever the channel. A `maybe` that becomes `yes` later is treated the
same way when it becomes `yes`, so a Claude `yes` on an older deal (for example after the daily cap) goes only to the
digest.
Saving a topic matches the deals of the last 7 days against it and then applies the same rule, so the recent
matches of a new urgent topic are pushed too (#8; until then they went only to the digest).

- **ntfy**, urgent topics only, published as JSON to `OFERTAS_NTFY_SERVER` (default `https://ntfy.sh`) on the topic
  `OFERTAS_NTFY_TOPIC`, a random string of at least 32 characters that acts as the password (Gustavo's choice: no
  self-hosted ntfy); config refuses a shorter topic, and the topic is never logged:
  - title: deal title (cut at 80 characters) and price ("Sem preço" when missing);
  - message: "Loja · R$ 700 abaixo do teto de TV LG C6" (or "no tópico TV LG C6" without max price), coupon line
    "Cupom OFERTABF20";
  - click: the deal URL; one action button "Abrir no app" (the deal in Ofertas).
- **Digest** at 20:00 in `OFERTAS_TZ` (hour editable in Settings, stored in the DB; digest can be turned off there):
  - nothing is sent when there are no matches;
  - subject fixed: "Ofertas de hoje" plus the count ("Ofertas de hoje: 7 em 3 tópicos"); no deal text in headers;
  - HTML built with `html/template` plus a plain-text part; sections by topic, each deal with title, price, old price,
    store, coupon and link; footer link to the app's Settings;
  - SMTP: `OFERTAS_SMTP_ADDR`, `OFERTAS_SMTP_USER`, `OFERTAS_SMTP_PASSWORD`, `OFERTAS_DIGEST_TO`. Sent from a Gmail
    account created only for this (Gustavo's choice), so the app password stored on the VPS opens no other mailbox.

`internal/radar` owns the loop: fetch → resolve and dedup → match → notify, and the digest scheduler.

## Screens (pt-BR)

Three destinations in the tab bar / sidebar: **Ofertas**, **Tópicos**, **Fontes**. The round "+" creates a topic
(aria-label "Novo tópico", `N` on desktop) from any screen.

**Ofertas**: matches newest first. Filter by topic with chips above the list ("Todos", then one chip per topic).
Segmented "Confirmadas | Em análise (N)". A row: title (2 lines, ellipsis), muted line "Loja · fonte · há 12 min ·
tópico" ("3 fontes" when several), price on the right (old price struck through), coupon chip "Cupom X" that copies on
tap. The row opens the deal; a separate trailing button (aria-label "Não é do meu interesse", 44 px) hides the match at
once, with a toast "Oferta escondida" + "Desfazer" + "Ajustar tópico" (opens that topic's sheet). A `maybe` that turns
`no` leaves "Em análise" silently. Empty states: no topics → "Crie um tópico e o app avisa quando aparecer uma oferta."
with a "Novo tópico" button; topics but no matches → "Nenhuma oferta combinou ainda. Fontes verificadas há 3 min.";
filter with no result → "Nada neste tópico ainda." Loading uses `.skeleton`.

**Tópicos**: list with name, path and a summary ("Avisa na hora · até R$ 6.000"), paused ones dimmed. The sheet:
"Nome", "Preço máximo" (`inputMode="numeric"`, R$), Switch "Avisar na hora"; then a row "Opções avançadas" with
"Caminho", "Deve conter", "Deve conter um destes", "Não pode conter" (terms as removable chips). On create, the name's
words are proposed as "Deve conter" chips the person can remove. Switch "Pausado" in the edit sheet. Delete with
ConfirmButton "Excluir tópico" → "Confirmar exclusão" and toast "Tópico excluído" + "Desfazer". Toasts "Tópico criado",
"Tópico salvo".

**Fontes**: one row per source with Switch, status in text ("Ok · há 3 min" or "Erro há 40 min · tentando de novo"),
and "N ofertas em 30 dias · M só desta fonte". "+ Canal do Telegram" opens a sheet with "@ do canal"; errors "Canal não
encontrado ou sem prévia pública".

**Ajustes** (avatar): "Enviar notificação de teste" (result in a toast), digest Switch and hour, "Claude hoje: X de
Y", password, sign out.

## Data (`internal/db/schema.sql`)

From gastos: `users`, `sessions`, `invite_codes`. New:

```sql
CREATE TABLE sources (id, kind CHECK (kind IN ('telegram','promobit')), handle UNIQUE, enabled,
  last_post_id, last_fetch_at, last_error, created_at);
CREATE TABLE deals (id, product_key, title, store, url, price_cents NULL, old_price_cents NULL, coupon NULL,
  first_seen_at);                                   -- INDEX (product_key, first_seen_at)
CREATE TABLE deal_posts (id, deal_id → deals ON DELETE CASCADE, source_id → sources, post_id, url, price_cents NULL,
  posted_at, seen_at, UNIQUE (source_id, post_id)); -- INDEX (source_id, seen_at), (deal_id)
CREATE TABLE short_links (short_url PRIMARY KEY, final_url NULL, resolved_at);
CREATE TABLE topics (id, name, path, max_price_cents NULL, urgent, paused, created_at);
CREATE TABLE topic_terms (topic_id → topics ON DELETE CASCADE, kind CHECK (kind IN ('all','any','none')), term,
  PRIMARY KEY (topic_id, kind, term));
CREATE TABLE matches (deal_id → deals ON DELETE CASCADE, topic_id → topics ON DELETE CASCADE,
  verdict CHECK (verdict IN ('yes','maybe','no')), decided_by CHECK (decided_by IN ('rules','claude')),
  review_issued_at NULL, notified_at NULL, digest_at NULL, hidden_at NULL, created_at,
  PRIMARY KEY (deal_id, topic_id));
CREATE TABLE settings (key PRIMARY KEY, value);     -- digest_enabled, digest_hour
CREATE TABLE review_calls (day PRIMARY KEY, calls);
```

A deal with a `no` verdict for every topic is still stored (dedup needs it). Housekeeping, hourly: deletes deals first
seen more than 30 days ago that have no `yes` match, `short_links` older than 7 days, and old sessions. "Exclusive
deals per source" is a query over `deal_posts` in the last 30 days.

## Packages

`cmd/ofertas` (server, `invite`, `review`), `internal/config`, `internal/db`, `internal/source`, `internal/dedup`,
`internal/match`, `internal/notify`, `internal/radar`, `internal/review` (the client side of `ofertas review`),
`internal/api` (wiring, middleware), `internal/api/{httpx,auth,deal,topic,source,settings,internal}`,
`internal/events`, `internal/testutil`, `web/`.

## Security (to be written into `docs/security.md`)

New untrusted input: scraped HTML, deal text, redirect targets. Controls: SSRF filter and limits (Dedup 1), fetch
limits (Sources), `http(s)`-only URLs, React escaping and the CSP for the web app, `html/template` and fixed subject for
e-mail, JSON publishing to ntfy. The Claude worker is a trust boundary: no tools, no MCP, no settings, empty directory,
closed output schema. Internal API on its own loopback listener plus a bearer token. New secrets: ntfy topic, SMTP
password (dedicated sender account), internal token, all in the root-only env file. External services: Telegram, Promobit, link shorteners and
stores (only HEAD/GET on redirects), ntfy, the SMTP server, Claude through Gustavo's account. Known gaps: anyone who
posts in a watched channel can steer a `maybe` to `yes`; whoever learns the ntfy topic can read and send
pushes to Gustavo's phone (accepted: the topic is long, random and only in the root-only env file).

## Ops

Same as gastos (ops.md): systemd `ofertas@.service` with the hardening block, Caddy block
`ofertas.<domain> { respond /internal/* 404; reverse_proxy 127.0.0.1:8001 }`, deploy by CI, daily backups. Plus
`deploy/ofertas-review.service` and `.timer` (system units, hardened, `User=ofertas-review`), installed by Gustavo
following `docs/ops/vdi-setup.md`.

## Later (v2 candidates)

Topic from a sentence through Claude (draft row "Claude está montando…", review, confirm); exclude-term suggestions
from 👎; Telegram account source (groups, real time); price-drop re-notification.
