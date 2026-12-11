# Pause and interval of fetching, from the app

Issue #36. No migration: the values live in the `settings` table (key and value), which already exists.

## Problem

`OFERTAS_POLL_INTERVAL` and `OFERTAS_COLLECT=false` can only be changed in the env file on the VPS, with a restart.

## Behaviour

- Two app-wide settings, changed only by the administrator (`is_admin` read from the database on every request):
  - `collect_paused` (`0`/`1`, default `0`): while paused, the fetch loop starts no round and the end check asks Promobit
    nothing. Already-found deals stay, the digest and pushes for what is already in the database still go out, and the
    Claude review keeps running. "Buscar agora" answers 409 "As buscas estão pausadas."
  - `poll_interval_minutes` (default: `OFERTAS_POLL_INTERVAL` rounded up to whole minutes): accepted 1 to 1440 (the
    existing minimum of one minute stays).
- `OFERTAS_COLLECT=false` keeps its meaning: no loop at all, and the bar stays hidden.
- The fetch loop reads both settings every round and does not need a restart. A change must take effect within a minute:
  while waiting for the next round the loop looks again at least once a minute, and a new interval counts from the end of
  the last round (so a longer one delays the next round, a shorter one starts it sooner). Resuming starts a round at once.
- `GET /api/collect` (every signed-in person) gains `paused` and `interval_minutes`. The bar shows "Buscas pausadas pelo
  administrador" while paused, with "Buscar agora" disabled.
- `PUT /api/collect/config` (administrator only, 403 otherwise) takes `{paused, interval_minutes}`; both optional, a missing
  one keeps its value; `interval_minutes` outside 1..1440 is a field error "Escolha entre 1 e 1440 minutos."; it notifies
  every open tab (`NotifyAll`).
- Ajustes, group "Administração": a switch "Pausar buscas" and a select "Intervalo de busca" (1, 5, 10, 15, 30 minutos, 1 h,
  2 h, 6 h, 24 h; a stored value that is not on the list shows as its own option), sub line "Vale para todas as pessoas."
  Saved at once with a toast "Configuração salva". Not shown to non-administrators.

## Tests

Loop: paused starts no round and the end check makes no request; resuming starts one; a changed interval is picked up
within a minute (fake clock); the stored interval wins over the env value; absent settings fall back to the env value.
API: two-user (the invited person gets 403 on PUT and sees `paused` on GET), validation, "Buscar agora" while paused is 409.
Vitest: the group and its states, the bar text. The e2e step is only needed if an existing one touches the bar.

## Out of scope

Per-person intervals, per-source intervals, pausing the digest or the Claude review, and a schedule (quiet hours).
