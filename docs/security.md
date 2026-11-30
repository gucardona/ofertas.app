# Security

A short threat model for ofertas.app: what it protects, from whom, how, and what is still open. It follows the Security section of the [v1 design](superpowers/specs/2026-11-30-ofertas-design.md).

To report a vulnerability, use GitHub's private reporting (Security > Report a vulnerability). Do not open a public issue.

## What it protects

- The account: passwords (bcrypt) and session tokens (only the SHA-256 is stored).
- What the person is interested in: the topics, and which deals matched them.
- The secrets of the server, all in the root-only env file: the internal token, the ntfy topic and the SMTP password of a mailbox made only for this app.
- The production server and the deploy path into it.

## From whom

- Someone on the internet with no account.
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
- **Pushes** are published as JSON to ntfy, never assembled into a URL or a shell command, with a 10 second timeout. The server must be https (`OFERTAS_NTFY_SERVER`).
- **The Claude worker is a trust boundary** (`internal/review`): `claude -p --tools "" --strict-mcp-config --setting-sources ""` from an empty directory under a private `/tmp`. Deal text is passed between delimiters, with `<` and `>` removed so it cannot close them, and the prompt says it is untrusted data. There is no JSON schema flag: the output is constrained by filters on both sides. The worker keeps only `yes`/`no` verdicts for pairs it was given, and the server accepts only pairs it handed out in the last hour that are still `maybe`, and stores no free text from Claude.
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

- Every data route goes through `RequireUser`. The app is personal: there are no wallets or roles.
- Sign-up closes after the first user unless there is an invite code. Codes are single-use and stored hashed. A fixed reusable code in the environment (`OFERTAS_INVITE_CODE`) is not accepted: the server refuses to start with it.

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

- The Claude review runs `claude -p` on Gustavo's Pro plan login from a timer. Anthropic's Consumer Terms (section 3, item 7) forbid accessing the services by automated means except via an API key or where explicitly permitted, so this is at best a gray area and the risk is on Gustavo's Claude account. Accepted by Gustavo on 2026-11-30 for this single-user app; never extend it to other users. The calls come out of the plan's usage limits, capped at `OFERTAS_REVIEW_DAILY_CAP` a day. The compliant switch is an API key in `/etc/ofertas/review.env` (see `docs/decisions.md`).

- Anyone who posts in a watched channel can steer a `maybe` to `yes`, and so cause one unwanted notification. That is the worst case of a prompt injection, and it is accepted.
- Whoever learns the ntfy topic can read the pushes and send pushes to Gustavo's phone. Accepted: the topic is long, random and only in the root-only env file.
- Whoever can deploy (the CI deploy key, or a compromised dependency or action that reaches the build) can run code as `ofertas-review`, and so use the Claude login it holds. The unit is hardened and the user owns nothing else.
- A source that changes its page layout stops producing deals until the parser is updated. The Fontes screen shows the error.

## When to update this file

When a change adds a new kind of data, a new external service, a new way in (route, upload, webhook), or a new secret.
