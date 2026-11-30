# Ended deals — design

Issue: #13. Approved by Gustavo on 2026-11-30 (options 1 and 4 of the ones discussed: the Promobit status and an age
hint; the Telegram check was dropped after the channels showed no signal to read).

## What the sources tell

- **Promobit**: the page of an offer (`/oferta/<slug>/`) carries `props.pageProps.serverOffer.offerStatusName` in its
  `__NEXT_DATA__`: `APPROVED` while it runs, `FINISHED` once it ended (fixture `promobit_offer_finished.html`).
- **Telegram channels**: about 240 older posts of the four v1 channels were read on 2026-11-30. None was edited to say
  the deal ended, and the words "esgota"/"acabou" appear only as sales calls ("ESGOTA RÁPIDO!") or new posts about a
  coupon. Nothing reliable to read, so channels are not checked.

## Behavior

- Hourly, the radar checks the Promobit page of each deal that has a Promobit post, has a `yes` or `maybe` match,
  was first seen in the last 7 days and is not ended yet; at most 50 pages per run, one at a time. `FINISHED` sets
  `deals.ended_at`. Any other status, or a failed fetch, changes nothing (retried next hour).
- An ended deal is never pushed and is left out of the digest. In Ofertas it stays in the list, with the title and the
  price struck through and an "Encerrada" tag in the meta line.
- A deal first seen more than 48 hours ago and not ended shows dimmed with a "Pode ter acabado" tag. This is computed
  in the web app from `first_seen_at`; nothing is stored.

## Data

Migration `0002_deal_ended.sql` (the first one; production has data, so `schema.sql` stays frozen):

```sql
ALTER TABLE deals ADD COLUMN ended_at TEXT;
```

Rollback: the previous binary refuses schema version 2, so a rollback restores `<db>.pre-v1.bak` (saved by `db.Open`
before migrating) or runs `ALTER TABLE deals DROP COLUMN ended_at; PRAGMA user_version = 1;` and deploys the previous
release. Losing the column only loses the "Encerrada" marks.

## Code

- `source.Promobit.OfferStatus(ctx, url)`: fetches one offer page with the usual limits and returns
  `offerStatusName`; only `https://www.promobit.com.br/oferta/...` URLs are fetched.
- `radar.CheckEnded(ctx)` and an hourly loop next to the digest loop; `NotifyPending` and the digest skip
  `ended_at IS NOT NULL`.
- API: deals carry `ended_at` (null or a timestamp).
- Web: `DealRow` renders the two states.
