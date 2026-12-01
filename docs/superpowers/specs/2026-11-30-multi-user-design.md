# Invited users — design

Issue: #25. Decided by Gustavo on 2026-11-30: open the app to more people, by invitation only; Claude stays as it is
(his Pro plan login); **each person follows their own sources**; invites stay as they are, generated on the VPS with
`sudo ofertas-invite`, and every invite code is unique and single-use. Revised the same day after the architect,
security and ux reviews.

## What is shared and what is not

| Shared by everyone | Per user |
|---|---|
| The catalog of channels (a channel followed by several people is stored and read once), the fetch loop, deals and their posts, the end check, housekeeping, the Claude review and its daily cap, the ntfy server and the sending domain | The sources a person follows; topics, and with them the matches, hidden and manual decisions and "Em análise"; the digest (address, hour, switch, last sent); the push code; the account |

A deal is public data found once. A match is a deal seen through one topic, so it belongs to the topic's owner, and it
exists only for deals that came from a source the owner follows.

## Roles

- `users.is_admin` is the only check. Nothing in the API writes it except sign-up: the **first account ever** (sign-up
  in `open` mode, the database has no users) is the administrator. The migration marks the existing first account.
  An invited account is never an administrator.
- Only the administrator lists and removes people (stage 3). The role no longer touches sources.
- Everyone: their own sources, topics, deals and settings; "Buscar agora" (one manual round a minute for the whole app).

## Data (migration `0005_users.sql`)

```sql
ALTER TABLE users ADD COLUMN is_admin INTEGER NOT NULL DEFAULT 0 CHECK (is_admin IN (0,1));
ALTER TABLE users ADD COLUMN push_topic TEXT;                           -- random secret; NULL = no pushes
ALTER TABLE users ADD COLUMN digest_to TEXT NOT NULL DEFAULT '';        -- '' = the account's e-mail
ALTER TABLE users ADD COLUMN digest_enabled INTEGER NOT NULL DEFAULT 1 CHECK (digest_enabled IN (0,1));
ALTER TABLE users ADD COLUMN digest_hour INTEGER NOT NULL DEFAULT 20 CHECK (digest_hour BETWEEN 0 AND 23);
ALTER TABLE users ADD COLUMN digest_last_sent TEXT NOT NULL DEFAULT '';  -- local date 'YYYY-MM-DD'
ALTER TABLE topics ADD COLUMN user_id INTEGER REFERENCES users(id) ON DELETE CASCADE;
CREATE INDEX topics_user ON topics(user_id);
UPDATE users SET is_admin = 1 WHERE id = (SELECT MIN(id) FROM users);
UPDATE topics SET user_id = (SELECT MIN(id) FROM users) WHERE user_id IS NULL;
UPDATE users SET
  digest_enabled = COALESCE((SELECT value FROM settings WHERE key = 'digest_enabled'), '1') = '1',
  digest_hour = COALESCE((SELECT CASE WHEN CAST(value AS INTEGER) BETWEEN 0 AND 23 THEN CAST(value AS INTEGER) ELSE 20 END
                          FROM settings WHERE key = 'digest_hour'), 20),
  digest_last_sent = COALESCE((SELECT value FROM settings WHERE key = 'digest_last_sent'), '')
 WHERE is_admin = 1;
DELETE FROM settings WHERE key IN ('digest_enabled', 'digest_hour', 'digest_last_sent');
```

The API always sets `topics.user_id`; SQLite cannot add a NOT NULL foreign key column to a table with rows, so the
column stays nullable in the schema and is never NULL in practice (a test asserts no route can create one). Deleting a
user cascades to their sessions and topics, and through topics to their matches.

On a fresh database the migration changes nothing (no rows), so the first sign-up sets `is_admin = 1` itself.

**Rollback.** The previous binary refuses a database whose `user_version` is newer than it knows, so it cannot run on
version 5. The way back is to restore `<db>.pre-v4.bak` (saved by `db.Open` before migrating), which loses every
account, topic and deal written after the deploy; or, with no other accounts yet, run
`DROP INDEX topics_user; ALTER TABLE topics DROP COLUMN user_id;` and the five `ALTER TABLE users DROP COLUMN …`, then
`PRAGMA user_version = 4`, and deploy the previous release. The rollback header goes in the migration file.

