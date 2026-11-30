# Decisions

Every lasting decision about ofertas.app, newest first, with a link to where it is argued. New decisions get a line here in the same PR that makes them. A decision that replaces an older one says so, and the older line stays.

## 2026-11

| Date | Decision | Where |
|---|---|---|
| 2026-11-30 | Deals under review can be confirmed or discarded by hand; a manual decision wins over the rules and Claude until the topic is edited (migration `0003`, `matches.manual_at`). "Em análise" says when Claude is paused (daily cap or the plan's limit) and when it comes back; the worker sends only the parsed reset time, never Claude's text. | [design](superpowers/specs/2026-11-30-manual-review-design.md), #19 |
| 2026-11-30 | The Claude review keeps using Gustavo's Pro plan login, not an API key. Plan-login runs of `claude -p` draw from the plan's usage limits (no separate credit), and the Consumer Terms forbid automated access except via an API key or explicit permission. Gustavo accepted that risk for this single-user app; the daily cap stays. Switching to an API key only changes `/etc/ofertas/review.env` (`ANTHROPIC_API_KEY`) plus `claude auth logout`. | `docs/security.md`, gucardona/skills `claude-code-worker` |
| 2026-11-30 | A deal from Promobit is marked ended when its offer page says `FINISHED` (checked hourly, deals people can see, last 7 days); an ended deal is not pushed or e-mailed and shows struck through. Deals older than 48 h show "Pode ter acabado". Telegram channels are not checked: they never mark a deal ended. First migration (`0002`). | [design](superpowers/specs/2026-11-30-ended-deals-design.md), #13 |
| 2026-11-30 | Saving a topic pushes its recent matches under the usual rule (urgent, first seen in the last 24 hours, once per deal and topic). It replaces the v1 rule that sent them only to the digest. | #8 |
| 2026-11-30 | `golang.org/x/net/html` is allowed as a dependency beyond the standard's two (`modernc.org/sqlite`, `golang.org/x/crypto`), to parse the Telegram channel pages. Parsing HTML with regular expressions would be fragile and unsafe. | [plan](superpowers/plans/2026-11-30-ofertas-v1.md) |
| 2026-11-30 | The skeleton is copied from gastos.app: stack, layout, UI kit, auth, CI and deploy. The wallet pattern is dropped, since this is a personal app. | [design](superpowers/specs/2026-11-30-ofertas-design.md) |
| 2026-11-30 | v1 reads public sources only: four Telegram channel previews and Promobit. No WhatsApp, no Telegram account, no Pelando. | [design](superpowers/specs/2026-11-30-ofertas-design.md) |
| 2026-11-30 | Deduplication is deterministic: a product key from the final URL, with a title-and-price fallback, inside a 72 hour window. Claude is never asked whether two deals are the same. | [design](superpowers/specs/2026-11-30-ofertas-design.md) |
| 2026-11-30 | Claude reviews the uncertain matches through `ofertas review`, run by a systemd user timer under Gustavo's own Claude Code login. The app never calls Claude and holds no API key. The review has no tools, no MCP and an empty working directory, and returns only `yes` or `no` per pair. | [design](superpowers/specs/2026-11-30-ofertas-design.md) |
| 2026-11-30 | The internal API that serves `ofertas review` is a second listener on `127.0.0.1:8101`, guarded by a bearer token, and Caddy answers 404 for `/internal/*`. | [design](superpowers/specs/2026-11-30-ofertas-design.md) |
| 2026-11-30 | Pushes go through ntfy.sh on a random topic of at least 32 characters that acts as the password. The digest goes out by SMTP from a mailbox created only for this app. | [design](superpowers/specs/2026-11-30-ofertas-design.md) |
| 2026-11-30 | Creating a topic from a sentence through Claude, exclude-term suggestions and price-drop re-notification wait for v2. | [design](superpowers/specs/2026-11-30-ofertas-design.md) |
| 2026-11-30 | The schema starts at version 1 with no migrations. Nothing is in production yet, so the baseline is free to take its final shape; from the first deploy on, rule 1 of [AGENTS.md](../AGENTS.md) applies. | [design](superpowers/specs/2026-11-30-ofertas-design.md) |
