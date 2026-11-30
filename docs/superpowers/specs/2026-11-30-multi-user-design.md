# Invited users — design

Issue: #25. Decided by Gustavo on 2026-11-30: open the app to more people, by invitation only; Claude stays as it is
(his Pro plan login); only he manages the sources; invites are generated inside the app.

## What is shared and what is not

| Shared by everyone | Per user |
|---|---|
| Sources (the channels and Promobit), the fetch loop, deals and their posts, the end check, the Claude review and its daily cap | Topics, and with them the matches, hidden and manual decisions, "Em análise"; the digest (address, hour, switch, last sent); the ntfy topic; the account |

A deal is public data found once. A match is a deal seen through one topic, so it belongs to the topic's owner.

## Roles

- The first account (lowest id) is the **administrator**. `users.is_admin`.
- Only the administrator: adds, turns off or deletes a source; generates invites; lists and removes people.
- Everyone else: their own topics, deals, settings; the fetch now button (still one manual round a minute for the whole app); the
  sources screen read-only, to see the status of each source.

## Data (migration `0005_users.sql`)

```sql
ALTER TABLE users ADD COLUMN is_admin INTEGER NOT NULL DEFAULT 0 CHECK (is_admin IN (0,1));
ALTER TABLE users ADD COLUMN ntfy_topic TEXT;                  -- random, ≥32 characters; NULL = no pushes
ALTER TABLE users ADD COLUMN digest_to TEXT NOT NULL DEFAULT '';          -- '' = the account's e-mail
ALTER TABLE users ADD COLUMN digest_enabled INTEGER NOT NULL DEFAULT 1 CHECK (digest_enabled IN (0,1));
ALTER TABLE users ADD COLUMN digest_hour INTEGER NOT NULL DEFAULT 20 CHECK (digest_hour BETWEEN 0 AND 23);
ALTER TABLE users ADD COLUMN digest_last_sent TEXT NOT NULL DEFAULT '';   -- local date 'YYYY-MM-DD'
ALTER TABLE topics ADD COLUMN user_id INTEGER REFERENCES users(id) ON DELETE CASCADE;
CREATE INDEX topics_user ON topics(user_id);
-- the existing data is the first account's
UPDATE users SET is_admin = 1 WHERE id = (SELECT MIN(id) FROM users);
UPDATE topics SET user_id = (SELECT MIN(id) FROM users) WHERE user_id IS NULL;
UPDATE users SET digest_enabled = COALESCE((SELECT value FROM settings WHERE key = 'digest_enabled'), '1') = '1',
                 digest_hour = COALESCE((SELECT CAST(value AS INTEGER) FROM settings WHERE key = 'digest_hour'), 20),
                 digest_last_sent = COALESCE((SELECT value FROM settings WHERE key = 'digest_last_sent'), '')
 WHERE is_admin = 1;
DELETE FROM settings WHERE key IN ('digest_enabled', 'digest_hour', 'digest_last_sent');
```

A topic with a NULL `user_id` cannot happen after the migration and the API never creates one (SQLite cannot add a NOT
NULL column with a foreign key to an existing table; the API and a `CHECK` in code paths enforce it). Deleting a user
deletes their topics, and with them their matches (`ON DELETE CASCADE`). A fresh database has no topics, so nothing
else changes there. Rollback: restore `<db>.pre-v4.bak` (the columns are additive; the old binary ignores them but
would show every topic to everyone, so a rollback with more than one account must restore the copy and remove the new
accounts).

### The first account's notifications

At start, if the administrator has no `ntfy_topic` and `OFERTAS_NTFY_TOPIC` is set, the topic is copied to the
administrator; if their `digest_to` is empty and `OFERTAS_DIGEST_TO` is set, it is copied too. After that the two
variables are only the defaults for the first account. `OFERTAS_NTFY_SERVER` and the `OFERTAS_SMTP_*` sender stay
global: one ntfy server, one sending domain.

### Every new account

