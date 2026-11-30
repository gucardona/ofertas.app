# Manual review and the Claude pause — design

Issue: #19. Asked by Gustavo on 2026-11-30.

## Behavior

- **Pause message** at the top of "Em análise", only while Claude is paused and there are deals waiting:
  - daily cap: "O Claude já fez as 60 consultas de hoje. Ele volta à meia-noite.";
  - plan limit: "O Claude atingiu o limite do seu plano. Ele volta às 18:40." (without the time when Claude Code did
    not say one: "Ele volta quando o limite renovar.");
  - both end with "Enquanto isso, confirme ou descarte à mão.".
- **Manual decision**: each row in "Em análise" has "Confirmar" and "Descartar" (always, not only during a pause).
  Confirmar makes the match `yes` (it moves to Confirmadas and goes to the next digest; no push, the person is
  looking at it already). Descartar makes it `no` (it leaves the list). Toast "Oferta confirmada" / "Oferta
  descartada" with "Desfazer", which puts it back in review.
- A manual decision is never overwritten by the rules in a fetch round or by Claude. Editing the topic clears it,
  like Claude's verdicts, since the topic's rules changed.

## Data

Migration `0003_match_manual.sql`: `ALTER TABLE matches ADD COLUMN manual_at TEXT;` (additive). A row with
`manual_at` set was decided by a person; `decided_by` keeps its CHECK, so no table rebuild. Rollback:
`ALTER TABLE matches DROP COLUMN manual_at; PRAGMA user_version = 2;`, or restore `<db>.pre-v2.bak`.

The pause is two settings rows, no schema change: `review_paused_until` (a timestamp, or empty when unknown) and
`review_paused_at`, written by the worker through the internal API and cleared on the next successful pass.

## Code

- Worker: when `claude -p` returns `is_error`, it looks in the result for a reset time (`…|<unix seconds>` or
  "resets 6:40pm (UTC)"), sends only the parsed time (never Claude's text) to `POST /internal/paused`, and returns the
  error. A pass whose verdicts are accepted posts them as today; the server then clears the pause.
- API: `GET /api/review` → `{state: "ok"|"cap"|"plan_limit", resumes_at, calls_today, daily_cap}`;
  `POST /api/matches/decide` `{deal_id, topic_id, verdict: "yes"|"no"}` for a match still `maybe`, and
  `POST /api/matches/undecide` to put a manual decision back to `maybe`.
- Radar: the rules upsert skips rows with `manual_at`; the topic save clears `manual_at` with Claude's verdicts.
