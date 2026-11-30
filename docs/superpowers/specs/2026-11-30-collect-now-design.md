# Fetch now — design

Issue: #7. Approved by Gustavo on 2026-11-30 (button on Ofertas, one manual round a minute).

## Behavior

- The Ofertas screen shows, above the filters: "Próxima busca às 17:45 · última há 2 min" and a "Buscar agora"
  button. While a round runs, the line says "Buscando…" and the button is disabled.
- "Buscar agora" starts a fetch round at once. The next automatic round is then counted from the end of that one.
- At most one manual request a minute: an earlier one answers 429 "Aguarde um minuto para buscar de novo.".
- A request while a round is already running does nothing extra: no second round in parallel or right after.
- When collection is off (`OFERTAS_COLLECT=false`), the block is hidden and the request answers 409.
- The Claude review is not part of it: it runs on its own systemd timer, which the app cannot start.

## Design

- `radar.Radar` keeps the loop state under a mutex: looping, running, last and next round times, and the time of
  the last manual request. `Status()` returns it; `RunNow()` wakes the loop through a channel with room for one
  signal, or returns `ErrTooSoon` or `ErrNotRunning`.
- `Loop` waits on the timer or that channel, marks the round running around `RunOnce`, and records its end and
  the next time.
- API (`internal/api/collect`): `GET /api/collect` → `{enabled, running, last_run_at, next_run_at}`;
  `POST /api/collect/run` → 202, 429 or 409.
- Web: a `CollectBar` on Ofertas. It polls `GET /api/collect` every 2 s while running and every 30 s otherwise,
  and invalidates the deals and sources queries when a round ends.

No schema change.
