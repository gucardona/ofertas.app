# Ended deals: time limit and a wider check

Issue #27. Builds on stage 2 of invited users (migration 0006), so this is migration 0007.

## Problem

An ended deal never leaves the list. Housekeeping deletes deals older than 30 days only when they have no "yes" match, so
an ended deal with a "yes" match stays forever. And some ended deals are never marked: `CheckEnded` looks only at
Promobit-sourced deals first seen in the last 7 days, at most 50 per round, newest first, so a deal older than a week or
the 51st of a busy day is never asked about. Deals that came only from Telegram channels cannot be checked at all.

## Decisions

- The time limit is **per person**, in Ajustes. It hides an ended deal from that person's list after N days; it never
  deletes the shared row, which housekeeping removes when `ended_at` is more than 30 days old, and, as before, when a deal with no "yes" match is more than 30 days past `first_seen_at`. A "yes" match is
  kept for no more than those 30 days once the deal has ended (see Housekeeping).
- The end check is widened for Promobit only. Telegram-only deals stay unchecked; the manual "Encerrada" mark exists and the
  time limit covers them.

## Data (`0007_ended_ttl.sql`)

```sql
ALTER TABLE users ADD COLUMN ended_ttl_days INTEGER NOT NULL DEFAULT 3 CHECK (ended_ttl_days BETWEEN 0 AND 30);
ALTER TABLE deals ADD COLUMN ended_checked_at TEXT;
```

`ended_ttl_days` 0 means "never hide". Default 3 for everyone, existing accounts included (the old behaviour, "stay
forever", was the bug). Rollback header: restore `<db>.pre-v6.bak`, or `ALTER TABLE users DROP COLUMN ended_ttl_days;
ALTER TABLE deals DROP COLUMN ended_checked_at; PRAGMA user_version = 6`.

## Behaviour

- **List and counts** (`deal.go`): a match is left out when `d.ended_at` is set and older than the caller's
  `ended_ttl_days` (`ttl > 0 AND d.ended_at < now - ttl days`). The Ofertas list, the topic filter and `review_count` use
  the same predicate. Ended deals inside the limit keep showing struck through, as today.
- **Ajustes**: a row "Ofertas encerradas" with the choices 1, 3, 7, 15, 30 dias and "Nunca esconder", sub line "Por quanto
  tempo uma oferta encerrada fica na sua lista." Saved with the other settings (`PUT /api/settings`,
  `ended_ttl_days` 0 to 30, any other value is a field error "Escolha entre 0 e 30 dias.").
- **Check**: `CheckEnded` takes deals with a Promobit post, a "yes" or "maybe" match, not ended, first seen in the last
  30 days, ordered by `ended_checked_at` (NULL first, then oldest), at most 50 per call; each page asked sets
  `ended_checked_at`, FINISHED also sets `ended_at`. A failed fetch (a removed offer answers 404) also sets `ended_checked_at`, so it goes to the back of the line instead of staying first and starving the rest; only a cancelled context stamps nothing.
  The interval stays as it is; with the new order every deal is asked in turn instead of the same newest 50.
- **Housekeeping**: also deletes deals with `ended_at` older than 30 days (the matches go with them by cascade), whatever
  their verdict, so an ended "yes" does not stay forever.

## Tests

Two people with different limits see different lists of the same ended deal; limit 0 shows it; `review_count` follows the
limit; the check rotates (51 deals, two rounds ask all of them, none twice before the others); a failing deal does not starve a healthy one (50 failing plus 1 healthy, the healthy one is asked within two rounds); housekeeping deletes an ended "yes" after 30 days and keeps a running one; migration 0007 from a v6 database;
Ajustes row (Vitest) and its field error.

## Out of scope

Checking Amazon, Mercado Livre or other stores' product pages (fragile, store by store), a per-source limit, and a
global override by environment variable.
