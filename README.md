**English** · [Português](README.pt-BR.md)

# ofertas.app

A deal radar for a few invited people. It reads public deal sources, matches each deal against your topics and tells you only about what matches: a push right away for urgent topics, a daily e-mail digest, and the web app. One Go binary serves the API and the web app, and the data lives in a single SQLite file.

The first version is being built from the [v1 design](docs/superpowers/specs/2026-11-30-ofertas-design.md) and its [plan](docs/superpowers/plans/2026-11-30-ofertas-v1.md). What exists today is the skeleton: sign-up and login, the three screens (Ofertas, Tópicos, Fontes) still empty, and the database schema with the five seeded sources.

## What it will do

- Read four public Telegram channels and Promobit, every few minutes
- Merge the same product posted by several sources into one deal
- Match deals against your topics (terms that must appear, terms of which one must appear, terms that must not, a minimum and a maximum price)
- Ask Claude about the uncertain matches, through your own Claude Code login, with no API key in the app
- Push the matches of urgent topics through ntfy, and send the rest in a daily e-mail digest
- Live updates across tabs and devices, without reloading (SSE on `/api/events`)

## Several people

Accounts are by invitation only. The first account is the administrator. Every other account is made with a single-use invite code that the maintainer generates on the server (`sudo ofertas-invite`); there is no fixed code, and nothing in the app makes an invite.

