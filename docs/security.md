# Security

A short threat model for ofertas.app: what it protects, from whom, how, and what is still open. It follows the Security section of the [v1 design](superpowers/specs/2026-11-30-ofertas-design.md).

To report a vulnerability, use GitHub's private reporting (Security > Report a vulnerability). Do not open a public issue.

## What it protects

- The account: passwords (bcrypt) and session tokens (only the SHA-256 is stored).
- What each person is interested in: their topics, and which deals matched them. Nobody sees another person's topics or matches.
- Each person's push code (their ntfy topic, which works as a password) and their digest address.
- The secrets of the server, in the root-only env file: the internal token, the SMTP password of the sending service and, for the first account only, the default ntfy topic.
- The production server and the deploy path into it.

## From whom

- Someone on the internet with no account.
- An invited person who tries to read or change another person's data, or to reach what only the administrator has.
- Whoever posts in a watched Telegram channel, or on a deal page: they control the text the app reads, and the links it follows.
- A malicious or hijacked dependency, GitHub Action or npm package.
- A coding agent with too much access to secrets on the developer's machine.

## New untrusted input

Scraped HTML, deal text and redirect targets. Controls:

- **Fetch limits** on every source: 15 second client timeout, 5 MB body cap (`io.LimitReader`), a fixed `User-Agent` (`internal/source`).
- **SSRF filter** when resolving short links (`internal/dedup`): only public global unicast addresses are dialed, checked after DNS resolution so rebinding is covered; private, loopback, link-local, CGNAT, benchmarking, reserved, NAT64 and 6to4 ranges are refused. The client ignores proxy settings, keeps no cookies, follows at most 5 redirects, only to http and https, sends only `HEAD` and `GET`, reads at most 64 KB and gives up after 5 seconds.
- **Promobit offer pages**: the hourly end check fetches only URLs under `https://www.promobit.com.br/oferta/` (`source.Promobit.OfferStatus` refuses anything else), with the same fetch limits.
- **Product photos**: kept only when https and on Telegram's CDNs or `i.promobit.com.br` (`source.ImageURL`); the digest renders images only over https. Gmail loads them through its own image proxy.
- **`http(s)` only**: a link that is not an absolute http or https URL is dropped wherever it appears.
- **The web app** escapes everything it renders (React) and runs under a strict CSP.
- **E-mail** is built with `html/template`, has a fixed subject with no deal text in the headers, and links only to http(s). It is sent through Resend's SMTP relay with an API key that can only send, so the secret on the server opens no mailbox.
- **Pushes** are published as JSON to ntfy, never assembled into a URL or a shell command, with a 10 second timeout. The server must be https (`OFERTAS_NTFY_SERVER`). Each push goes to the push code of the account that owns the topic.
- **The Claude worker is a trust boundary** (`internal/review`): `claude -p --tools "" --strict-mcp-config --setting-sources ""` from an empty directory under a private `/tmp`. Deal text is passed between delimiters, with `<` and `>` removed so it cannot close them, and the prompt says it is untrusted data. Topic names and terms are typed by a person, so they are untrusted too and sit between delimiters under the same instruction. There is no JSON schema flag: the output is constrained by filters on both sides. The worker keeps only `yes`/`no` verdicts for pairs it was given, and the server accepts only pairs it handed out in the last hour that are still `maybe`, and stores no free text from Claude.
- **The worker's account**: `ofertas review` runs as the system user `ofertas-review`, which holds only the Claude Code login, under a hardened unit (`deploy/ofertas-review.service`). It never runs as Gustavo's own account.
- **The internal API** is a separate listener on a loopback address, so Caddy never reaches it, and it checks a bearer token with `subtle.ConstantTimeCompare`. The config refuses a non-loopback `OFERTAS_INTERNAL_ADDR`. Caddy also answers 404 for `/internal/*`.

## Other controls

**HTTP** (`internal/api/server.go`, `internal/api/middleware.go`, `internal/api/auth/`, `internal/api/httpx/`)

- Security headers on every response: CSP, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, and HSTS when cookies are secure.
- CSRF: the session cookie is `SameSite=Lax` and `HttpOnly`, writes accept only JSON, and unsafe requests from another site are rejected by `Sec-Fetch-Site`.
- Login is rate-limited by IP and by e-mail (10 per 15 minutes). An unknown e-mail takes as long as a wrong password.
- JSON bodies are capped at 1 MB and reject unknown fields.
- `ReadHeaderTimeout` against slow clients.

**Authorization**

