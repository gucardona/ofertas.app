# One-time VDI setup

Do this once, as root, on the VDI. After that, GitHub Actions handles the deploys (`.github/workflows/ci.yml`). Task 10 of the v1 plan extends this page with the Claude review timer, ntfy and the digest mailbox.

**The deploy runs only on a push to `master`.** Branches and pull requests only run the tests and the build; they never publish.

Layout: binaries in `/opt/ofertas/production/{releases,current}`, data in `/var/lib/ofertas/production`, configuration in `/etc/ofertas/production.env`. The app listens on `127.0.0.1:8001` (public side, behind Caddy) and, once the internal listener exists, on `127.0.0.1:8101` (never proxied). The VDI also runs gastos on 8000: before the first deploy, check that both ports are free with `ss -ltnp`.

## 1. Users and directories

```bash
useradd --system --home /var/lib/ofertas --shell /usr/sbin/nologin ofertas
# the deploy user already exists (it is shared with the other apps on the VDI); create it only on a new server:
# useradd --create-home --shell /bin/bash deploy

install -d -o deploy -g deploy /opt/ofertas/production /opt/ofertas/production/releases # the deploy creates the current link inside production
install -d -o ofertas -g ofertas -m 750 /var/lib/ofertas/production
install -d /etc/ofertas
```

## 2. Configuration

`/etc/ofertas/production.env`:

```
OFERTAS_ADDR=127.0.0.1:8001
OFERTAS_DB_PATH=/var/lib/ofertas/production/ofertas.db
OFERTAS_BACKUP_DIR=/var/lib/ofertas/production/backups
```

Every variable, with its default, is in the table of the README.

**Registration.** The site is public, so registration is closed by default: only the **first account** is created without a code; after that nobody can sign up. To invite another person, generate a code on the server and pass it to them however you prefer.

**One time only**, install the script somewhere only root can change (the copy that comes with each deploy belongs to the deploy user; running it with `sudo` would give root to whoever had the CI deploy key):

```bash
sudo install -m 755 -o root -g root /opt/ofertas/production/current/invite.sh /usr/local/sbin/ofertas-invite
```

Then, for each invite:

```bash
sudo ofertas-invite       # valid for 24h
sudo ofertas-invite 2h    # or another duration: 30m, 2h, 3d... (from 5m to 7d)
```

The script only reads the service configuration and runs the program of the running version as the `ofertas` user, so the installed copy stays valid across future deploys; reinstall it only if `scripts/invite.sh` itself changes. Never run the copy inside `/opt/ofertas/production/` with `sudo`.

It prints a single line, for example `Código: K3J9-XQ2M-7PRT (vale até 15/11/2026 às 14:30, uso único)`. The code works for **one** sign-up and expires at the time shown; while there is a valid code, the sign-in screen shows the "Código de convite" (Invite code) field (uppercase, lowercase, spaces and dashes do not matter). There is no need to restart the service, and the code is not stored anywhere (the database keeps only a hash). Codes used or expired for more than 7 days are deleted automatically.

`OFERTAS_INVITE_CODE` (a fixed code anyone holding it could reuse) is ignored: the service starts, logs one warning (`OFERTAS_INVITE_CODE is ignored; make invites with sudo ofertas-invite`) and the variable opens nothing. **Remove the line** from the file and use `sudo ofertas-invite` instead.

**Sources.** Each account follows its own sources, and a new account follows the five that ship. See "Deploying per-person sources" below.

**Removing a person.** The administrator does it in the app: Ajustes, "Administração", "Remover" and then "Confirmar remoção". It deletes the person's topics, history, sessions and followed sources, and cannot be undone; the app never removes an administrator or the account you are signed in with. Do not delete rows by hand on the server for this. Making an invite still happens only here on the VPS (`sudo ofertas-invite`), and the app has no button for it.