Per person: topics and their matches, the decisions on them (hidden, confirmed, discarded), the push code (the person's own ntfy topic, shown in Ajustes and replaceable there) the digest (address, hour, on or off) and how long an ended deal stays in the list (1, 3, 7, 15 or 30 days, or never hidden; 3 by default). An ended deal is hidden from that person after their limit and removed for everyone 30 days after it ended. Nobody sees another person's data: asking for another person's id gives 404.

Also per person: the sources. Each person follows their own channels (a new account follows the five that ship), switches them on and off and can add public Telegram channels that show a preview on the web (`t.me/s/<channel>`), up to 15 followed channels. WhatsApp, groups and private chats do not work. Nobody sees which channels another person follows.

The administrator lists the people with an account in Ajustes, under "Administração", and can remove one. Removing a person deletes their topics, matches, sessions, followed sources and the invite code they used, and cannot be undone. Another administrator and the administrator's own account cannot be removed. The invite command still lives on the server.

The administrator can also pause the fetches and set how often they run, in Ajustes, under "Administração" ("Pausar buscas" and "Intervalo de busca", from 1 minute to 24 hours). The two settings are for everyone and take effect within a minute, with no restart. While paused, no source is fetched, the end check asks Promobit nothing and "Buscar agora" is off; the deals already found, the digest, the pushes for them and the Claude review go on. Resuming starts a round at once. `OFERTAS_COLLECT=false` still turns every background job off.

Shared by everyone: the catalog of channels and their fetching (a channel followed by several people is read once), the deals, the end check, the Claude review with its daily cap, the ntfy server and the sending domain. On a fresh install the first person to sign up becomes the administrator, so create that account right after the first deploy.

## Stack

- Go (1.26 or later), `net/http` with the Go 1.22+ router, `log/slog`
- SQLite through `modernc.org/sqlite` (pure Go, no CGO)
- Sessions in an httpOnly cookie, passwords hashed with bcrypt
- Web app: React, Vite and TypeScript, in `web/`

## Layout

```text
cmd/ofertas/          main: config, database, server and background jobs; the invite command
internal/api/         HTTP wiring and middleware, with one package per area: auth, and httpx for the shared plumbing
internal/config/      environment variables
internal/db/          schema.sql, migrations, opening and backing up the database
internal/events/      event bus behind SSE
web/                  web app (web/dist is embedded in the binary)
docs/                 design docs, plans, operations and decisions
```

## Running

```bash
OFERTAS_COOKIE_SECURE=false go run ./cmd/ofertas
```

In PowerShell:

```powershell
$env:OFERTAS_COOKIE_SECURE = 'false'; go run ./cmd/ofertas
```

The server listens on `:8001`. Check it with `curl localhost:8001/healthz`. The web app is embedded from `web/dist`, so run `npm run build` in `web/` first, or use `npm run dev` there for the Vite dev server (with `OFERTAS_DEV=true`).

## Configuration

| Variable | Default | |
|---|---|---|
| `OFERTAS_ADDR` | `:8001` | listen address |
| `OFERTAS_DB_PATH` | `./data/ofertas.db` | SQLite file |
| `OFERTAS_BACKUP_DIR` | `./data/backups` | daily backups |
| `OFERTAS_BACKUP_KEEP` | `14` | how many backups to keep |
| `OFERTAS_TZ` | `America/Sao_Paulo` | time zone that decides "today" and the digest hour |
| `OFERTAS_COOKIE_SECURE` | `true` | `false` only for local development over http |
| `OFERTAS_DEV` | `false` | allows CORS from `localhost:5173` |
| `OFERTAS_INTERNAL_ADDR` | `127.0.0.1:8101` | where the internal listener binds. It serves `ofertas review` and is never proxied. The host must be `127.0.0.1`, `::1` or `localhost` |
| `OFERTAS_INTERNAL_TOKEN` | empty | bearer token of the internal listener, at least 32 characters. Empty turns the listener off |
| `OFERTAS_POLL_INTERVAL` | `5m` | the default time between two fetch rounds (a Go duration, at least `1m`). The interval the administrator sets in Ajustes overrides it |
| `OFERTAS_REVIEW_DAILY_CAP` | `60` | the most Claude review calls in one day |
| `OFERTAS_COLLECT` | `true` | `false` turns the background jobs off (no fetching, no pushes, no digest). Used by the end-to-end tests |
| `OFERTAS_PUBLIC_URL` | empty | the public address of the app, such as `https://ofertas.example`. Used for the "Abrir no app" button of the pushes and the footer of the digest. Empty leaves those links out |
| `OFERTAS_NTFY_SERVER` | `https://ntfy.sh` | ntfy server that receives the pushes. Must be an `https` URL |
| `OFERTAS_NTFY_TOPIC` | empty | optional, for an upgrade: the push code given to the first account, once, at start, only when that account already exists. On a fresh install sign-up gives the first account a random code instead, so this changes nothing. At least 32 characters, random: it works as a password. Every other account gets its own random code at sign-up, and each person can replace theirs in Ajustes. Pushes need no setting beyond `OFERTAS_NTFY_SERVER`, which has a default; an account with no code gets none |
| `OFERTAS_SMTP_ADDR` | empty | SMTP server of the digest, `host:port`, with STARTTLS. The three `OFERTAS_SMTP_*` settings are all set or all empty. The digest is on when all three are set and off when they are empty; each person then chooses address, hour and switch in Ajustes |
| `OFERTAS_SMTP_USER` | empty | SMTP user, which is also the sender |
| `OFERTAS_SMTP_PASSWORD` | empty | SMTP password (an app password of a mailbox made only for this app) |
| `OFERTAS_DIGEST_TO` | empty | optional: the default digest address of the first account only, copied once at start. Everyone else starts with their account e-mail, and each person can change theirs in Ajustes. Only valid with the `OFERTAS_SMTP_*` settings, and one e-mail address of at most 254 characters |
| `OFERTAS_INVITE_CODE` | removed | a fixed code anyone could reuse. Ignored, remove it: the server logs a warning at start and the variable opens nothing; use `sudo ofertas-invite` |
| `OFERTAS_DIGEST_FROM` | the SMTP user | sender of the digest, such as `Ofertas <ofertas@example.com>`. Needed when the SMTP user is not an address (Resend's is `resend`) |

## Tests

```bash
# backend
go vet ./...
go test -race ./...

# web app (inside web/)
npm run lint        # Biome
npm run typecheck
npm test            # unit and component tests
npm run build && npm run e2e   # browser against the real Go binary, desktop and phone
```

CI runs all of this, plus `gofmt`, `golangci-lint`, `govulncheck`, `npm audit`, zizmor and CodeQL.

## Database

`internal/db/schema.sql` is the base, at version 1 (`PRAGMA user_version`), and it seeds the five sources and the digest settings. Every change after the first deploy is a migration in `internal/db/migrations/` (`0002_...` takes the database from version 1 to 2, and so on), listed in `internal/db/db.go`. On start, the server builds a new database (version 0) from `schema.sql` plus every migration. A database at an older version gets only the missing migrations, in place and without losing data, each in its own transaction. Before the first pending migration on a database with data, the server saves a copy next to it (`ofertas.db.pre-v<N>.bak`, where N is the version before). An earlier copy with the same name is kept with a timestamp in its name, and if the copy fails the app does not start. A version newer than the binary knows makes the app refuse to start without touching the database. To change the schema, add the next migration. Never edit `schema.sql` or a migration that has shipped.

## API

Every route is under `/api`. The user comes from the session cookie.

## Contributing

Every change starts from an issue and ends in a pull request that links it (`Closes #N`). Opening an issue shows forms for bugs, features and tasks. See [AGENTS.md](AGENTS.md) for the conventions, [docs/decisions.md](docs/decisions.md) for why things are the way they are, and [docs/security.md](docs/security.md) for the threat model.

## License

Apache-2.0.
