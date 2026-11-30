# Security

A short threat model for ofertas.app: what it protects, from whom, how, and what is still open. It is rewritten from the Security section of the [v1 design](superpowers/specs/2026-11-30-ofertas-design.md). Parts that belong to later tasks of the plan (the internal listener, the Claude review, ntfy and the digest) are marked *planned* and become *in place* when they ship.

To report a vulnerability, use GitHub's private reporting (Security > Report a vulnerability). Do not open a public issue.

## What it protects

- The account: passwords (bcrypt) and session tokens (only the SHA-256 is stored).
- What the person is interested in: the topics, and which deals matched them.
- The secrets of the server, all in the root-only env file: the internal token, the ntfy topic and the SMTP password of a mailbox made only for this app (*planned*).
- The production server and the deploy path into it.

## From whom

- Someone on the internet with no account.
- Whoever posts in a watched Telegram channel, or on a deal page: they control the text the app reads, and the links it follows.
- A malicious or hijacked dependency, GitHub Action or npm package.
- A coding agent with too much access to secrets on the developer's machine.

## New untrusted input

Scraped HTML, deal text and redirect targets. Controls:

- **Fetch limits** on every source: 15 second client timeout, 5 MB body cap (`io.LimitReader`), a fixed `User-Agent` (*planned*, `internal/source`).
- **SSRF filter** when resolving short links: loopback, private (RFC 1918, `fc00::/7`), link-local, CGNAT, unspecified and multicast addresses are refused at dial time, redirects are capped at 5 and limited to http and https, and only `HEAD` and `GET` are sent (*planned*, `internal/dedup`).
- **`http(s)` only**: a link that is not an absolute http or https URL is dropped wherever it appears.
- **The web app** escapes everything it renders (React) and runs under a strict CSP.
- **E-mail** is built with `html/template`, has a fixed subject with no deal text in the headers, and links only to http(s) (*planned*).
- **Pushes** are published as JSON to ntfy, never assembled into a URL or a shell command (*planned*).
- **The Claude worker is a trust boundary**: no tools, no MCP, no settings, an empty working directory and a closed output schema. Deal text is passed between delimiters and the prompt says it is untrusted data. The server accepts only the ids it handed out in the last hour and the two verdicts `yes` and `no`, and stores no free text from Claude (*planned*).
- **The internal API** is a separate listener on a loopback address, so Caddy never reaches it, and it checks a bearer token with `subtle.ConstantTimeCompare`. Caddy also answers 404 for `/internal/*` (*planned*).

## Controls in place (from the skeleton)

**HTTP** (`internal/api/server.go`, `internal/api/middleware.go`, `internal/api/auth/`, `internal/api/httpx/`)

- Security headers on every response: CSP, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, and HSTS when cookies are secure.
- CSRF: the session cookie is `SameSite=Lax` and `HttpOnly`, writes accept only JSON, and unsafe requests from another site are rejected by `Sec-Fetch-Site`.
- Login is rate-limited by IP and by e-mail (10 per 15 minutes). An unknown e-mail takes as long as a wrong password.
- JSON bodies are capped at 1 MB and reject unknown fields.
- `ReadHeaderTimeout` against slow clients.

**Authorization**

- Every data route goes through `RequireUser`. The app is personal: there are no wallets or roles.
- Sign-up closes after the first user unless there is an invite code. Codes are single-use and stored hashed.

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

- Anyone who posts in a watched channel can steer a `maybe` to `yes`, and so cause one unwanted notification. That is the worst case of a prompt injection, and it is accepted.
- Whoever learns the ntfy topic can read the pushes and send pushes to Gustavo's phone. Accepted: the topic is long, random and only in the root-only env file.
- A source that changes its page layout stops producing deals until the parser is updated. The Fontes screen shows the error.

## When to update this file

When a change adds a new kind of data, a new external service, a new way in (route, upload, webhook), or a new secret.