**Pausing the fetches, or changing how often they run.** The administrator does it in the app: Ajustes, "Administração", "Pausar buscas" and "Intervalo de busca". It is saved in the database (`settings` keys `collect_paused` and `poll_interval_minutes`), so it needs no edit of the env file and no restart, and it counts within a minute. `OFERTAS_POLL_INTERVAL` is only the default for when no interval has been saved; once the administrator picks one, changing the env file does not move it. While paused, the app makes no request to Telegram or Promobit, but the digest, the pushes and the Claude review keep running. Do not edit these rows by hand on the server.

**First deploy on an empty database.** The first visitor who signs up becomes the administrator, so open the app and create the account right after the first deploy. At the next start the service copies `OFERTAS_DIGEST_TO` into that account. Sign-up gives that account a random push code of its own; `OFERTAS_NTFY_TOPIC` reaches only an account that already exists (the upgrade path), so on a fresh install it changes nothing. The digest is on by default and goes to the sign-up address, which is not verified.

**How an invited person gets their push code.** Sign-up creates a random push code for each account. The person opens Ajustes, "Notificações no celular", and follows the steps there: install the ntfy app, add the server and the code. "Gerar novo código" replaces it. The code is shown only to its owner; do not ask for it or paste it anywhere.

`OFERTAS_COOKIE_SECURE` stays at the default (`true`), so access must be over HTTPS (step 4).

The file holds secrets (the internal token, the ntfy topic and the SMTP password). Make it readable by root only; systemd reads it as root before starting the app as the `ofertas` user, so the app still receives the variables:

```bash
chown root:root /etc/ofertas/production.env
chmod 600 /etc/ofertas/production.env
```

## Deploying the multi-user release (migration 0005)

What changes at the next deploy:

- Migration `0005_users.sql` runs on start. Before it, the server saves `ofertas.db.pre-v4.bak` next to the database.
- The existing account becomes the administrator. It keeps every topic, and its digest switch, hour and last-sent date move from the settings table to its own row.
- At start, `OFERTAS_NTFY_TOPIC` and `OFERTAS_DIGEST_TO` are copied once into that account (only into empty fields). After that the account's own values in Ajustes win, and the two variables can stay in the file or be removed.
- `OFERTAS_INVITE_CODE` is ignored (one warning in the log at start). Remove the line from `/etc/ofertas/production.env`; it opens nothing.
- The digest is on when the three `OFERTAS_SMTP_*` settings are set.

**Rollback caveat.** The previous binary refuses a database whose version is newer than it knows, so it cannot run on version 5. Rolling back the release is not enough: stop the service, restore `ofertas.db.pre-v4.bak` over the database and deploy the previous release. Everything written after the deploy is lost. The header of `0005_users.sql` also lists a manual rollback for a database with no other accounts. Do not run any of this without checking first; it touches the production database.

## Deploying per-person sources (migration 0006)

What changes at the next deploy:

- Migration `0006_user_sources.sql` runs on start. Before it, the server saves `ofertas.db.pre-v5.bak` next to the database.
- It creates `user_sources` (who follows which source, and whether the switch is on) and adds `sources.is_default`, set for the five sources that ship. Every existing account follows every existing source, with the switch copied from `sources.enabled`, so nothing changes for the accounts that exist. `sources.enabled` is no longer read.
- From then on a source is fetched while at least one follower has it on, and any account can add, switch and unfollow its own channels. Source writes no longer need the administrator.

**Rollback.** The previous binary refuses a database at version 6. Stop the service, restore `ofertas.db.pre-v5.bak` over the database and deploy the previous release; everything written after the deploy is lost. For a database with no other changes worth keeping, the header of `0006_user_sources.sql` gives the manual way: `DROP TABLE user_sources; ALTER TABLE sources DROP COLUMN is_default; PRAGMA user_version = 5;`, then the previous release. The previous release reads `sources.enabled` again, which still holds the values from before the deploy, and it lists every channel in the catalog, the ones people added included. Do not run any of this without checking first; it touches the production database.

## Deploying the ended-deals limit (migration 0007)

What changes at the next deploy:

