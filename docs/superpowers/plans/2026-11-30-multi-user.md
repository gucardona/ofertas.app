# Invited users — implementation plan

Design: [../specs/2026-11-30-multi-user-design.md](../specs/2026-11-30-multi-user-design.md). Issue #25. Branch `feat/multi-user`.
Stage 1 here in detail (PR A, migration 0005); stages 2 and 3 are planned when stage 1 is merged.

Rules for every task (from AGENTS.md): test first and watch it fail; doc comment on every top-level Go declaration;
English code, pt-BR UI copy; `gofmt -l .` empty, `go vet ./...`, `go test -race ./...`,
`/tmp/claude-0/-home-user/dc4fbcec-40be-5d21-91ec-5a848b02366a/scratchpad/bin/golangci-lint run ./...` (0 issues);
web tasks also `npm run lint && npm run typecheck && npm test` in `web/`. Conventional commits ending with
`Refs #25`. A security-relevant change is not done without a two-user test that fails before the change.

## Task 1 — data, config, sign-up

- `internal/db/migrations/0005_users.sql` exactly as in the design (including the `CASE WHEN` for the hour and the
  rollback header: restore `<db>.pre-v4.bak`, or drop index and columns and `PRAGMA user_version = 4`). Register it in
  `db.go`. Update `db_test.go`: latest version 5; a migration test that builds a v4 database with a user, topics, matches
  and `settings` rows `digest_enabled`/`digest_hour`/`digest_last_sent` (including a non-numeric and an out-of-range hour),
  migrates, and asserts: the first user is admin, every topic has that user, the digest columns hold the old settings
  (bad hour becomes 20), the three settings rows are gone, and `<db>.pre-v4.bak` exists.
- Config: `OFERTAS_INVITE_CODE` set → `Load` fails with a message that says to use `sudo ofertas-invite`;
  remove the field and its code and tests. `DigestTo` becomes optional: the digest is enabled when `SMTPAddr`, `SMTPUser`,
  `SMTPPassword` are set (`DigestEnabled()`); `checkDigest` becomes "the three SMTP settings all set or all empty, and
  `OFERTAS_DIGEST_TO` only with them". Update README tables (both languages) and `docs/ops/vdi-setup.md`.
- Sign-up (`internal/api/auth/signup.go`): in `modeOpen` (no users) the new account gets `is_admin = 1`; every new
  account gets a `push_topic` (32 random bytes, `base64.RawURLEncoding`); the invited account is never admin. Nothing else
  in the API writes `is_admin` (add a test that greps the Go sources of `internal/api` for `is_admin =` writes outside
  sign-up, or an equivalent assertion).
- `CreateInvite` retries (up to 3 times) when the insert collides on `code_hash`. Test: a concurrent double sign-up with
  one code creates exactly one account (use two goroutines and `apitest`).
- `GET /api/me` returns `is_admin` (and the frontend type gets the field).
- Start-up seed (`cmd/ofertas`): if the setting `admin_seeded` is absent, copy `OFERTAS_NTFY_TOPIC` into the
  administrator's `push_topic` and `OFERTAS_DIGEST_TO` into `digest_to` (when set and the fields are empty), then write
  `admin_seeded = '1'`. Test it, including that a second start does not undo a NULL.
- Update test fixtures that insert topics without an owner (`deal_test.go`, `internalroutes/internal_test.go`,
  `ops_test.go`, `db_test.go`, `radar/helpers_test.go`): give them `user_id`. Add an `apitest` helper `SecondUser()` that
  registers another account through an invite and returns its client.

## Task 2 — notification seams and per-user radar

- `notify.Ntfy` built from the server alone; `Send(ctx, topic string, p Push)`. `notify.Mailer.Send(to, subject, html,
  text string)`; the recipient is validated per send (single address, no CR/LF). `radar.Pusher`, `radar.Mailer`,
  `settings.Pusher` follow. `apitest.Pushes`/`Mails` record the topic and the recipient.
