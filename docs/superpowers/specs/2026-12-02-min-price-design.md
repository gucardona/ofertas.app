# Topics: a minimum price

Issue #31. Migration 0008.

## Problem

A topic such as "PS5" matches games and accessories whose titles carry nothing to exclude them by ("Ghost of Ytei -
PlayStation 5"). Their price tells them apart from the console. A topic has a maximum price and no minimum.

## Behaviour

- A topic gets an optional minimum price, in cents like the maximum. Empty or zero means none.
- In `match.Match`, a deal whose **known** price (greater than zero) is **below** the minimum is `No`, whatever the title says,
  the same way a price over the ceiling already rules a deal out. A deal with an unknown price (zero) is not ruled out by the
  minimum: it follows the existing rule for an unknown price (`Maybe`, so Claude reviews it). The rule applies to the "all
  terms hit" path and to the "half the terms hit" path, as the maximum does.
- The Claude review prompt names the minimum next to the ceiling (as `maxPrice` does), so a "maybe" is judged with it.
- A minimum above a non-zero maximum is refused when saving: "O preço mínimo não pode ser maior que o máximo." (field
  `min_price_cents`).
- The topic sheet gets a field "Preço mínimo (R$)" next to "Preço máximo", same format and validation as the maximum;
  the list shows it with the ceiling when set (follow how the maximum is shown today).
- Editing a topic rematches it as today, so a new minimum takes effect on existing deals; matches already pushed stay.
- Push text: nothing changes ("R$ x abaixo do teto" stays about the ceiling).

## Data (`0008_min_price.sql`)

```sql
ALTER TABLE topics ADD COLUMN min_price_cents INTEGER CHECK (min_price_cents IS NULL OR min_price_cents > 0);
```

Rollback header: restore `<db>.pre-v7.bak`, or `ALTER TABLE topics DROP COLUMN min_price_cents; PRAGMA user_version = 7`.
The old binary does not read the column, so it would simply ignore the minimum.

## Tests

Match table cases: below the minimum is `No` (both hit paths), equal to the minimum matches, unknown price is not ruled out,
minimum with maximum (a window), no minimum changes nothing. API: create and update with and without a minimum, a minimum
above the maximum is a field error, a topic of another person is unaffected (two users). Rematch: raising the minimum turns a
cheap deal's match off. Review prompt contains the minimum. Migration 0008 from a v7 database. Vitest: the field, its
validation message, the saved payload. The e2e step is only needed if an existing one touches the price field.

## Out of scope

A minimum on the push text, per-term price rules, and a price range in the list filters.