- Migration `0007_ended_ttl.sql` runs on start. Before it, the server saves `ofertas.db.pre-v6.bak` next to the database.
- It adds `users.ended_ttl_days` (3 for every account, existing ones included) and `deals.ended_checked_at`. From then on an ended deal leaves a person's list after their limit, which they change in Ajustes, "Ofertas encerradas".
- Housekeeping now also deletes deals that ended more than 30 days ago, whatever their verdict, so the first run after the deploy removes any deal already ended for longer. The hourly end check looks at the last 30 days and takes the deals asked longest ago first. It now makes up to 50 Promobit page requests per round, about 1,200 a day at most.
- **The first housekeeping run after the deploy deletes every deal that ended more than 30 days ago, together with every person's matches and decisions (hidden, confirmed, discarded) on it, with no way back except the `.pre-v6.bak` copy.**

**Rollback.** The previous binary refuses a database at version 7. Stop the service, restore `ofertas.db.pre-v6.bak` over the database and deploy the previous release; everything written after the deploy is lost. For a database with no other changes worth keeping, the header of `0007_ended_ttl.sql` gives the manual way: `ALTER TABLE users DROP COLUMN ended_ttl_days; ALTER TABLE deals DROP COLUMN ended_checked_at; PRAGMA user_version = 6;`, then the previous release. Deals housekeeping already deleted do not come back, and the limits people chose are lost. Do not run any of this without checking first; it touches the production database.

## Deploying the topic minimum price (migration 0008)

What changes at the next deploy:

- Migration `0008_min_price.sql` runs on start. Before it, the server saves `ofertas.db.pre-v7.bak` next to the database.
- It adds `topics.min_price_cents`, empty for every existing topic, so nothing about current matches changes until someone sets a minimum. A deal with a known price below a topic's minimum is no longer a match for that topic.

**Rollback.** The previous binary refuses a database at version 8. Stop the service, restore `ofertas.db.pre-v7.bak` over the database and deploy the previous release; everything written after the deploy is lost. For a database with no other changes worth keeping, the header of `0008_min_price.sql` gives the manual way: `ALTER TABLE topics DROP COLUMN min_price_cents; PRAGMA user_version = 7;`, then the previous release. The minimums people set are lost. Do not run any of this without checking first; it touches the production database.

## 3. systemd

```bash
install -m 644 deploy/ofertas@.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable ofertas@production   # only starts after the first deploy
```

Minimum permission for the deploy user to restart only this service, in `/etc/sudoers.d/ofertas-deploy` (validate with `visudo -c`):

```
deploy ALL=(root) NOPASSWD: /usr/bin/systemctl restart ofertas@production
```

The unit is hardened: the app only writes to `/var/lib/ofertas/production`, has no root capabilities, only opens IPv4/IPv6 and local network sockets, and can only make the common system calls of services. None of this gets in the way of what it does: serving HTTP, reading and writing SQLite and calling external services over HTTPS.

The CI deploy only swaps the binary; **the unit and the permissions are not updated automatically**. After a change to `deploy/ofertas@.service`, run as root from an up-to-date clone: `install -m 644 deploy/ofertas@.service /etc/systemd/system/ && systemctl daemon-reload && systemctl restart ofertas@production`, then check `systemctl status ofertas@production --no-pager` and `curl -fsS http://127.0.0.1:8001/healthz`. If the service does not start, `journalctl -u ofertas@production -n 50 --no-pager` shows the reason.

### Claude review timer

`ofertas review` runs as its own system user, `ofertas-review`, which holds only the Claude Code login. It never runs
under your own account: the binary in `/opt/ofertas/production/current` is written by the deploy user, so whoever can
deploy can run code as the user that runs it.

1. Create the user, with its home in `/var/lib/ofertas-review` and no login shell:

   ```bash
   useradd --system --create-home --home-dir /var/lib/ofertas-review --shell /usr/sbin/nologin ofertas-review
   ```

2. Install Claude Code for that user and log in once with the Pro plan (choose the Claude account, not an API key):

   ```bash
   sudo -u ofertas-review -H bash -c 'curl -fsSL https://claude.ai/install.sh | bash'
   sudo -u ofertas-review -H /var/lib/ofertas-review/.local/bin/claude
   ```

   Inside Claude Code, finish the login, then leave with `/exit`.