- Every data route goes through `RequireUser`.
- **Ownership.** Every query that reads or writes a topic, a match or a user setting is restricted to the caller. Another person's id gives 404, never 403, so it does not say whether the row exists. A test per route uses two users to check it. Deals are public data found once; a match is a deal seen through one topic, so it belongs to the topic's owner.
- **Administrator.** `users.is_admin` is the only role. The first account ever is the administrator (the migration marks the existing first account, and sign-up on an empty database sets it). Nothing in the API grants it: an invited account is never an administrator.
- **Listing and removing people.** `GET /api/users` and `DELETE /api/users/{id}` are for the administrator only: every request reads `users.is_admin` from the database, so taking the role away works at once, and anyone else gets 403. The list returns `id`, `name`, `email`, `is_admin` and `created_at`, and nothing else (no push code, digest address or counts). Removal answers 404 for an unknown id, 409 "Você não pode remover a si mesmo." for the caller and 409 "Não dá para remover um administrador." for any administrator, so the last administrator cannot be removed. It runs in one transaction that deletes the person's topics (their terms and matches go with them), sessions, followed sources and the invite code they signed up with, then the user row; the shared catalog of sources stays. A test lists every foreign key to `users` and `topics` and fails when a new table appears, so removal is reviewed again, and another test compares a snapshot of every table before and after. The removed person's cookie then answers 401 and signing in gives the generic "E-mail ou senha incorretos". Open tabs are notified, the removed person's included, so they meet the login. The e-mail becomes free to sign up again, which needs a new invite.
- **Pausing the fetches.** `PUT /api/collect/config` is for the administrator only: it reads `users.is_admin` from the database on every request, like the people routes, and anyone else gets 403 with nothing stored. It takes `paused` and `interval_minutes` and rejects unknown fields; the interval must be a whole number from 1 to 1440 (field error "Escolha entre 1 e 1440 minutos."), so nobody can set a busy loop or a value that overflows a duration. Both values are app-wide settings, not secrets, and `GET /api/collect` shows them to every signed-in person. They never reach a shell, a prompt or a link. A two-user test checks the 403 and that a refused request stores nothing.
- **Per-user secrets.** `GET /api/settings` returns the caller's own push code and no route returns anyone else's. The code is never logged. "Gerar novo código" in Ajustes replaces it if it leaks.
- **Invites.** Sign-up closes after the first account unless the person has an invite code. Codes are made only on the VPS (`sudo ofertas-invite`), never inside the app. Every code is unique and single-use: 12 characters of a 30-symbol alphabet, stored only as a SHA-256 hash that is the table's primary key, and consumed by one atomic `UPDATE` so concurrent sign-ups cannot reuse it. They expire (24 hours by default, at most 7 days). The fixed reusable code `OFERTAS_INVITE_CODE` is gone: if the variable is still set, the server starts, logs one warning and ignores it (the value is never kept or logged), so it opens nothing.
- **Abuse limits.** The test push, the test digest and the code rotation are limited to 3 an hour per person, each counted on its own. Sign-up has its own rate limit per IP, and login is limited as above. A person owns at most 30 topics. The rate limiters are in memory, so a restart resets them.
- **Sources are per person.** The `sources` table is a catalog (one row per channel, unique by handle) that nobody sees as a whole. What a person follows, and whether the switch is on, is a row of `user_sources`, and every source route works through the caller's own rows: listing, following, switching and unfollowing. Another person's catalog row gives 404. A person sees a channel's name, handle and fetch status only for channels they follow, and the counts on Fontes cover only those. They cannot see who else follows a channel, only that it is read once for everybody who does. A two-user test over list, follow, switch and unfollow checks this. Promobit can be switched off but not unfollowed.
- **Adding a channel.** The person types `@canal`, `canal`, `t.me/canal`, `https://t.me/canal` or `https://t.me/s/canal`. The server reduces it to a handle of 5 to 32 letters, digits and underscores (bots and anything with a path, a port, a query or another host are refused, and so are invite links and WhatsApp links, each with its own message) and builds the address itself: the host is the constant `https://t.me`, never taken from what was typed. The channel's preview `https://t.me/s/<handle>` is read once and must show at least one post. The request refuses a redirect to any other host. Everything it returns is untrusted, like any scraped page.
- **Source limits.** A person adds at most 10 new channels an hour (429; in memory, so a restart resets it), follows at most 15 channels, Promobit included (409), and the catalog holds at most 200 channels (409). A channel the app already has needs no read and does not count against the hourly limit.
- **The ToS and the Claude cap are unchanged.** The Claude review, its daily cap and the Pro plan login risk accepted in `docs/decisions.md` are shared by all accounts as before. More channels followed means more deals to review, and the cap bounds that.
- **First deploy on an empty database.** As always, the first visitor who signs up becomes the administrator, so open the app and create the account right after the first deploy. At the next start, `SeedAdmin` copies `OFERTAS_DIGEST_TO` (and `OFERTAS_NTFY_TOPIC`) into that account. On a fresh install sign-up gives the first account a random push code; the env topic reaches only an account that already exists (the upgrade path).
- **The digest address is typed by the person and not verified.** It is checked with `net/mail` (one address, at most 254 characters, no line breaks) and only the address is stored. The mail content is the app's own template, and the limits above bound what a wrong address can cost.

