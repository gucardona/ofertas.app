# Ended deals — implementation plan

Design: [../specs/2026-12-01-ended-deals-design.md](../specs/2026-12-01-ended-deals-design.md). Issue #27. Branch
`feat/ended-ttl`, started after stage 2 (migration 0006) is merged. Rules as in the stage 1 plan.

## Task 1 — data, check and housekeeping

- Migration `0007_ended_ttl.sql` with the rollback header; latest version 7; migration test from v6.
- `CheckEnded`: 30-day window, rotation by `ended_checked_at`, set it on every page asked; tests per the design.
- Housekeeping deletes deals ended more than 30 days ago; test with a "yes" match.

## Task 2 — list and settings API

- `deal.go` list and `review_count` apply the caller's `ended_ttl_days`; `settings` reads and validates it. Two-user test
  with different limits, red before the predicate.

## Task 3 — web and docs

- Ajustes row "Ofertas encerradas"; Vitest; e2e step. README tables, `docs/security.md` (nothing new to trust),
  `docs/decisions.md`, `docs/ops/vdi-setup.md` (migration 0007, rollback).

## Order and review

1 → 2 → 3, then the reviewers (architect, qa), PR; Gustavo approves the merge.