3. Give it the internal token (the same value as `OFERTAS_INTERNAL_TOKEN` in `/etc/ofertas/production.env`):

   ```bash
   install -m 600 /dev/null /etc/ofertas/review.env
   $EDITOR /etc/ofertas/review.env
   ```

   ```ini
   OFERTAS_INTERNAL_TOKEN=<the same token>
   OFERTAS_INTERNAL_URL=http://127.0.0.1:8101
   ```

4. Install and start the timer (system units):

   ```bash
   install -m 644 deploy/ofertas-review.service deploy/ofertas-review.timer /etc/systemd/system/
   systemctl daemon-reload
   systemctl enable --now ofertas-review.timer
   ```

Check with `systemctl list-timers ofertas-review.timer` and `journalctl -u ofertas-review -n 50 --no-pager`. A run with
nothing pending ends right away without calling Claude. Ajustes in the app shows how many Claude calls were made today.

### Daily digest (Resend)

The digest goes out through Resend's SMTP relay, from an address of the apps' domain; no mailbox is needed. Once,
in Resend: add the domain, put the DNS records it shows (SPF and DKIM) in the domain's DNS, wait for "Verified", and
create an API key with sending access only. Then add to `/etc/ofertas/production.env` (the key is the SMTP password;
type it into the file, never into a chat):

```ini
OFERTAS_SMTP_ADDR=smtp.resend.com:587
OFERTAS_SMTP_USER=resend
OFERTAS_SMTP_PASSWORD=<the Resend API key>
OFERTAS_DIGEST_FROM=Ofertas <ofertas@<domain>>
OFERTAS_DIGEST_TO=<optional: the digest address of the first account>
```

The three `OFERTAS_SMTP_*` settings are all set or all empty. `OFERTAS_DIGEST_TO` is optional and valid only with them: it is copied once into the first account at start (empty there, and only then), and each person can change their address in Ajustes; empty means the account e-mail.

Restart with `systemctl restart ofertas@production`. Ajustes then shows the digest switch and its hour.

## 4. HTTPS (Caddy)

Caddy forwards `text/event-stream` without buffering, so SSE works. The internal API is never reachable from outside: Caddy answers 404 for `/internal/*` even though the internal listener is on another port.

```
ofertas.<domain> {
	respond /internal/* 404
	reverse_proxy 127.0.0.1:8001
}
```

## 5. CI SSH key

The deploy user and its key are shared with the other apps. If this is a new server:

```bash
ssh-keygen -t ed25519 -N '' -f ci_deploy -C ofertas-ci
install -d -m 700 -o deploy -g deploy /home/deploy/.ssh
cat ci_deploy.pub >> /home/deploy/.ssh/authorized_keys
ssh-keyscan -t ed25519 <vdi-ip>     # the output becomes the DEPLOY_KNOWN_HOSTS secret
```

On GitHub, under Settings → Secrets and variables → Actions, create:

| Secret | Value |
|---|---|
| `DEPLOY_HOST` | IP or name of the VDI |
| `DEPLOY_SSH_KEY` | contents of `ci_deploy` (private) |
| `DEPLOY_KNOWN_HOSTS` | output of `ssh-keyscan` |

Delete `ci_deploy` from the server afterwards.

Optional, but recommended: create the repository **variable** (not a secret) `PUBLIC_URL` with the public address, for example `https://ofertas.<domain>`. After each deploy, CI calls `$PUBLIC_URL/healthz` through the same path as users (DNS, TLS and Caddy), and the job fails if it does not respond. Without `DEPLOY_HOST` the deploy job does nothing. To require manual approval before each deploy, configure required reviewers on the `production` environment (Settings → Environments).

## First deploy

Merge into `master`. The `scripts/remote-deploy.sh` script activates the new release and rolls back on its own to the previous one if `/healthz` does not respond within 10 seconds.