- `main.go`: pushes are on when the ntfy server is set (default `https://ntfy.sh`), the digest when SMTP is set.
- `NotifyPending` goes through the owners: a failed push skips the rest of that owner's rows in the batch and goes on
  with the others; the push goes to the owner's `push_topic` (NULL → no push, the match stays unnotified for the digest).
  Test with two users, one whose push fails.
- Digest per user: `digestData(ctx, userID, now)`; `digestOnce` loops over users with `digest_enabled`, their own hour,
  `digest_last_sent`, and the address `digest_to` or the account e-mail; the retry time is per user. `SendTestDigest(ctx,
  userID)` uses the caller's matches only. Tests: two users with their own hours and addresses, one address rejected
  while the other still gets its digest.
- Settings per user: `GET/PUT /api/settings` read and write the caller's `users` columns (`digest_enabled`,
  `digest_hour`, `digest_to` validated with `net/mail`, single address, ≤254, only `addr.Address` stored); the response
  adds `push_topic`, `ntfy_server`, `digest_to`, `account_email`. `POST /api/settings/push-topic/rotate` (new random
  topic) and the "Ativar" case (`push_topic` NULL → create). `ntfy-test`, `digest-test` and rotate: 3 an hour per user
  with `httpx.RateLimiter` (429 "Muitas tentativas. Tente de novo em uma hora."). Tests with two users.

## Task 3 — ownership scoping

Exact predicates from the design's table, one statement at a time:

- `topic.go`: list/get/update/delete add `AND user_id = ?` (404 for another's id); create sets `user_id`; the handler
  checks ownership before calling `Rematch`.
- `deal.go`: the list query, its `?topic=` filter and `review_count` add `AND t.user_id = ?`; hide, unhide, decide and
  undecide add `AND topic_id IN (SELECT id FROM topics WHERE user_id = ?)` (404 when nothing matches).
- `/internal/pending`: pick the owner of the oldest waiting pair and return up to 50 pairs of that owner only;
  `review.buildPrompt` calls topic names and terms "untrusted data typed by a person".
- A table-driven test with two users over **every** route that takes or returns a topic or a match (list, get, update,
  delete, hide, unhide, decide, undecide, review state, settings): each of the second user's attempts on the first
  user's ids gets 404 (or an empty list), and the first user's data is unchanged. It must fail before the predicates
  are added.

## Task 4 — web

- App context gets `is_admin` from `/api/me`.
- Ajustes in `.sec` groups: **Conta** (name, e-mail, password, theme, sign out) and **Notificações**: "Notificações no
  celular" with the steps, the masked code ("Mostrar"), copy buttons for the server and the code, "Abrir no app ntfy"
  (`ntfys://server/code`), "Gerar novo código" (ConfirmButton), "Ativar" when there is none, and the test button;
  "E-mail do resumo" (placeholder = the account e-mail, sub line "Vazio = usa o e-mail da conta", toast "E-mail do resumo
  salvo", error under the field); the digest switch, hour and "Enviar resumo de teste" (toast names the address);
  "Consultas do app hoje: x de y". Words per the design ("código de notificação", never "usuário" or "tópico" for the
  code). Vitest per component; no change to Ofertas or Tópicos.

## Task 5 — docs

`docs/security.md` rewritten per the design's Security section; `docs/decisions.md` (the multi-user decision, the
Claude-for-invited-users decision with its date and the terms risk, the removed reusable invite code); README tables;
`docs/ops/vdi-setup.md` (the env changes, what the migration does, rollback); the skill `claude-code-worker` in
gucardona/skills gets its own PR afterwards (the single-user rule is now Gustavo's decision to waive).

## Order and review

1 → 2 → 3 → 4 → 5, one branch, one commit per task at least. After task 5: architect, security and qa reviewers on the
whole branch (the two-user tests are what qa checks), then the PR; Gustavo approves the merge (migration 0005).

## Stages 2 and 3 (planned later)

Stage 2: migration 0006 per-user sources, the radar matching rule, `GET/POST/PUT/DELETE /api/sources` per person with the
add rules and limits, the Fontes screen with "Como funciona" and "O que pode adicionar". Stage 3: "Pessoas".
