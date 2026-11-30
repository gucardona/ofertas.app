const brl = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL" });
const brlWhole = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL", maximumFractionDigits: 0 });
const plain = (s: string) => s.replace(/ /g, " ");

/** "R$ 1.234,56" */
export const formatCents = (cents: number) => plain(brl.format(cents / 100));

/** "R$ 6.000", or with the cents when the amount is not whole. */
export const formatReais = (cents: number) => (cents % 100 === 0 ? plain(brlWhole.format(cents / 100)) : formatCents(cents));

/**
 * Reads what a person types as a price in reais ("6000", "6.000", "6.000,50", "R$ 12,5") into cents.
 * An empty field is `null` (no value); anything else that is not a positive amount is "invalid".
 */
export function parseReais(text: string): number | null | "invalid" {
  const t = text.replace(/R\$/gi, "").replace(/\s/g, "");
  if (t === "") return null;
  let n: string;
  if (t.includes(",")) n = t.replace(/\./g, "").replace(",", ".");
  else if (/^\d{1,3}(\.\d{3})+$/.test(t)) n = t.replace(/\./g, "");
  else n = t;
  if (!/^\d+(\.\d{1,2})?$/.test(n)) return "invalid";
  const cents = Math.round(Number(n) * 100);
  return cents > 0 ? cents : "invalid";
}