### The first account's notifications

`OFERTAS_NTFY_TOPIC` and `OFERTAS_DIGEST_TO` become defaults **for the first account only, copied once**: at start, if
the setting `admin_seeded` is absent, the administrator's `push_topic` and `digest_to` are filled from them (when set)
and `admin_seeded` is written. Turning pushes off later (NULL) is not undone by a restart. `OFERTAS_NTFY_SERVER` and the
`OFERTAS_SMTP_*` sender stay global.

### Every new account

Sign-up creates the person's `push_topic` (32 random bytes, URL-safe base64, about 43 characters). `digest_to` stays
empty, so the digest goes to the e-mail they signed up with; they can set another in Ajustes. The address is checked
with `net/mail` (one address, no display name, at most 254 characters, no line breaks) and only `addr.Address` is stored.

## Per-user sources (migration `0006_user_sources.sql`)

The `sources` table becomes a catalog (unique by handle, as now); who follows what is a new table:

```sql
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
```

`sources.enabled` is no longer read; whether a source is fetched is derived: **at least one person follows it with the
switch on**. A new account follows the `is_default` sources (the five that ship), so someone invited has something
to match from the first minute, and can turn any of them off, or follow others. The rollback header says: restore
`<db>.pre-v5.bak`, or `DROP TABLE user_sources; ALTER TABLE sources DROP COLUMN is_default; PRAGMA user_version = 5`.

How it changes the radar:
- The loop fetches the catalog sources with at least one enabled follower, once each.
- A post from source S is matched only against the topics of people who follow S with the switch on. A deal first seen
  through one person's source and posted later by another's becomes a match for the second person when that post is read.
- `Rematch(topic)` considers only deals with a post from a source the topic's owner follows, and a person who starts
  following a source gets their topics rematched against its recent deals (the usual push rules apply).
- Turning a source off or unfollowing it keeps the matches already made (history) and creates no new ones.
- The per-source numbers on Fontes ("N ofertas em 30 dias · M só desta fonte") count over the sources the person follows.

Routes: `GET /api/sources` returns the caller's sources and their status (the status of a catalog row is shared);
`POST /api/sources` follows a channel (creating the catalog row if it is new); `PUT /api/sources/{id}` switches it for the
caller; `DELETE /api/sources/{id}` unfollows it. Promobit can be switched off but not unfollowed. A person never sees
the sources somebody else follows.

### What can be added

Only **public Telegram channels that show a preview on the web**: the page `https://t.me/s/<canal>` lists their posts.
The field accepts `@canal`, `canal`, `t.me/canal`, `https://t.me/canal` and `https://t.me/s/canal`. When a channel is added
the app reads its preview once; it must show at least one post. Not accepted, each with its own message:

| What the person typed | Message |
|---|---|
| a group or a private chat (no preview) | "Canal não encontrado ou sem prévia pública. Só canais públicos funcionam." |
| an invite link (`t.me/+…`, `t.me/joinchat/…`) | "Links de convite são de grupos privados. Só canais públicos com prévia na web funcionam." |
| a WhatsApp link (`wa.me`, `chat.whatsapp.com`, `whatsapp.com/channel`) | "O WhatsApp não é suportado. Procure o mesmo canal no Telegram." |
| a bot, a user, or a handle that is not 5 to 32 letters, digits and underscores | "Informe o nome de um canal público do Telegram, como @nomedocanal." |
| any other site | the same message as the line above |
| one already followed | "Você já segue este canal." |

## Notification seams (what changes in the code)

- `notify.Ntfy` is built from `OFERTAS_NTFY_SERVER` alone, and `Send(ctx, topic, push)` takes the destination. Pushes are
  on whenever the server is configured; a user with no `push_topic` simply gets none.