**Data**

- SQLite on the server, with daily local backups.
- Schema changes are in-place migrations, with a copy of the database saved before the first one runs.

**Supply chain** (OWASP Top 10 2025, A03)

- Every GitHub Action is pinned to a commit SHA. Workflows default to `contents: read`. Checkouts do not keep the token.
- zizmor audits the workflows, CodeQL scans Go and TypeScript, golangci-lint runs gosec, `govulncheck` and `npm audit` run on every push.
- npm install scripts are off, and no dependency version younger than 7 days is taken (`web/.npmrc`, Dependabot cooldown). Dependabot security updates are on.
- The release binary is built without a dependency cache.
- Deploys need the `production` environment, and only master deploys.
- GitHub secret scanning and push protection are on.

**Development machine**

- `.claude/settings.json` denies coding agents read access to `.env` files, keys, `data/` and database copies, and denies `sudo`.

## Known gaps

- **Claude on a plan login, for several people.** The Claude review runs `claude -p` on Gustavo's Pro plan login from a timer. Anthropic's Consumer Terms (section 3, item 7) forbid accessing the services by automated means except via an API key or where explicitly permitted, and the Claude Code legal page does not allow routing other people's requests through a plan login. Gustavo decided on 2026-11-30 to keep the plan login for invited users anyway and accepted the risk on his Claude account (see `docs/decisions.md`). What limits the harm: the calls stay capped at `OFERTAS_REVIEW_DAILY_CAP` a day for the whole app; each batch holds the pairs of one owner only, so topic text written by one person cannot steer another person's pairs; and each person has at most 30 topics; and the topic names and terms are untrusted input, delimited like the deal text. The switch to an API key is `ANTHROPIC_API_KEY` in `/etc/ofertas/review.env` plus `claude auth logout`; only the env file changes.
- **Rate-limit counters follow a user id, in memory, and SQLite can reuse an id.** The limits of Ajustes (test push, test digest, code rotation) and the digest retry wait are kept per user id until a restart or until the hour passes. Without `AUTOINCREMENT`, SQLite can give a removed person's id to a later account, which then inherits what is left of the old counter. The digest wait is forgotten as soon as its user is not loaded; the settings counters are not, because a schema change is out of proportion for at most a few refused test sends for one hour.
- **The daily review cap is shared.** The 60 calls (`OFERTAS_REVIEW_DAILY_CAP`) are for the whole app, so one person can still use them up, even with the 30-topic limit. A share per person is future work.
- **E-mail addresses are not verified.** That covers the digest address and the e-mail used at sign-up: the digest is on by default and goes to the sign-up address, so a person could sign up with someone else's address. At most a few mails an hour (the test limit and the daily digest), from the app's own template.
- **Claude Code's error text can reach the worker's journal.** A message such as a usage-limit notice appears in `journalctl -u ofertas-review`.
- **ntfy.sh limits anonymous publishing per IP**, and every person's pushes leave from the same server IP, so the limit is shared. If it bites, the answer is a self-hosted ntfy server (`OFERTAS_NTFY_SERVER`).
- **Push batch limits.** One push round sends at most 20 pushes and at most 5 to one owner, so an owner whose pushes keep failing cannot hold back the others; a person with many new matches waits a few rounds.
- Anyone who posts in a watched channel can steer a `maybe` to `yes`, and so cause one unwanted notification. That is the worst case of a prompt injection, and it is accepted.
- Whoever learns a person's push code can read their pushes and send pushes to their phone. Accepted: the code is long and random, shown only to its owner, and can be rotated. The first account's default topic is also in the root-only env file.
- Whoever can deploy (the CI deploy key, or a compromised dependency or action that reaches the build) can run code as `ofertas-review`, and so use the Claude login it holds. The unit is hardened and the user owns nothing else.
- **The radar's regular fetch follows redirects of a followed channel.** Only the one-time check of a new channel refuses a redirect to another host. Accepted for now; the fetch reads untrusted pages as data and never runs them.
- **Switch toggles are not rate limited.** A person can switch a source on and off as often as they like, and each switch on rematches their topics. Accepted for now.
- **A person can infer whether a channel is already in the catalog.** A known channel is added faster, costs none of the 10 adds an hour, and shows its fetch time moving while the person's own switch is off. The catalog has no names a person can read, but this one bit leaks.
- **The add limiter is in memory.** The 10 adds an hour per person reset when the app restarts.
- A source that changes its page layout stops producing deals until the parser is updated. The Fontes screen shows the error.

## When to update this file

When a change adds a new kind of data, a new external service, a new way in (route, upload, webhook), or a new secret.
