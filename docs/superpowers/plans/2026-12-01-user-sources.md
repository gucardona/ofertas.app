# Per-person sources — implementation plan

Design: [../specs/2026-11-30-multi-user-design.md](../specs/2026-11-30-multi-user-design.md), section "Per-user sources" and
"What can be added". Issue #25 (stage 2). Branch `feat/user-sources`. Migration 0006.

Rules for every task are the ones in [the stage 1 plan](2026-11-30-multi-user.md): test first and watch it fail, doc comment
on every top-level Go declaration, English code and pt-BR UI copy, `gofmt`, `go vet`, `go test -race`, golangci-lint,
web lint/typecheck/test, Conventional commits ending with `Refs #25`. A change that decides who sees or gets what is not done
without a two-user test that fails before the change.

## Task 1 — data and radar

- `internal/db/migrations/0006_user_sources.sql` as in the design (table, index, `is_default`, backfill every user with every
  source, rollback header with `.pre-v5.bak`). Register it; latest version 6. Migration test from a v5 database with two users
  and a disabled source: every user follows every source, `enabled` copied, defaults flagged, `.pre-v5.bak` exists.
- Sign-up makes the new account follow the `is_default` sources (switch on), in the same transaction as the user row.
- Fetch loop: sources with at least one enabled follower, once each. `sources.enabled` is no longer read.
- A post from source S is matched only against topics of people who follow S with the switch on. A deal first seen through
  another person's source and posted later by a follower becomes a match for that follower when the post is read.
- `Rematch(topic)` considers only deals with a post from a source the owner follows; following a source (or switching it on)
  rematches the owner's topics against its recent deals, with the usual push rules.
- Turning off or unfollowing keeps old matches and makes no new ones.
- Tests (radar, two users): a source only A follows never matches B's topic; B following it later rematches; a source nobody
  follows with the switch on is not fetched; the same channel followed by two people is fetched once.

## Task 2 — API

- `GET /api/sources` returns the caller's sources (status shared, numbers "N ofertas em 30 dias · M só desta fonte" counted over
  the sources the caller follows). `POST` follows a channel, creating the catalog row if new; `PUT /{id}` switches it for the
  caller; `DELETE /{id}` unfollows it. Promobit can be switched off but not unfollowed. Another person's catalog row is 404.
- Remove the stage 1 admin-only wrapper (the `is_admin` check on source writes); keep it nowhere.
- Add rules: parse `@canal`, `canal`, `t.me/canal`, `https://t.me/canal`, `https://t.me/s/canal`; the six messages of the
  design table, each with a test; read `https://t.me/s/<canal>` once (existing SSRF-safe fetch path, host fixed to t.me) and
  require at least one post; "Você já segue este canal." on a repeat.
- Limits: 10 adds an hour per person (`httpx.RateLimiter`, 429), 15 followed channels per person (409), 200 channels in the
  catalog (409). Source changes call `NotifyAll`.
- Two-user table test over list, follow, switch, unfollow: B never sees or changes A's rows; it fails before the predicates.

## Task 3 — web

- Fontes rewritten: "Como funciona" (each person follows their own channels; the app reads each channel once; only public
  Telegram channels with a web preview work), the add field with "O que pode adicionar" and the accepted formats, the rejected
  cases in plain words, the list with switch and "Deixar de seguir" (ConfirmButton), numbers per source, counts
  "x de 15 canais". Error messages from the API shown under the field. Vitest per component and the e2e that used the admin-only
  rule go back to following and unfollowing as an invited account.

## Task 4 — docs

`docs/security.md` (sources are per person, the add rules, SSRF, limits, what a person can and cannot see), `docs/decisions.md`,
README tables (both languages), `docs/ops/vdi-setup.md` (migration 0006 and its rollback). Remove "do not invite anyone before
stage 2" where it appears.

## Order and review

1 → 2 → 3 → 4, one branch. Then architect, security and qa reviewers on the whole branch; PR B; Gustavo approves the merge.
Migration 0006 is the last schema change of this feature; stage 3 ("Pessoas") adds none.