- `notify.Mailer.Send(to, subject, html, text)` takes the recipient. The digest is on whenever `OFERTAS_SMTP_ADDR`,
  `OFERTAS_SMTP_USER`, `OFERTAS_SMTP_PASSWORD` are set; `OFERTAS_DIGEST_TO` becomes optional (the first account's default).
- `radar.Pusher` and `radar.Mailer` follow; `settings` uses the same.
- Failure isolation: `NotifyPending` skips the rest of an owner's rows after a failed push and goes on with the others;
  `DigestLoop` keeps a retry time **per user**, so one rejected address delays only that person.
- The digest runs per user at their own hour with only their matches (`digestData(ctx, userID, now)`), and marks their
  `digest_last_sent`. `SendTestDigest` and the test push act on the caller.

## Scoping, route by route

Every query that reads or writes a topic, a match or a user setting is restricted to the caller. The exact predicates:

| Statement | Predicate added |
|---|---|
| topics: list, get, update, delete (`topic.go`) | `AND user_id = ?` (another user's id gives 404, never 403) |
| topics: create | `user_id = <caller>` |
| deals list, its `?topic=` filter and `review_count` (`deal.go`) | `AND t.user_id = ?` |
| hide, unhide, decide, undecide (`deal.go`) | `AND topic_id IN (SELECT id FROM topics WHERE user_id = ?)` |
| settings get/put, ntfy test, digest test, rotate code | the caller's `users` row |
| `Rematch`, `loadTopics` | stay global (the radar); the topic handler checks ownership before calling them |
| sources: list, follow, switch, unfollow | rows of `user_sources` where `user_id = <caller>` (another person's catalog row gives 404) |
| `/internal/*`, housekeeping, `CheckEnded`, `review_*`, `NotifyAll`/`OnChange` | shared, no change |

`GET /api/me` returns `is_admin`. `GET /api/settings` returns the caller's own `push_topic` and the ntfy server; no other
route returns anyone's `push_topic`. Source changes notify every user's open tabs (`NotifyAll`), not only the caller's.

## Abuse limits

- `POST /api/settings/digest-test`, `ntfy-test` and the rotate action: 3 per hour per user (`httpx.RateLimiter`).
- Adding a channel: 10 a hour per person, 15 followed channels per person and 200 channels in the app.
- Sign-up keeps its rate limit.

## Invites: every code unique and single-use

A code is 12 characters of a 30-symbol alphabet (about 59 bits), stored only as a SHA-256 hash that is the table's
**primary key**, so two invites can never be the same. `CreateInvite` retries with a new code if an insert ever collides.
A code is consumed by one atomic `UPDATE … WHERE code_hash = ? AND used_at IS NULL AND expires_at > ?`, so a code makes
exactly one account even under concurrent sign-ups (tested with two at once). `OFERTAS_INVITE_CODE`, a fixed code that
anyone holding it could reuse, is **removed**: config ignores it, logs one warning and says to use `sudo ofertas-invite`.
Invites are still made only on the VPS, never inside the app, and an invited account is never an administrator.

## Claude

Unchanged in what it uses: the worker, the daily cap (global, 60) and the Pro plan login. Two changes that follow from
several people sharing it:

- **One owner per batch.** `/internal/pending` takes the owner of the oldest waiting pair and returns up to 50 pairs of
  that owner only, so the next pass serves whoever waited longest. A broad topic cannot starve the others, and a topic
  name written by one person can only influence the answers about that person's own pairs.
- **Prompt wording.** Topic names and terms are untrusted input typed by a person, as the deal text is untrusted input
  copied from the internet; both stay between delimiters with the existing instruction.

Anthropic's Consumer Terms (section 3, item 7) forbid automated access except through an API key or where explicitly
permitted, and the Claude Code legal page says routing requests "through Free, Pro, Max, or Ultra plan credentials on
behalf of their users" is not permitted. Gustavo chose on 2026-11-30 to keep the plan login for invited users anyway and
accepted that risk on his account. It is written in `docs/decisions.md` and `docs/security.md`; the switch to an API key
(`ANTHROPIC_API_KEY` in `/etc/ofertas/review.env`, `claude auth logout`) changes only the env file.

## Screens (pt-BR)

Words: "pessoas", "convite", "administrador" (a tag); never "usuário" in the UI. The push code is called "código de
notificação" so it is not confused with Tópicos.

**Ajustes**, in three groups with `.sec` headings: **Conta** (name, e-mail, password, theme, sign out),
**Notificações** and, for the administrator only, **Administração** (stage 3).

Notificações:
- "Notificações no celular": steps in text (1. instale o app ntfy, Android ou iPhone. 2. Toque em + e em "Usar outro
  servidor". 3. Servidor: `<server>`. 4. Código: `<code>`), the code masked with "Mostrar", copy buttons for the server
  and the code, a link "Abrir no app ntfy" (`ntfys://<server>/<code>`), "Gerar novo código" (two-step), and
  "Enviar notificação de teste" with "Se não chegou, confira o servidor e o código." No QR code (it would be a new
  dependency, and it does not help on the phone that shows it). When `push_topic` is NULL: a button "Ativar".
- "E-mail do resumo": the field shows the account e-mail as placeholder, with "Vazio = usa o e-mail da conta"; toast "E-mail do resumo salvo";
  an invalid address is told under the field. The resumo switch, hour and "Enviar resumo de teste" (whose toast names the address).
- "Consultas do app hoje: x de y" (it is shared, so it is not worded as the person's own quota).

**Fontes**: each person's own list. At the top, a short "Como funciona" block, always visible:
- "Você escolhe de quais canais quer receber ofertas. Cada canal é lido a cada poucos minutos, e as ofertas dele só são comparadas com os seus tópicos."
- "Se outras pessoas seguem o mesmo canal, ele é lido uma vez só."
- "Dá para seguir até 15 canais."

and, in the "Adicionar canal" sheet, "O que pode adicionar": "Canais públicos do Telegram que mostram uma prévia na web (a página t.me/s/nomedocanal lista as postagens). Aceita @nomedocanal ou o link t.me/nomedocanal." and "Não funcionam: grupos e conversas privadas, links de convite (t.me/+…), WhatsApp e sites." Each row keeps its switch, "Ok · há 3 min" / "Erro …", and the counts; Promobit has no delete.

**After sign-up** the person lands on Ofertas, whose empty state already says "Crie um tópico e o app avisa quando
aparecer uma oferta." with a "Novo tópico" button.

**Pessoas** (administrator, stage 3): rows with name, e-mail and an "administrador" tag; your own row says "Você" and
has no Remover; "Remover" then "Confirmar remoção", with "Remove também os tópicos e o histórico. Não dá para desfazer."
and an `aria-label` that names the person; empty, loading and error states; toast "Pessoa removida". Removal runs in one
transaction with the check that it is not the caller, then notifies that person's open tabs so they go to the login. A
removed person who tries to sign in sees the generic "e-mail ou senha incorretos".

## Security

- Authorization is by ownership in every query, tested per route with two users (the other's id gives 404).
- The push code is a secret per user (32 random bytes), returned only to its owner, never logged and never listed for
  the administrator. "Gerar novo código" rotates it if it leaks.
- The digest address is user-typed and not verified; the limits above bound what it can be used for, and the mail
  content is the app's own template with deal text escaped.
- Removing a user ends their sessions and open streams.
- Adding a channel makes the server read `https://t.me/s/<handle>`, a fixed host with a handle checked against `^[A-Za-z0-9_]{5,32}$`, so there is no SSRF; the caps above bound the work one person can add.
- Known gaps: the address is not verified (a person could point their digest at someone else's address, a few mails an
  hour at most); the anonymous publish limit of ntfy.sh per IP may be shared by everyone's pushes (a self-hosted ntfy
  server is the answer if it bites); Claude on the plan login (above).
- `docs/security.md` is rewritten for it: ownership and the administrator role instead of "personal, no roles", the
  per-user secrets, topic names as untrusted input, the removed reusable invite code, and Gustavo's decision with its date.

## Stages

1. **Stage 1 (PR A), migration 0005:** users and topics, sign-up (administrator, push code, no reusable invite code),
   ownership scoping, per-user digest and pushes, the Claude batch by owner, the Ajustes rows. Sources are still shared
   at this stage (everyone reads the same list), which is fine while only Gustavo has an account.
2. **Stage 2 (PR B), migration 0006:** per-user sources, the rewritten Fontes screen with "Como funciona" and "O que pode
   adicionar", the new radar matching rule.
3. **Stage 3 (PR C):** "Pessoas" (list and remove), `GET/DELETE /api/users`.

Nobody besides Gustavo should be invited until stage 2 is deployed, since until then a new account would share his sources.

Out of scope: per-user fetch now limits, per-user Claude caps, password reset, e-mail verification, deleting channels nobody follows from the catalog, a QR code.