On sign-up the app creates the person's `ntfy_topic`: 32 random bytes in URL-safe base64 (about 43 characters), shown
in Ajustes with how to subscribe. `digest_to` stays empty, so the digest goes to the e-mail they signed up with.
Changing the address is allowed in Ajustes ("E-mail do resumo"). The address is not verified: an invite is the trust,
and the digest only goes where its owner typed.

## Scoping, route by route

Every query that reads or writes a topic, a match or a setting filters by `UserIDFrom(ctx)`. The routes:

| Route | Rule |
|---|---|
| `GET/POST /api/topics`, `PUT/DELETE /api/topics/{id}` | own topics only; another user's id answers 404 (never 403, so ids do not leak) |
| `GET /api/deals`, `POST /api/matches/hide|unhide|decide|undecide` | joined through `topics.user_id = me` |
| `GET /api/review` | the shared state of Claude; the calls counter and cap are global and shown to everyone |
| `GET/PUT /api/settings`, `POST /api/settings/ntfy-test`, `POST /api/settings/digest-test` | the user's own digest settings, address and ntfy topic |
| `GET /api/sources` | everyone; `POST/PUT/DELETE /api/sources…` administrator only (403) |
| `POST /api/collect/run` | everyone, with the global one-minute limit |
| `POST /api/invites` (new), `GET/DELETE /api/users…` (new) | administrator only |
| `/internal/*` | unchanged: a pair is `(deal, topic)`, the worker is not a user |

The radar loops over every topic of every user. Pushes go to `topic.owner.ntfy_topic`; the digest runs per user at
their hour, with only their matches, to their address, and marks their `digest_last_sent`. The test buttons act on the
caller.

## Invites inside the app

`POST /api/invites` (administrator) creates a single-use code valid for 3 days with the existing `CreateInvite` and
returns `{url, expires_at}` with `url = <OFERTAS_PUBLIC_URL>/entrar?convite=<code>`. The sign-up screen reads
`?convite=` and fills the invite field. In Ajustes, "Convidar alguém" shows the link once with a copy button; the code
is stored only as a hash, so it cannot be shown again. The `sudo ofertas-invite` command stays. The existing rule stays:
nobody can sign up without a valid code once there is a first account.

## People (administrator)

Ajustes → "Pessoas": the accounts (name, e-mail, "administrador" tag) and a two-step "Remover" for the others
(ConfirmButton). Removing a person deletes their sessions, topics and matches and cannot be undone; the administrator
cannot remove themselves or the last administrator.

## Claude

Unchanged: the worker, the daily cap (global, 60) and the Pro plan login. The pending batch now holds topics of several
people, which is fine: deals are public and the worker is internal. Anthropic's Consumer Terms (section 3, item 7) forbid
automated access except through an API key or where explicitly permitted, and the Claude Code legal page says routing
requests "through Free, Pro, Max, or Ultra plan credentials on behalf of their users" is not permitted. Gustavo chose on
2026-11-30 to keep the plan login for invited users anyway and accepted that risk on his account. It is written in
`docs/decisions.md` and `docs/security.md`, and the switch to an API key (`ANTHROPIC_API_KEY` in
`/etc/ofertas/review.env`, `claude auth logout`) changes only the env file.

## Screens (pt-BR)

- Ajustes gains "Seu e-mail do resumo", "Notificações no celular" (the ntfy topic with a copy button and one line on how
  to subscribe) and, for the administrator, "Convidar alguém" and "Pessoas".
- Fontes for a non-administrator: the same list without switches, "Adicionar canal" or delete; a line says "Só o
  administrador gerencia as fontes."
- Nothing else changes for the person using it.

## Security

- Authorization is by ownership in every query, tested per route with two users (the other's id gives 404).
- The ntfy topic is a secret per user (32 random bytes); it is shown only to its owner, never logged.
- Invites are single-use, hashed, short-lived; links are generated by the administrator only.
- Removing a user ends their sessions.
- Known gaps: the digest address is not verified; a user can make the app send the digest to any address (one e-mail a
  day each, from the sending domain): acceptable between people who were invited; Claude on the plan login (above).

## Out of scope

Per-user fetch now limits, per-user Claude caps, password reset, e-mail verification, per-user sources.
